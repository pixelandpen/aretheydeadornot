package metrics

import (
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
)

type AppMetrics struct {
	Registry           *prometheus.Registry
	httpDuration       *prometheus.HistogramVec
	searchRequests     *prometheus.CounterVec
	searchDurationMs   *prometheus.HistogramVec
	deathSyncChecked   prometheus.Counter
	deathSyncUpdated   prometheus.Counter
}

func NewAppMetrics() *AppMetrics {
	reg := prometheus.NewRegistry()

	httpDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_server_request_duration_seconds",
			Help:    "Duration of HTTP server requests in seconds",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 10},
		},
		[]string{"http_response_status_code"},
	)

	searchRequests := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "atdon_search_requests_total",
			Help: "Total search requests",
		},
		[]string{"found"},
	)

	searchDurationMs := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "atdon_search_duration_ms",
			Help:    "Search endpoint duration in milliseconds",
			Buckets: []float64{1, 2, 5, 10, 25, 50, 100, 250, 500, 1000, 2500},
		},
		[]string{"found"},
	)

	deathSyncChecked := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "atdon_death_sync_checked_total",
		Help: "Total alive records checked against Wikidata",
	})

	deathSyncUpdated := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "atdon_death_sync_updated_total",
		Help: "Total records updated with newly discovered death dates",
	})

	reg.MustRegister(
		httpDuration,
		searchRequests,
		searchDurationMs,
		deathSyncChecked,
		deathSyncUpdated,
	)

	// Pre-initialize zero series so Grafana dashboards render cleanly before traffic arrives.
	searchRequests.WithLabelValues("true")
	searchRequests.WithLabelValues("false")
	searchDurationMs.WithLabelValues("true")
	searchDurationMs.WithLabelValues("false")

	return &AppMetrics{
		Registry:         reg,
		httpDuration:     httpDuration,
		searchRequests:   searchRequests,
		searchDurationMs: searchDurationMs,
		deathSyncChecked: deathSyncChecked,
		deathSyncUpdated: deathSyncUpdated,
	}
}

func (m *AppMetrics) RecordHTTPRequest(statusCode int, durationSeconds float64) {
	m.httpDuration.WithLabelValues(strconv.Itoa(statusCode)).Observe(durationSeconds)
}

func (m *AppMetrics) RecordSearch(found bool, durationMs float64) {
	label := strconv.FormatBool(found)
	m.searchRequests.WithLabelValues(label).Inc()
	m.searchDurationMs.WithLabelValues(label).Observe(durationMs)
}

func (m *AppMetrics) RecordDeathSync(checkedCount, updatedCount int) {
	if checkedCount > 0 {
		m.deathSyncChecked.Add(float64(checkedCount))
	}
	if updatedCount > 0 {
		m.deathSyncUpdated.Add(float64(updatedCount))
	}
}
