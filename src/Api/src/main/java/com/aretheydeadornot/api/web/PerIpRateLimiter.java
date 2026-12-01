package com.aretheydeadornot.api.web;

import com.aretheydeadornot.api.config.AppConfig;
import com.github.benmanes.caffeine.cache.Cache;
import com.github.benmanes.caffeine.cache.Caffeine;
import jakarta.servlet.http.HttpServletRequest;
import java.time.Duration;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Component;

/**
 * Per-IP sliding-window rate limiter matching ASP.NET Core's SlidingWindowRateLimiter
 * (5 segments per window, QueueLimit = 0).
 */
@Component
public class PerIpRateLimiter {
    private static final int SEGMENTS_PER_WINDOW = 5;

    public record Decision(boolean allowed, int retryAfterSeconds) {}

    private static final class WindowState {
        final int[] counts = new int[SEGMENTS_PER_WINDOW];
        long currentSegment;

        WindowState(long seg) {
            this.currentSegment = seg;
        }
    }

    private final int permitLimit;
    private final long segmentDurationNanos;
    private final Cache<String, WindowState> clients;

    @Autowired
    public PerIpRateLimiter(AppConfig config) {
        this(config.rateLimitPermitLimit(), Duration.ofSeconds(config.rateLimitWindowSeconds()));
    }

    public PerIpRateLimiter(int permitLimit, Duration window) {
        this.permitLimit = permitLimit > 0 ? permitLimit : 20;
        Duration effectiveWindow = (window != null && !window.isNegative() && !window.isZero())
                ? window
                : Duration.ofSeconds(10);
        this.segmentDurationNanos = Math.max(effectiveWindow.toNanos() / SEGMENTS_PER_WINDOW, 1_000_000L);
        this.clients = Caffeine.newBuilder()
                .maximumSize(100_000)
                .expireAfterAccess(effectiveWindow.multipliedBy(2).plusSeconds(30))
                .build();
    }

    public Decision allow(String ip) {
        long nowNanos = System.nanoTime();
        long segIdx = Math.floorDiv(nowNanos, segmentDurationNanos);

        WindowState state = clients.get(ip, k -> new WindowState(segIdx));
        synchronized (state) {
            if (segIdx > state.currentSegment) {
                long delta = segIdx - state.currentSegment;
                if (delta >= SEGMENTS_PER_WINDOW) {
                    for (int i = 0; i < SEGMENTS_PER_WINDOW; i++) {
                        state.counts[i] = 0;
                    }
                } else {
                    for (long step = 1; step <= delta; step++) {
                        int slot = (int) Math.floorMod(state.currentSegment + step, SEGMENTS_PER_WINDOW);
                        state.counts[slot] = 0;
                    }
                }
                state.currentSegment = segIdx;
            }

            int total = 0;
            for (int c : state.counts) {
                total += c;
            }

            if (total >= permitLimit) {
                long oldestOffset = 1;
                for (long offset = SEGMENTS_PER_WINDOW - 1; offset >= 0; offset--) {
                    int slot = (int) Math.floorMod(state.currentSegment - offset, SEGMENTS_PER_WINDOW);
                    if (state.counts[slot] > 0) {
                        oldestOffset = SEGMENTS_PER_WINDOW - offset;
                        break;
                    }
                }
                long nextBoundaryNanos = (segIdx + oldestOffset) * segmentDurationNanos;
                long waitNanos = Math.max(nextBoundaryNanos - nowNanos, 1_000_000_000L);
                int retrySeconds = (int) Math.ceil(waitNanos / 1_000_000_000.0);
                return new Decision(false, Math.max(retrySeconds, 1));
            }

            int slot = (int) Math.floorMod(segIdx, SEGMENTS_PER_WINDOW);
            state.counts[slot]++;
            return new Decision(true, 0);
        }
    }

    public static String extractClientIp(HttpServletRequest request) {
        String xff = request.getHeader("X-Forwarded-For");
        if (xff != null && !xff.isBlank()) {
            int comma = xff.indexOf(',');
            String first = (comma >= 0 ? xff.substring(0, comma) : xff).trim();
            if (!first.isEmpty()) {
                return first;
            }
        }
        String xri = request.getHeader("X-Real-IP");
        if (xri != null && !xri.isBlank()) {
            return xri.trim();
        }
        String remote = request.getRemoteAddr();
        return (remote != null && !remote.isBlank()) ? remote : "unknown";
    }
}
