package config

import "testing"

func TestParsePostgresConfig_NpgsqlFormat(t *testing.T) {
	raw := "Host=postgres-replica;Port=5432;Database=celebrities;Username=pgadmin;Password=p@ss$$word;Maximum Pool Size=50;Ssl Mode=Require"
	cfg, err := ParsePostgresConfig(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ConnConfig.Host != "postgres-replica" {
		t.Fatalf("host = %q, want postgres-replica", cfg.ConnConfig.Host)
	}
	if cfg.ConnConfig.Port != 5432 {
		t.Fatalf("port = %d, want 5432", cfg.ConnConfig.Port)
	}
	if cfg.ConnConfig.Database != "celebrities" {
		t.Fatalf("database = %q, want celebrities", cfg.ConnConfig.Database)
	}
	if cfg.ConnConfig.User != "pgadmin" {
		t.Fatalf("user = %q, want pgadmin", cfg.ConnConfig.User)
	}
	if cfg.ConnConfig.Password != "p@ss$$word" {
		t.Fatalf("password = %q, want p@ss$$word", cfg.ConnConfig.Password)
	}
	if cfg.MaxConns != 50 {
		t.Fatalf("maxConns = %d, want 50", cfg.MaxConns)
	}
}

func TestParseRedisOptions_StackExchangeFormat(t *testing.T) {
	raw := "myredis.redis.azure.net:10000,password=secret123,ssl=True,abortConnect=False"
	opts, err := ParseRedisOptions(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.Addr != "myredis.redis.azure.net:10000" {
		t.Fatalf("addr = %q", opts.Addr)
	}
	if opts.Password != "secret123" {
		t.Fatalf("password = %q", opts.Password)
	}
	if opts.TLSConfig == nil {
		t.Fatal("expected TLSConfig when ssl=True")
	}
}
