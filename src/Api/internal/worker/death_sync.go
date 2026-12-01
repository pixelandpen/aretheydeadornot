package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"aretheydeadornot-api/internal/cache"
	"aretheydeadornot-api/internal/config"
	"aretheydeadornot-api/internal/metrics"
	"aretheydeadornot-api/internal/repository"
	"aretheydeadornot-api/internal/wikidata"
)

type syncTier int

const (
	tierPriority syncTier = iota
	tierLongTail
)

// DeathSyncWorker performs tiered background sync against Wikidata P570:
// - Priority Tier (sitelinks >= PriorityMinLinks): refreshed first every PriorityRefHours (e.g. daily).
// - Long-Tail Tier (sitelinks < PriorityMinLinks): scanned continuously between priority cycles.
type DeathSyncWorker struct {
	repo     repository.DeathSyncRepository
	wikidata *wikidata.DeathClient
	cache    *cache.HybridCache
	metrics  *metrics.AppMetrics
	cfg      config.Config
	logger   *slog.Logger

	tier                 syncTier
	lastPriorityStartUTC time.Time
	priorityLastLinks    *int
	priorityLastQid      *string
	longTailLastLinks    *int
	longTailLastQid      *string
}

func NewDeathSyncWorker(
	repo repository.DeathSyncRepository,
	wikidataClient *wikidata.DeathClient,
	hybridCache *cache.HybridCache,
	appMetrics *metrics.AppMetrics,
	cfg config.Config,
	logger *slog.Logger,
) *DeathSyncWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &DeathSyncWorker{
		repo:                 repo,
		wikidata:             wikidataClient,
		cache:                hybridCache,
		metrics:              appMetrics,
		cfg:                  cfg,
		logger:               logger,
		tier:                 tierPriority,
		lastPriorityStartUTC: time.Now().UTC(),
	}
}

func (w *DeathSyncWorker) Run(ctx context.Context) {
	if !w.cfg.DeathSyncEnabled {
		w.logger.Info("DeathSyncWorker is disabled (set DeathSync__Enabled=true to enable).")
		return
	}

	w.logger.Info(
		"DeathSyncWorker started",
		"batchSize", w.cfg.DeathSyncBatchSize,
		"intervalSeconds", w.cfg.DeathSyncIntervalSeconds,
		"priorityMinSitelinks", w.cfg.DeathSyncPriorityMinLinks,
		"priorityRefreshHours", w.cfg.DeathSyncPriorityRefHours,
	)

	// Short startup delay so readiness probes pass immediately
	select {
	case <-ctx.Done():
		return
	case <-time.After(5 * time.Second):
	}

	ticker := time.NewTicker(time.Duration(w.cfg.DeathSyncIntervalSeconds) * time.Second)
	defer ticker.Stop()

	refreshDuration := time.Duration(w.cfg.DeathSyncPriorityRefHours) * time.Hour

	for {
		if w.tier == tierLongTail && time.Since(w.lastPriorityStartUTC) >= refreshDuration {
			w.logger.Info("Starting daily Priority Tier sync", "minSitelinks", w.cfg.DeathSyncPriorityMinLinks)
			w.tier = tierPriority
			w.priorityLastLinks = nil
			w.priorityLastQid = nil
			w.lastPriorityStartUTC = time.Now().UTC()
		}

		err := w.processNextBatch(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var rlErr *wikidata.RateLimitError
			if errors.As(err, &rlErr) {
				w.logger.Warn("Wikidata rate limit hit; backing off", "delaySeconds", rlErr.RetryAfter.Seconds())
				select {
				case <-ctx.Done():
					return
				case <-time.After(rlErr.RetryAfter):
				}
			} else {
				w.logger.Warn("DeathSyncWorker batch failed; will retry next interval", "error", err)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *DeathSyncWorker) processNextBatch(ctx context.Context) error {
	minLinks := w.cfg.DeathSyncPriorityMinLinks
	var (
		batch []modelsAliveItem
		err   error
	)

	if w.tier == tierPriority {
		items, qErr := w.repo.GetNextAliveBatch(
			ctx,
			w.priorityLastLinks,
			w.priorityLastQid,
			w.cfg.DeathSyncBatchSize,
			&minLinks,
			nil,
		)
		if qErr != nil {
			return qErr
		}
		if len(items) == 0 {
			w.logger.Info("Priority Tier pass complete; resuming Long-Tail Tier.")
			w.tier = tierLongTail
			w.priorityLastLinks = nil
			w.priorityLastQid = nil
			return nil
		}
		last := items[len(items)-1]
		lastLinks := last.Sitelinks
		lastQid := last.Qid
		w.priorityLastLinks = &lastLinks
		w.priorityLastQid = &lastQid
		for _, item := range items {
			batch = append(batch, modelsAliveItem{Qid: item.Qid, NormalizedName: item.NormalizedName})
		}
	} else {
		items, qErr := w.repo.GetNextAliveBatch(
			ctx,
			w.longTailLastLinks,
			w.longTailLastQid,
			w.cfg.DeathSyncBatchSize,
			nil,
			&minLinks,
		)
		if qErr != nil {
			return qErr
		}
		if len(items) == 0 {
			w.logger.Info("Long-Tail Tier pass complete; wrapping cursor.")
			w.longTailLastLinks = nil
			w.longTailLastQid = nil
			return nil
		}
		last := items[len(items)-1]
		lastLinks := last.Sitelinks
		lastQid := last.Qid
		w.longTailLastLinks = &lastLinks
		w.longTailLastQid = &lastQid
		for _, item := range items {
			batch = append(batch, modelsAliveItem{Qid: item.Qid, NormalizedName: item.NormalizedName})
		}
	}

	qids := make([]string, len(batch))
	for i, item := range batch {
		qids[i] = item.Qid
	}

	deathDates, err := w.wikidata.FetchDeathDates(ctx, qids)
	if err != nil {
		return err
	}

	updatedCount := 0
	for _, item := range batch {
		deathDate, ok := deathDates[item.Qid]
		if !ok {
			continue
		}

		updated, err := w.repo.MarkDeceased(ctx, item.Qid, deathDate)
		if err != nil {
			return err
		}
		if updated {
			updatedCount++
			w.logger.Info("Marked person deceased", "qid", item.Qid, "name", item.NormalizedName, "deathDate", deathDate.String())
			w.cache.Remove(ctx, "person:"+item.Qid)
			if item.NormalizedName != "" {
				w.cache.Remove(ctx, "search:"+item.NormalizedName)
			}
		}
	}

	if updatedCount > 0 {
		w.cache.Remove(ctx, "recent-deaths:8")
		w.cache.Remove(ctx, "recent-deaths:12")
	}

	w.metrics.RecordDeathSync(len(batch), updatedCount)
	return nil
}

type modelsAliveItem struct {
	Qid            string
	NormalizedName string
}
