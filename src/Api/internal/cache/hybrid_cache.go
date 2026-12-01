package cache

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const (
	defaultMaxPayloadBytes = 1024 * 1024
	defaultMaxL1Entries    = 50000
	defaultL2TTL           = 30 * time.Minute
	defaultL1TTL           = 5 * time.Minute
	redisKeyPrefix         = "atdon:"
)

type EntryOptions struct {
	Expiration           time.Duration
	LocalCacheExpiration time.Duration
}

type l1Entry struct {
	payload   []byte
	expiresAt time.Time
}

// HybridCache provides an L1 in-memory TTL cache backed by an optional L2 Redis cache,
// with singleflight deduplication on cache misses (matching .NET HybridCache semantics).
type HybridCache struct {
	redis  *redis.Client
	mu     sync.RWMutex
	l1     map[string]l1Entry
	sf     singleflight.Group
	logger *slog.Logger
	stopCh chan struct{}
}

func NewHybridCache(redisClient *redis.Client, logger *slog.Logger) *HybridCache {
	if logger == nil {
		logger = slog.Default()
	}
	c := &HybridCache{
		redis:  redisClient,
		l1:     make(map[string]l1Entry),
		logger: logger,
		stopCh: make(chan struct{}),
	}
	go c.cleanupLoop()
	return c
}

func (c *HybridCache) Close() {
	select {
	case <-c.stopCh:
	default:
		close(c.stopCh)
	}
}

func (c *HybridCache) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-c.stopCh:
			return
		case now := <-ticker.C:
			c.mu.Lock()
			for k, v := range c.l1 {
				if now.After(v.expiresAt) {
					delete(c.l1, k)
				}
			}
			c.mu.Unlock()
		}
	}
}

func GetOrCreate[T any](
	ctx context.Context,
	c *HybridCache,
	key string,
	opts *EntryOptions,
	factory func(context.Context) (T, error),
) (T, error) {
	var zero T
	l2TTL := defaultL2TTL
	l1TTL := defaultL1TTL
	if opts != nil {
		if opts.Expiration > 0 {
			l2TTL = opts.Expiration
		}
		if opts.LocalCacheExpiration > 0 {
			l1TTL = opts.LocalCacheExpiration
		}
	}

	// 1. Check L1 in-memory cache
	if raw, ok := c.getL1(key); ok {
		var val T
		if err := json.Unmarshal(raw, &val); err == nil {
			return val, nil
		}
	}

	// 2. Deduplicate concurrent misses via singleflight
	res, err, _ := c.sf.Do(key, func() (any, error) {
		// Re-check L1 inside singleflight
		if raw, ok := c.getL1(key); ok {
			var val T
			if err := json.Unmarshal(raw, &val); err == nil {
				return val, nil
			}
		}

		// Check L2 Redis cache
		if c.redis != nil {
			raw, err := c.redis.Get(ctx, redisKeyPrefix+key).Bytes()
			if err == nil {
				var val T
				if uErr := json.Unmarshal(raw, &val); uErr == nil {
					c.setL1(key, raw, l1TTL)
					return val, nil
				}
			} else if err != redis.Nil {
				c.logger.Warn("redis get failed; falling back to origin", "key", key, "error", err)
			}
		}

		// Cache miss: compute value via factory
		val, err := factory(ctx)
		if err != nil {
			return zero, err
		}

		encoded, err := json.Marshal(val)
		if err == nil && len(encoded) <= defaultMaxPayloadBytes {
			c.setL1(key, encoded, l1TTL)
			if c.redis != nil {
				if rErr := c.redis.Set(ctx, redisKeyPrefix+key, encoded, l2TTL).Err(); rErr != nil {
					c.logger.Warn("redis set failed", "key", key, "error", rErr)
				}
			}
		}

		return val, nil
	})
	if err != nil {
		return zero, err
	}

	return res.(T), nil
}

func (c *HybridCache) Remove(ctx context.Context, key string) {
	c.mu.Lock()
	delete(c.l1, key)
	c.mu.Unlock()

	if c.redis != nil {
		if err := c.redis.Del(ctx, redisKeyPrefix+key).Err(); err != nil {
			c.logger.Warn("redis del failed", "key", key, "error", err)
		}
	}
}

func (c *HybridCache) getL1(key string) ([]byte, bool) {
	c.mu.RLock()
	entry, ok := c.l1[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expiresAt) {
		c.mu.Lock()
		if current, exists := c.l1[key]; exists && time.Now().After(current.expiresAt) {
			delete(c.l1, key)
		}
		c.mu.Unlock()
		return nil, false
	}
	return entry.payload, true
}

func (c *HybridCache) setL1(key string, payload []byte, ttl time.Duration) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.l1) >= defaultMaxL1Entries {
		// Evict expired entries first, then trim if still above capacity
		for k, v := range c.l1 {
			if now.After(v.expiresAt) {
				delete(c.l1, k)
			}
		}
		if len(c.l1) >= defaultMaxL1Entries {
			removed := 0
			for k := range c.l1 {
				delete(c.l1, k)
				removed++
				if removed >= defaultMaxL1Entries/10 {
					break
				}
			}
		}
	}

	c.l1[key] = l1Entry{
		payload:   payload,
		expiresAt: now.Add(ttl),
	}
}
