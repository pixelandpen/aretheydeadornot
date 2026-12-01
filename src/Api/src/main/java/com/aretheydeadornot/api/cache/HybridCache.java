package com.aretheydeadornot.api.cache;

import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.github.benmanes.caffeine.cache.Cache;
import com.github.benmanes.caffeine.cache.Caffeine;
import com.github.benmanes.caffeine.cache.Expiry;
import io.lettuce.core.SetArgs;
import io.lettuce.core.api.StatefulRedisConnection;
import java.time.Duration;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.function.Supplier;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

/**
 * L1 in-memory (Caffeine) + optional L2 Redis (Lettuce) hybrid cache with
 * singleflight deduplication on cache misses (matching .NET HybridCache semantics).
 */
public class HybridCache {
    private static final Logger log = LoggerFactory.getLogger(HybridCache.class);
    private static final String REDIS_PREFIX = "atdon:";
    private static final int MAX_PAYLOAD_BYTES = 1024 * 1024;
    private static final Duration DEFAULT_L2_TTL = Duration.ofMinutes(30);
    private static final Duration DEFAULT_L1_TTL = Duration.ofMinutes(5);

    public record EntryOptions(Duration expiration, Duration localCacheExpiration) {
        public static EntryOptions defaults() {
            return new EntryOptions(DEFAULT_L2_TTL, DEFAULT_L1_TTL);
        }
    }

    private record L1Entry(byte[] payload, long ttlNanos) {}

    private final StatefulRedisConnection<String, byte[]> redis;
    private final ObjectMapper objectMapper;
    private final Cache<String, L1Entry> l1;
    private final ConcurrentHashMap<String, CompletableFuture<byte[]>> inFlight = new ConcurrentHashMap<>();

    public HybridCache(StatefulRedisConnection<String, byte[]> redis, ObjectMapper objectMapper) {
        this.redis = redis;
        this.objectMapper = objectMapper;
        this.l1 = Caffeine.newBuilder()
                .maximumSize(50_000)
                .expireAfter(new Expiry<String, L1Entry>() {
                    @Override
                    public long expireAfterCreate(String key, L1Entry value, long currentTime) {
                        return value.ttlNanos();
                    }

                    @Override
                    public long expireAfterUpdate(String key, L1Entry value, long currentTime, long currentDuration) {
                        return value.ttlNanos();
                    }

                    @Override
                    public long expireAfterRead(String key, L1Entry value, long currentTime, long currentDuration) {
                        return currentDuration;
                    }
                })
                .build();
    }

    public <T> T getOrCreate(String key, TypeReference<T> typeRef, Supplier<T> factory) {
        return getOrCreate(key, EntryOptions.defaults(), typeRef, factory);
    }

    public <T> T getOrCreate(String key, EntryOptions options, TypeReference<T> typeRef, Supplier<T> factory) {
        Duration l2Ttl = options != null && options.expiration() != null ? options.expiration() : DEFAULT_L2_TTL;
        Duration l1Ttl = options != null && options.localCacheExpiration() != null ? options.localCacheExpiration() : DEFAULT_L1_TTL;

        L1Entry hit = l1.getIfPresent(key);
        if (hit != null) {
            try {
                return objectMapper.readValue(hit.payload(), typeRef);
            } catch (Exception ignored) {
                l1.invalidate(key);
            }
        }

        // Singleflight coalescing per cache key
        CompletableFuture<byte[]> newFuture = new CompletableFuture<>();
        CompletableFuture<byte[]> existing = inFlight.putIfAbsent(key, newFuture);
        if (existing != null) {
            try {
                byte[] bytes = existing.join();
                return objectMapper.readValue(bytes, typeRef);
            } catch (Exception ex) {
                // Fallback to direct computation if shared flight failed
                return factory.get();
            }
        }

        try {
            // Re-check L1
            L1Entry recheck = l1.getIfPresent(key);
            if (recheck != null) {
                newFuture.complete(recheck.payload());
                return objectMapper.readValue(recheck.payload(), typeRef);
            }

            // Check L2 Redis
            if (redis != null && redis.isOpen()) {
                try {
                    byte[] raw = redis.sync().get(REDIS_PREFIX + key);
                    if (raw != null) {
                        T val = objectMapper.readValue(raw, typeRef);
                        l1.put(key, new L1Entry(raw, l1Ttl.toNanos()));
                        newFuture.complete(raw);
                        return val;
                    }
                } catch (Exception ex) {
                    log.warn("Redis GET failed for key '{}'; falling back to origin: {}", key, ex.getMessage());
                }
            }

            // Cache miss: invoke factory
            T value = factory.get();
            byte[] encoded = objectMapper.writeValueAsBytes(value);
            if (encoded.length <= MAX_PAYLOAD_BYTES) {
                l1.put(key, new L1Entry(encoded, l1Ttl.toNanos()));
                if (redis != null && redis.isOpen()) {
                    try {
                        redis.sync().set(REDIS_PREFIX + key, encoded, SetArgs.Builder.ex(l2Ttl.toSeconds()));
                    } catch (Exception ex) {
                        log.warn("Redis SET failed for key '{}': {}", key, ex.getMessage());
                    }
                }
            }
            newFuture.complete(encoded);
            return value;
        } catch (RuntimeException ex) {
            newFuture.completeExceptionally(ex);
            throw ex;
        } catch (Exception ex) {
            newFuture.completeExceptionally(ex);
            throw new RuntimeException("Cache computation failed for key " + key, ex);
        } finally {
            inFlight.remove(key, newFuture);
        }
    }

    public void remove(String key) {
        l1.invalidate(key);
        if (redis != null && redis.isOpen()) {
            try {
                redis.sync().del(REDIS_PREFIX + key);
            } catch (Exception ex) {
                log.warn("Redis DEL failed for key '{}': {}", key, ex.getMessage());
            }
        }
    }
}
