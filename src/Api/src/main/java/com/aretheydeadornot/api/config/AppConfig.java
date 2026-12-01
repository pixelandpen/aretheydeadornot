package com.aretheydeadornot.api.config;

import java.util.Map;

public record AppConfig(
        String postgresReadReplica,
        String postgresPrimary,
        String redis,
        int rateLimitPermitLimit,
        int rateLimitWindowSeconds,
        boolean deathSyncEnabled,
        int deathSyncBatchSize,
        int deathSyncIntervalSeconds,
        int deathSyncPriorityMinSitelinks,
        int deathSyncPriorityRefreshHours
) {
    public static AppConfig fromEnv() {
        return fromMap(System.getenv());
    }

    public static AppConfig fromMap(Map<String, String> env) {
        String readReplica = firstNonEmpty(
                env.get("ConnectionStrings__PostgresReadReplica"),
                env.get("ConnectionStrings__Postgres"),
                env.get("POSTGRES_READ_REPLICA"),
                "Host=localhost;Port=5433;Database=celebrities;Username=postgres;Password=postgres"
        );
        String primary = firstNonEmpty(
                env.get("ConnectionStrings__PostgresPrimary"),
                env.get("POSTGRES_PRIMARY"),
                readReplica
        );
        String redis = firstNonEmpty(
                env.get("ConnectionStrings__Redis"),
                env.get("REDIS_CONNECTION"),
                ""
        );

        return new AppConfig(
                readReplica,
                primary,
                redis,
                getInt(env, "RateLimiting__PermitLimit", 20),
                getInt(env, "RateLimiting__WindowSeconds", 10),
                getBool(env, "DeathSync__Enabled", false),
                Math.clamp(getInt(env, "DeathSync__BatchSize", 50), 1, 50),
                Math.clamp(getInt(env, "DeathSync__IntervalSeconds", 2), 1, 3600),
                Math.max(getInt(env, "DeathSync__PriorityMinSitelinks", 10), 1),
                Math.clamp(getInt(env, "DeathSync__PriorityRefreshHours", 24), 1, 168)
        );
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.isBlank()) {
                return v.trim();
            }
        }
        return "";
    }

    private static int getInt(Map<String, String> env, String key, int fallback) {
        String raw = env.get(key);
        if (raw == null || raw.isBlank()) {
            return fallback;
        }
        try {
            return Integer.parseInt(raw.trim());
        } catch (NumberFormatException e) {
            return fallback;
        }
    }

    private static boolean getBool(Map<String, String> env, String key, boolean fallback) {
        String raw = env.get(key);
        if (raw == null || raw.isBlank()) {
            return fallback;
        }
        return Boolean.parseBoolean(raw.trim());
    }
}
