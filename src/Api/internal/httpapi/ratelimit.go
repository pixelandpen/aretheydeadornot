package httpapi

import (
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const segmentsPerWindow = 5

type slidingWindowEntry struct {
	counts         [segmentsPerWindow]int
	currentSegment int64
	lastSeen       time.Time
}

// PerIPRateLimiter implements a per-IP sliding window rate limiter matching
// ASP.NET Core's SlidingWindowRateLimiter (5 segments per window, QueueLimit=0).
type PerIPRateLimiter struct {
	permitLimit     int
	window          time.Duration
	segmentDuration time.Duration

	mu      sync.Mutex
	clients map[string]*slidingWindowEntry
	nowFunc func() time.Time
	stopCh  chan struct{}
}

func NewPerIPRateLimiter(permitLimit int, window time.Duration) *PerIPRateLimiter {
	if permitLimit <= 0 {
		permitLimit = 20
	}
	if window <= 0 {
		window = 10 * time.Second
	}
	rl := &PerIPRateLimiter{
		permitLimit:     permitLimit,
		window:          window,
		segmentDuration: window / segmentsPerWindow,
		clients:         make(map[string]*slidingWindowEntry),
		nowFunc:         time.Now,
		stopCh:          make(chan struct{}),
	}
	go rl.cleanupLoop()
	return rl
}

func (rl *PerIPRateLimiter) Close() {
	select {
	case <-rl.stopCh:
	default:
		close(rl.stopCh)
	}
}

func (rl *PerIPRateLimiter) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-rl.stopCh:
			return
		case <-ticker.C:
			cutoff := rl.nowFunc().Add(-2 * rl.window)
			rl.mu.Lock()
			for ip, entry := range rl.clients {
				if entry.lastSeen.Before(cutoff) {
					delete(rl.clients, ip)
				}
			}
			rl.mu.Unlock()
		}
	}
}

// Allow checks if a request from the given IP is allowed.
// If rejected, returns (false, retryAfterSeconds).
func (rl *PerIPRateLimiter) Allow(ip string) (bool, int) {
	now := rl.nowFunc()
	segIdx := now.UnixNano() / rl.segmentDuration.Nanoseconds()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	entry, ok := rl.clients[ip]
	if !ok {
		entry = &slidingWindowEntry{
			currentSegment: segIdx,
			lastSeen:       now,
		}
		rl.clients[ip] = entry
	}

	if segIdx > entry.currentSegment {
		delta := segIdx - entry.currentSegment
		if delta >= segmentsPerWindow {
			entry.counts = [segmentsPerWindow]int{}
		} else {
			for step := int64(1); step <= delta; step++ {
				slot := (entry.currentSegment + step) % segmentsPerWindow
				entry.counts[slot] = 0
			}
		}
		entry.currentSegment = segIdx
	}
	entry.lastSeen = now

	total := 0
	for _, c := range entry.counts {
		total += c
	}

	if total >= rl.permitLimit {
		// Wait until at least the oldest non-empty segment expires.
		oldestOffset := int64(1)
		for offset := int64(segmentsPerWindow - 1); offset >= 0; offset-- {
			slot := (entry.currentSegment - offset + segmentsPerWindow*2) % segmentsPerWindow
			if entry.counts[slot] > 0 {
				// Expires when segment index advances to (currentSegment - offset + segmentsPerWindow)
				remainingSegments := segmentsPerWindow - offset
				oldestOffset = remainingSegments
				break
			}
		}
		nextBoundaryNs := (segIdx + oldestOffset) * rl.segmentDuration.Nanoseconds()
		wait := time.Duration(nextBoundaryNs - now.UnixNano())
		if wait < time.Second {
			wait = time.Second
		}
		retrySeconds := int(math.Ceil(wait.Seconds()))
		if retrySeconds < 1 {
			retrySeconds = 1
		}
		return false, retrySeconds
	}

	entry.counts[segIdx%segmentsPerWindow]++
	return true, 0
}

func ExtractClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if ip := strings.TrimSpace(first); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if strings.TrimSpace(r.RemoteAddr) != "" {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return "unknown"
}
