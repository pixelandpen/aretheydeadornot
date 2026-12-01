package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aretheydeadornot-api/internal/cache"
	"aretheydeadornot-api/internal/metrics"
	"aretheydeadornot-api/internal/models"
	"aretheydeadornot-api/internal/service"
)

type stubRepo struct {
	records []models.PersonRecord
	byQid   map[string]models.PersonRecord
	pingErr error
}

func (s *stubRepo) SearchByName(_ context.Context, _ string, _ int) ([]models.PersonRecord, error) {
	return s.records, nil
}
func (s *stubRepo) GetByQid(_ context.Context, qid string) (*models.PersonRecord, error) {
	rec, ok := s.byQid[qid]
	if !ok {
		return nil, nil
	}
	return &rec, nil
}
func (s *stubRepo) GetRecentDeaths(_ context.Context, _ int) ([]models.PersonRecord, error) {
	return s.records, nil
}
func (s *stubRepo) GetInMemory(_ context.Context, _ []int16, _ int) ([]models.PersonRecord, error) {
	return s.records, nil
}
func (s *stubRepo) PingReadReplica(_ context.Context) error {
	return s.pingErr
}

func TestHandlers_ContractParity(t *testing.T) {
	birth := models.NewDateOnly(1958, time.August, 29)
	death := models.NewDateOnly(2009, time.June, 25)
	mj := models.PersonRecord{
		Qid:         "Q2831",
		Name:        "Michael Jackson",
		BirthDate:   &birth,
		DeathDate:   &death,
		Sitelinks:   324,
		Occupations: []string{"singer"},
	}

	repo := &stubRepo{
		records: []models.PersonRecord{mj},
		byQid:   map[string]models.PersonRecord{"Q2831": mj},
	}
	hc := cache.NewHybridCache(nil, nil)
	defer hc.Close()
	rl := NewPerIPRateLimiter(5, 10*time.Second)
	defer rl.Close()

	srv := NewServer(repo, service.NewDisambiguationService(nil), hc, metrics.NewAppMetrics(), rl)
	srv.nowFunc = func() time.Time { return time.Date(2026, time.November, 30, 12, 0, 0, 0, time.UTC) }
	handler := srv.Routes()

	// 1. Search valid
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?name=Michael%20Jackson", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("X-Query-Time-Ms") == "" {
		t.Fatal("missing X-Query-Time-Ms header")
	}
	var sr models.SearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if !sr.Found || sr.Person == nil || sr.Person.Qid != "Q2831" || !sr.Person.IsDead || sr.Person.Age == nil || *sr.Person.Age != 50 {
		t.Fatalf("unexpected search response: %+v", sr)
	}

	// 2. Search empty -> 400
	req = httptest.NewRequest(http.MethodGet, "/api/v1/search?name=+++", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty search status = %d, want 400", rec.Code)
	}

	// 3. Get by QID -> 200 and 404
	req = httptest.NewRequest(http.MethodGet, "/api/v1/person/q2831", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("person status = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/person/Q9999999", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing person status = %d, want 404", rec.Code)
	}

	// 4. Recent deaths & In memory
	req = httptest.NewRequest(http.MethodGet, "/api/v1/recent-deaths?limit=8", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("recent-deaths status = %d, want 200", rec.Code)
	}

	// 5. Rate limit exceeded on 6th request from same IP
	req = httptest.NewRequest(http.MethodGet, "/api/v1/in-memory?days=2&limit=8", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 6th request, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After header on 429")
	}

	// 6. Health & Metrics endpoints (not rate-limited)
	req = httptest.NewRequest(http.MethodGet, "/health/live", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health/live status = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, metricName := range []string{
		"http_server_request_duration_seconds",
		"atdon_search_requests_total",
		"atdon_search_duration_ms",
		"atdon_death_sync_checked_total",
		"atdon_death_sync_updated_total",
	} {
		if !strings.Contains(body, metricName) {
			t.Errorf("metrics output missing %s", metricName)
		}
	}
}
