package config

import (
	"crypto/tls"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type Config struct {
	Port                      string
	PostgresReadReplica       string
	PostgresPrimary           string
	Redis                     string
	RateLimitPermitLimit      int
	RateLimitWindowSeconds    int
	DeathSyncEnabled          bool
	DeathSyncBatchSize        int
	DeathSyncIntervalSeconds  int
	DeathSyncPriorityMinLinks int
	DeathSyncPriorityRefHours int
}

func Load() Config {
	readReplica := firstNonEmpty(
		os.Getenv("ConnectionStrings__PostgresReadReplica"),
		os.Getenv("ConnectionStrings__Postgres"),
		os.Getenv("POSTGRES_READ_REPLICA"),
		"Host=localhost;Port=5433;Database=celebrities;Username=postgres;Password=postgres",
	)

	primary := firstNonEmpty(
		os.Getenv("ConnectionStrings__PostgresPrimary"),
		os.Getenv("POSTGRES_PRIMARY"),
		readReplica,
	)

	redisConn := firstNonEmpty(
		os.Getenv("ConnectionStrings__Redis"),
		os.Getenv("REDIS_CONNECTION"),
	)

	port := firstNonEmpty(os.Getenv("PORT"), "8080")

	return Config{
		Port:                      port,
		PostgresReadReplica:       readReplica,
		PostgresPrimary:           primary,
		Redis:                     redisConn,
		RateLimitPermitLimit:      getEnvInt("RateLimiting__PermitLimit", 20),
		RateLimitWindowSeconds:    getEnvInt("RateLimiting__WindowSeconds", 10),
		DeathSyncEnabled:          getEnvBool("DeathSync__Enabled", false),
		DeathSyncBatchSize:        clamp(getEnvInt("DeathSync__BatchSize", 50), 1, 50),
		DeathSyncIntervalSeconds:  clamp(getEnvInt("DeathSync__IntervalSeconds", 2), 1, 3600),
		DeathSyncPriorityMinLinks: max(getEnvInt("DeathSync__PriorityMinSitelinks", 10), 1),
		DeathSyncPriorityRefHours: clamp(getEnvInt("DeathSync__PriorityRefreshHours", 24), 1, 168),
	}
}

// ParsePostgresConfig accepts both PostgreSQL URI/DSN strings and Npgsql-style
// semicolon-separated key=value connection strings (e.g. Host=...;Port=...;Database=...;Username=...;Password=...).
func ParsePostgresConfig(raw string) (*pgxpool.Config, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("postgres connection string is empty")
	}

	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		return pgxpool.ParseConfig(trimmed)
	}

	// Parse Npgsql semicolon-delimited key=value pairs.
	kv := make(map[string]string)
	for _, part := range strings.Split(trimmed, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		key = strings.ReplaceAll(key, " ", "")
		kv[key] = strings.TrimSpace(v)
	}

	// Build a minimal keyword/value DSN for pgxpool.ParseConfig, then assign
	// credentials and pool sizing directly so special characters in passwords are safe.
	sslMode := mapSSLMode(kv["sslmode"])
	baseDSN := "host=localhost port=5432"
	if sslMode != "" {
		baseDSN += " sslmode=" + sslMode
	}

	cfg, err := pgxpool.ParseConfig(baseDSN)
	if err != nil {
		return nil, err
	}

	if host := firstNonEmpty(kv["host"], kv["server"]); host != "" {
		cfg.ConnConfig.Host = host
	}
	if portStr := kv["port"]; portStr != "" {
		port, err := strconv.ParseUint(portStr, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid postgres port %q: %w", portStr, err)
		}
		cfg.ConnConfig.Port = uint16(port)
	}
	if db := kv["database"]; db != "" {
		cfg.ConnConfig.Database = db
	}
	if user := firstNonEmpty(kv["username"], kv["userid"], kv["user"]); user != "" {
		cfg.ConnConfig.User = user
	}
	if pw, ok := kv["password"]; ok {
		cfg.ConnConfig.Password = pw
	}
	if maxPool := firstNonEmpty(kv["maximumpoolsize"], kv["maxpoolsize"]); maxPool != "" {
		if n, err := strconv.Atoi(maxPool); err == nil && n > 0 {
			cfg.MaxConns = int32(n)
		}
	}
	if minPool := firstNonEmpty(kv["minimumpoolsize"], kv["minpoolsize"]); minPool != "" {
		if n, err := strconv.Atoi(minPool); err == nil && n >= 0 {
			cfg.MinConns = int32(n)
		}
	}

	return cfg, nil
}

func mapSSLMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "disable":
		return "disable"
	case "allow":
		return "allow"
	case "prefer":
		return "prefer"
	case "require":
		return "require"
	case "verifyca", "verify-ca":
		return "verify-ca"
	case "verifyfull", "verify-full":
		return "verify-full"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// ParseRedisOptions accepts plain host:port, redis:// or rediss:// URLs, and
// StackExchange.Redis comma-separated format (e.g. host:port,password=...,ssl=True,abortConnect=False).
func ParseRedisOptions(raw string) (*redis.Options, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	if strings.HasPrefix(trimmed, "redis://") || strings.HasPrefix(trimmed, "rediss://") {
		opts, err := redis.ParseURL(trimmed)
		if err != nil {
			return nil, err
		}
		if opts.DialTimeout == 0 {
			opts.DialTimeout = 3 * time.Second
		}
		if opts.ReadTimeout == 0 {
			opts.ReadTimeout = 2 * time.Second
		}
		if opts.WriteTimeout == 0 {
			opts.WriteTimeout = 2 * time.Second
		}
		return opts, nil
	}

	opts := &redis.Options{
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	}

	for _, part := range strings.Split(trimmed, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, hasEq := strings.Cut(part, "=")
		if !hasEq {
			if opts.Addr == "" {
				opts.Addr = part
			}
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "password":
			opts.Password = strings.TrimSpace(v)
		case "user", "username":
			opts.Username = strings.TrimSpace(v)
		case "ssl":
			if strings.EqualFold(strings.TrimSpace(v), "true") {
				opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			}
		case "defaultdatabase":
			if db, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				opts.DB = db
			}
		}
	}

	if opts.Addr == "" {
		return nil, fmt.Errorf("redis address not found in %q", raw)
	}

	return opts, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func getEnvInt(key string, fallback int) int {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(val)
	if err != nil {
		return fallback
	}
	return parsed
}

func getEnvBool(key string, fallback bool) bool {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(val)
	if err != nil {
		return fallback
	}
	return parsed
}

func clamp(val, minVal, maxVal int) int {
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}
