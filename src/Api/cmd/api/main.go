package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"aretheydeadornot-api/internal/cache"
	"aretheydeadornot-api/internal/config"
	"aretheydeadornot-api/internal/httpapi"
	"aretheydeadornot-api/internal/metrics"
	"aretheydeadornot-api/internal/repository"
	"aretheydeadornot-api/internal/service"
	"aretheydeadornot-api/internal/wikidata"
	"aretheydeadornot-api/internal/worker"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	readPoolCfg, err := config.ParsePostgresConfig(cfg.PostgresReadReplica)
	if err != nil {
		logger.Error("invalid read replica postgres connection string", "error", err)
		os.Exit(1)
	}
	readPool, err := pgxpool.NewWithConfig(ctx, readPoolCfg)
	if err != nil {
		logger.Error("failed to initialize read replica pool", "error", err)
		os.Exit(1)
	}
	defer readPool.Close()

	writePool := readPool
	if cfg.PostgresPrimary != cfg.PostgresReadReplica {
		writePoolCfg, err := config.ParsePostgresConfig(cfg.PostgresPrimary)
		if err != nil {
			logger.Error("invalid primary postgres connection string", "error", err)
			os.Exit(1)
		}
		writePool, err = pgxpool.NewWithConfig(ctx, writePoolCfg)
		if err != nil {
			logger.Error("failed to initialize primary write pool", "error", err)
			os.Exit(1)
		}
		defer writePool.Close()
	}

	var redisClient *redis.Client
	if cfg.Redis != "" {
		redisOpts, err := config.ParseRedisOptions(cfg.Redis)
		if err != nil {
			logger.Error("invalid redis connection string", "error", err)
			os.Exit(1)
		}
		if redisOpts != nil {
			redisClient = redis.NewClient(redisOpts)
			defer func() { _ = redisClient.Close() }()
		}
	}

	hybridCache := cache.NewHybridCache(redisClient, logger)
	defer hybridCache.Close()

	appMetrics := metrics.NewAppMetrics()
	repo := repository.NewPostgresRepository(readPool, writePool)
	disambiguation := service.NewDisambiguationService(nil)
	rateLimiter := httpapi.NewPerIPRateLimiter(
		cfg.RateLimitPermitLimit,
		time.Duration(cfg.RateLimitWindowSeconds)*time.Second,
	)
	defer rateLimiter.Close()

	wikidataClient := wikidata.NewDeathClient(nil)
	syncWorker := worker.NewDeathSyncWorker(repo, wikidataClient, hybridCache, appMetrics, cfg, logger)
	go syncWorker.Run(ctx)

	apiServer := httpapi.NewServer(repo, disambiguation, hybridCache, appMetrics, rateLimiter)
	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiServer.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("AreTheyDeadOrNot Go API listening", "addr", httpServer.Addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server exited with error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("Shutting down HTTP server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP server shutdown error", "error", err)
	}
}
