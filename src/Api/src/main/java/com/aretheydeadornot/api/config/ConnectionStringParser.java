package com.aretheydeadornot.api.config;

import io.lettuce.core.RedisURI;
import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;

public final class ConnectionStringParser {
    private ConnectionStringParser() {}

    public record PostgresParams(
            String jdbcUrl,
            String username,
            String password,
            int maxPoolSize
    ) {}

    /**
     * Parses Npgsql semicolon-delimited connection strings, postgres:// URLs, or jdbc:postgresql:// URLs.
     */
    public static PostgresParams parsePostgres(String raw) {
        if (raw == null || raw.isBlank()) {
            throw new IllegalArgumentException("Postgres connection string must not be empty");
        }
        String trimmed = raw.trim();

        if (trimmed.startsWith("jdbc:postgresql://")) {
            return new PostgresParams(trimmed, null, null, 20);
        }

        if (trimmed.startsWith("postgres://") || trimmed.startsWith("postgresql://")) {
            URI uri = URI.create(trimmed);
            String host = uri.getHost() != null ? uri.getHost() : "localhost";
            int port = uri.getPort() > 0 ? uri.getPort() : 5432;
            String db = uri.getPath() != null && uri.getPath().length() > 1 ? uri.getPath().substring(1) : "celebrities";
            String username = null;
            String password = null;
            if (uri.getRawUserInfo() != null) {
                String[] parts = uri.getRawUserInfo().split(":", 2);
                username = URLDecoder.decode(parts[0], StandardCharsets.UTF_8);
                if (parts.length > 1) {
                    password = URLDecoder.decode(parts[1], StandardCharsets.UTF_8);
                }
            }
            String query = uri.getQuery() != null && !uri.getQuery().isBlank() ? "?" + uri.getQuery() : "";
            String jdbcUrl = String.format("jdbc:postgresql://%s:%d/%s%s", host, port, db, query);
            return new PostgresParams(jdbcUrl, username, password, 20);
        }

        Map<String, String> kv = new HashMap<>();
        for (String part : trimmed.split(";")) {
            int eq = part.indexOf('=');
            if (eq <= 0) {
                continue;
            }
            String key = part.substring(0, eq).trim().toLowerCase(Locale.ROOT).replace(" ", "");
            String val = part.substring(eq + 1).trim();
            kv.put(key, val);
        }

        String host = firstNonEmpty(kv.get("host"), kv.get("server"), "localhost");
        int port = parseIntOrDefault(kv.get("port"), 5432);
        String db = firstNonEmpty(kv.get("database"), "celebrities");
        String username = firstNonEmpty(kv.get("username"), kv.get("userid"), kv.get("user"), "postgres");
        String password = kv.getOrDefault("password", "");
        int maxPoolSize = parseIntOrDefault(firstNonEmpty(kv.get("maximumpoolsize"), kv.get("maxpoolsize"), null), 20);
        String sslMode = mapSslMode(kv.get("sslmode"));

        StringBuilder jdbc = new StringBuilder();
        jdbc.append("jdbc:postgresql://").append(host).append(':').append(port).append('/').append(db);
        if (sslMode != null && !sslMode.isBlank()) {
            jdbc.append("?sslmode=").append(sslMode);
        }

        return new PostgresParams(jdbc.toString(), username, password, maxPoolSize);
    }

    /**
     * Parses plain host:port, redis:// or rediss:// URLs, and StackExchange.Redis format
     * (e.g. host:port,password=...,ssl=True,abortConnect=False).
     */
    public static RedisURI parseRedis(String raw) {
        if (raw == null || raw.isBlank()) {
            return null;
        }
        String trimmed = raw.trim();
        if (trimmed.startsWith("redis://") || trimmed.startsWith("rediss://")) {
            RedisURI uri = RedisURI.create(trimmed);
            uri.setTimeout(Duration.ofSeconds(2));
            return uri;
        }

        String addr = null;
        String password = null;
        String username = null;
        boolean ssl = false;
        int db = 0;

        for (String part : trimmed.split(",")) {
            String p = part.trim();
            if (p.isEmpty()) {
                continue;
            }
            int eq = p.indexOf('=');
            if (eq < 0) {
                if (addr == null) {
                    addr = p;
                }
                continue;
            }
            String key = p.substring(0, eq).trim().toLowerCase(Locale.ROOT);
            String val = p.substring(eq + 1).trim();
            switch (key) {
                case "password" -> password = val;
                case "user", "username" -> username = val;
                case "ssl" -> ssl = Boolean.parseBoolean(val);
                case "defaultdatabase" -> db = parseIntOrDefault(val, 0);
                default -> {}
            }
        }

        if (addr == null || addr.isBlank()) {
            throw new IllegalArgumentException("Redis address not found in: " + raw);
        }

        String host = addr;
        int port = 6379;
        int colon = addr.lastIndexOf(':');
        if (colon > 0) {
            host = addr.substring(0, colon);
            port = parseIntOrDefault(addr.substring(colon + 1), 6379);
        }

        RedisURI.Builder builder = RedisURI.builder()
                .withHost(host)
                .withPort(port)
                .withDatabase(db)
                .withSsl(ssl)
                .withTimeout(Duration.ofSeconds(2));

        if (password != null && !password.isEmpty()) {
            if (username != null && !username.isEmpty()) {
                builder.withAuthentication(username, password.toCharArray());
            } else {
                builder.withPassword(password.toCharArray());
            }
        }

        return builder.build();
    }

    private static String mapSslMode(String raw) {
        if (raw == null || raw.isBlank()) {
            return null;
        }
        return switch (raw.trim().toLowerCase(Locale.ROOT)) {
            case "disable" -> "disable";
            case "allow" -> "allow";
            case "prefer" -> "prefer";
            case "require" -> "require";
            case "verifyca", "verify-ca" -> "verify-ca";
            case "verifyfull", "verify-full" -> "verify-full";
            default -> raw.trim().toLowerCase(Locale.ROOT);
        };
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.isBlank()) {
                return v.trim();
            }
        }
        return null;
    }

    private static int parseIntOrDefault(String raw, int fallback) {
        if (raw == null || raw.isBlank()) {
            return fallback;
        }
        try {
            return Integer.parseInt(raw.trim());
        } catch (NumberFormatException e) {
            return fallback;
        }
    }
}
