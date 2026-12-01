package com.aretheydeadornot.api.worker;

import com.aretheydeadornot.api.cache.HybridCache;
import com.aretheydeadornot.api.config.AppConfig;
import com.aretheydeadornot.api.model.SearchResponse.AlivePersonCursorItem;
import com.aretheydeadornot.api.observability.AppMetrics;
import com.aretheydeadornot.api.repository.DeathSyncRepository;
import com.aretheydeadornot.api.wikidata.WikidataDeathClient;
import com.aretheydeadornot.api.wikidata.WikidataRateLimitException;
import jakarta.annotation.PostConstruct;
import jakarta.annotation.PreDestroy;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicBoolean;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Component;

/**
 * Tiered background sync against Wikidata P570:
 * - Priority Tier (sitelinks >= PriorityMinSitelinks): refreshed first every PriorityRefreshHours (e.g. daily).
 * - Long-Tail Tier (sitelinks < PriorityMinSitelinks): scanned continuously between priority cycles.
 */
@Component
public class DeathSyncWorker {
    private static final Logger log = LoggerFactory.getLogger(DeathSyncWorker.class);

    private enum SyncTier { PRIORITY, LONG_TAIL }

    private final DeathSyncRepository repository;
    private final WikidataDeathClient wikidataClient;
    private final HybridCache cache;
    private final AppMetrics metrics;
    private final AppConfig config;

    private final AtomicBoolean running = new AtomicBoolean(false);
    private Thread workerThread;

    private SyncTier tier = SyncTier.PRIORITY;
    private Instant lastPriorityStartUtc = Instant.now();
    private Integer priorityLastSitelinks;
    private String priorityLastQid;
    private Integer longTailLastSitelinks;
    private String longTailLastQid;

    public DeathSyncWorker(
            DeathSyncRepository repository,
            WikidataDeathClient wikidataClient,
            HybridCache cache,
            AppMetrics metrics,
            AppConfig config
    ) {
        this.repository = repository;
        this.wikidataClient = wikidataClient;
        this.cache = cache;
        this.metrics = metrics;
        this.config = config;
    }

    @PostConstruct
    public void start() {
        if (!config.deathSyncEnabled()) {
            log.info("DeathSyncWorker is disabled (set DeathSync__Enabled=true to enable).");
            return;
        }
        if (running.compareAndSet(false, true)) {
            this.workerThread = Thread.ofVirtual().name("death-sync-worker").start(this::runLoop);
        }
    }

    @PreDestroy
    public void stop() {
        running.set(false);
        if (workerThread != null) {
            workerThread.interrupt();
        }
    }

    private void runLoop() {
        log.info(
                "DeathSyncWorker started (batchSize={}, intervalSeconds={}, priorityMinSitelinks={}, priorityRefreshHours={}).",
                config.deathSyncBatchSize(),
                config.deathSyncIntervalSeconds(),
                config.deathSyncPriorityMinSitelinks(),
                config.deathSyncPriorityRefreshHours()
        );

        try {
            // Short startup delay so readiness probes pass immediately
            Thread.sleep(Duration.ofSeconds(5));
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return;
        }

        Duration interval = Duration.ofSeconds(config.deathSyncIntervalSeconds());
        Duration refreshWindow = Duration.ofHours(config.deathSyncPriorityRefreshHours());

        while (running.get() && !Thread.currentThread().isInterrupted()) {
            try {
                if (tier == SyncTier.LONG_TAIL
                        && Duration.between(lastPriorityStartUtc, Instant.now()).compareTo(refreshWindow) >= 0) {
                    log.info("Starting daily Priority Tier sync (sitelinks >= {}).", config.deathSyncPriorityMinSitelinks());
                    tier = SyncTier.PRIORITY;
                    priorityLastSitelinks = null;
                    priorityLastQid = null;
                    lastPriorityStartUtc = Instant.now();
                }

                processNextBatch();
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                break;
            } catch (WikidataRateLimitException ex) {
                log.warn("Wikidata rate limit hit; backing off for {}s.", ex.getRetryAfter().toSeconds());
                try {
                    Thread.sleep(ex.getRetryAfter());
                } catch (InterruptedException ie) {
                    Thread.currentThread().interrupt();
                    break;
                }
            } catch (Exception ex) {
                log.warn("DeathSyncWorker batch failed; will retry next interval: {}", ex.getMessage());
            }

            try {
                Thread.sleep(interval);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                break;
            }
        }
    }

    private void processNextBatch() throws Exception {
        int batchSize = config.deathSyncBatchSize();
        int minSitelinks = config.deathSyncPriorityMinSitelinks();

        List<AlivePersonCursorItem> batch;
        if (tier == SyncTier.PRIORITY) {
            batch = repository.getNextAliveBatch(
                    priorityLastSitelinks,
                    priorityLastQid,
                    batchSize,
                    minSitelinks,
                    null
            );
            if (batch.isEmpty()) {
                log.info("Priority Tier pass complete; resuming Long-Tail Tier.");
                tier = SyncTier.LONG_TAIL;
                priorityLastSitelinks = null;
                priorityLastQid = null;
                return;
            }
            AlivePersonCursorItem last = batch.getLast();
            priorityLastSitelinks = last.sitelinks();
            priorityLastQid = last.qid();
        } else {
            batch = repository.getNextAliveBatch(
                    longTailLastSitelinks,
                    longTailLastQid,
                    batchSize,
                    null,
                    minSitelinks
            );
            if (batch.isEmpty()) {
                log.info("Long-Tail Tier pass complete; wrapping cursor.");
                longTailLastSitelinks = null;
                longTailLastQid = null;
                return;
            }
            AlivePersonCursorItem last = batch.getLast();
            longTailLastSitelinks = last.sitelinks();
            longTailLastQid = last.qid();
        }

        List<String> qids = batch.stream().map(AlivePersonCursorItem::qid).toList();
        Map<String, LocalDate> deathDates = wikidataClient.fetchDeathDates(qids);
        int updatedCount = 0;

        for (AlivePersonCursorItem item : batch) {
            LocalDate deathDate = deathDates.get(item.qid());
            if (deathDate == null) {
                continue;
            }

            if (repository.markDeceased(item.qid(), deathDate)) {
                updatedCount++;
                log.info("Marked {} ({}) deceased as of {}.", item.qid(), item.normalizedName(), deathDate);
                cache.remove("person:" + item.qid());
                if (item.normalizedName() != null && !item.normalizedName().isEmpty()) {
                    cache.remove("search:" + item.normalizedName());
                }
            }
        }

        if (updatedCount > 0) {
            cache.remove("recent-deaths:8");
            cache.remove("recent-deaths:12");
        }

        metrics.recordDeathSync(batch.size(), updatedCount);
    }
}
