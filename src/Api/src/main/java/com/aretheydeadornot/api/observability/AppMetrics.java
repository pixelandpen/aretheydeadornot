package com.aretheydeadornot.api.observability;

import io.prometheus.metrics.core.metrics.Counter;
import io.prometheus.metrics.core.metrics.Histogram;
import io.prometheus.metrics.expositionformats.PrometheusTextFormatWriter;
import io.prometheus.metrics.model.registry.PrometheusRegistry;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import org.springframework.stereotype.Component;

@Component
public class AppMetrics {
    private final PrometheusRegistry registry;
    private final Histogram httpDurationSeconds;
    private final Counter searchRequests;
    private final Histogram searchDurationMs;
    private final Counter deathSyncChecked;
    private final Counter deathSyncUpdated;

    public AppMetrics() {
        this.registry = new PrometheusRegistry();

        this.httpDurationSeconds = Histogram.builder()
                .name("http_server_request_duration_seconds")
                .help("Duration of HTTP server requests in seconds")
                .labelNames("http_response_status_code")
                .classicUpperBounds(0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1.0, 2.5, 5.0, 10.0)
                .register(registry);

        this.searchRequests = Counter.builder()
                .name("atdon_search_requests")
                .help("Total search requests")
                .labelNames("found")
                .register(registry);

        this.searchDurationMs = Histogram.builder()
                .name("atdon_search_duration_ms")
                .help("Search endpoint duration in milliseconds")
                .labelNames("found")
                .classicUpperBounds(1.0, 2.0, 5.0, 10.0, 25.0, 50.0, 100.0, 250.0, 500.0, 1000.0, 2500.0)
                .register(registry);

        this.deathSyncChecked = Counter.builder()
                .name("atdon_death_sync_checked")
                .help("Total alive records checked against Wikidata")
                .register(registry);

        this.deathSyncUpdated = Counter.builder()
                .name("atdon_death_sync_updated")
                .help("Total records updated with newly discovered death dates")
                .register(registry);

        // Pre-initialize label combinations so Grafana panels see series immediately.
        searchRequests.labelValues("true");
        searchRequests.labelValues("false");
        searchDurationMs.labelValues("true");
        searchDurationMs.labelValues("false");
    }

    public void recordHttpRequest(int statusCode, double durationSeconds) {
        httpDurationSeconds.labelValues(Integer.toString(statusCode)).observe(durationSeconds);
    }

    public void recordSearch(boolean found, double durationMs) {
        String label = Boolean.toString(found);
        searchRequests.labelValues(label).inc();
        searchDurationMs.labelValues(label).observe(durationMs);
    }

    public void recordDeathSync(int checkedCount, int updatedCount) {
        if (checkedCount > 0) {
            deathSyncChecked.inc(checkedCount);
        }
        if (updatedCount > 0) {
            deathSyncUpdated.inc(updatedCount);
        }
    }

    public String scrapePrometheusText() throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        PrometheusTextFormatWriter writer = new PrometheusTextFormatWriter(false);
        writer.write(out, registry.scrape());
        return out.toString(StandardCharsets.UTF_8);
    }
}
