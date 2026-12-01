package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aretheydeadornot-api/internal/cache"
	"aretheydeadornot-api/internal/metrics"
	"aretheydeadornot-api/internal/models"
	"aretheydeadornot-api/internal/repository"
	"aretheydeadornot-api/internal/service"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type cachedSearchResult struct {
	Found      bool                         `json:"found"`
	Person     *models.PersonDto            `json:"person"`
	DidYouMean []models.DidYouMeanCandidate `json:"didYouMean"`
}

type Server struct {
	repo           repository.PersonRepository
	disambiguation *service.DisambiguationService
	cache          *cache.HybridCache
	metrics        *metrics.AppMetrics
	rateLimiter    *PerIPRateLimiter
	nowFunc        func() time.Time
}

func NewServer(
	repo repository.PersonRepository,
	disambiguation *service.DisambiguationService,
	hybridCache *cache.HybridCache,
	appMetrics *metrics.AppMetrics,
	rateLimiter *PerIPRateLimiter,
) *Server {
	return &Server{
		repo:           repo,
		disambiguation: disambiguation,
		cache:          hybridCache,
		metrics:        appMetrics,
		rateLimiter:    rateLimiter,
		nowFunc:        func() time.Time { return time.Now().UTC() },
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /metrics", promhttp.HandlerFor(s.metrics.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /health/live", s.handleHealthLive)
	mux.HandleFunc("GET /health/ready", s.handleHealthReady)

	mux.Handle("GET /api/v1/search", s.withRateLimit(http.HandlerFunc(s.handleSearch)))
	mux.Handle("GET /api/v1/person/{qid}", s.withRateLimit(http.HandlerFunc(s.handleGetByQid)))
	mux.Handle("GET /api/v1/recent-deaths", s.withRateLimit(http.HandlerFunc(s.handleRecentDeaths)))
	mux.Handle("GET /api/v1/in-memory", s.withRateLimit(http.HandlerFunc(s.handleInMemory)))

	return s.withCORS(s.withHTTPMetrics(mux))
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Allow-Methods", "*")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.statusCode = code
	sr.ResponseWriter.WriteHeader(code)
}

func (s *Server) withHTTPMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.metrics.RecordHTTPRequest(rec.statusCode, time.Since(start).Seconds())
	})
}

func (s *Server) withRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.rateLimiter != nil {
			ip := ExtractClientIP(r)
			allowed, retryAfter := s.rateLimiter.Allow(ip)
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				writeJSON(w, http.StatusTooManyRequests, map[string]string{
					"error": "Rate limit exceeded. Please slow down.",
				})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealthLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

func (s *Server) handleHealthReady(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.PingReadReplica(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"title":  "Read replica unavailable",
			"detail": err.Error(),
			"status": http.StatusServiceUnavailable,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rawName := r.URL.Query().Get("name")
	normalized := service.NormalizeName(rawName)

	if normalized == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Query parameter 'name' is required.",
		})
		return
	}

	cacheKey := "search:" + normalized
	cached, err := cache.GetOrCreate(r.Context(), s.cache, cacheKey, nil, func(ctx context.Context) (cachedSearchResult, error) {
		matches, err := s.repo.SearchByName(ctx, normalized, 5)
		if err != nil {
			return cachedSearchResult{}, err
		}
		primary, didYouMean := s.disambiguation.SelectBestMatch(matches)
		var personDto *models.PersonDto
		if primary != nil {
			dto := models.PersonDtoFromRecord(*primary, nil)
			personDto = &dto
		}
		if didYouMean == nil {
			didYouMean = []models.DidYouMeanCandidate{}
		}
		return cachedSearchResult{
			Found:      primary != nil,
			Person:     personDto,
			DidYouMean: didYouMean,
		}, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Search failed."})
		return
	}

	elapsed := time.Since(start)
	elapsedMs := elapsed.Milliseconds()
	s.metrics.RecordSearch(cached.Found, float64(elapsed.Microseconds())/1000.0)
	w.Header().Set("X-Query-Time-Ms", strconv.FormatInt(elapsedMs, 10))

	didYouMean := cached.DidYouMean
	if didYouMean == nil {
		didYouMean = []models.DidYouMeanCandidate{}
	}

	writeJSON(w, http.StatusOK, models.SearchResponse{
		Query:       strings.TrimSpace(rawName),
		Found:       cached.Found,
		Person:      cached.Person,
		DidYouMean:  didYouMean,
		QueryTimeMs: elapsedMs,
	})
}

func (s *Server) handleGetByQid(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	cleanQid := strings.ToUpper(strings.TrimSpace(r.PathValue("qid")))

	person, err := cache.GetOrCreate(r.Context(), s.cache, "person:"+cleanQid, nil, func(ctx context.Context) (*models.PersonDto, error) {
		record, err := s.repo.GetByQid(ctx, cleanQid)
		if err != nil {
			return nil, err
		}
		if record == nil {
			return nil, nil
		}
		dto := models.PersonDtoFromRecord(*record, nil)
		return &dto, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Lookup failed."})
		return
	}

	elapsedMs := time.Since(start).Milliseconds()
	w.Header().Set("X-Query-Time-Ms", strconv.FormatInt(elapsedMs, 10))

	if person == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "Person '" + cleanQid + "' not found.",
		})
		return
	}

	writeJSON(w, http.StatusOK, models.SearchResponse{
		Query:       person.Name,
		Found:       true,
		Person:      person,
		DidYouMean:  []models.DidYouMeanCandidate{},
		QueryTimeMs: elapsedMs,
	})
}

func (s *Server) handleRecentDeaths(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	limit := clampInt(parseOptionalInt(r.URL.Query().Get("limit"), 12), 1, 50)

	cacheKey := "recent-deaths:" + strconv.Itoa(limit)
	opts := &cache.EntryOptions{
		Expiration:           15 * time.Minute,
		LocalCacheExpiration: 5 * time.Minute,
	}

	items, err := cache.GetOrCreate(r.Context(), s.cache, cacheKey, opts, func(ctx context.Context) ([]models.PersonDto, error) {
		records, err := s.repo.GetRecentDeaths(ctx, limit)
		if err != nil {
			return nil, err
		}
		dtos := make([]models.PersonDto, 0, len(records))
		for _, rec := range records {
			dtos = append(dtos, models.PersonDtoFromRecord(rec, nil))
		}
		return dtos, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch recent deaths."})
		return
	}
	if items == nil {
		items = []models.PersonDto{}
	}

	elapsedMs := time.Since(start).Milliseconds()
	w.Header().Set("X-Query-Time-Ms", strconv.FormatInt(elapsedMs, 10))

	writeJSON(w, http.StatusOK, models.RecentDeathsResponse{
		Count:       len(items),
		QueryTimeMs: elapsedMs,
		Items:       items,
	})
}

func (s *Server) handleInMemory(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	radius := clampInt(parseOptionalInt(r.URL.Query().Get("days"), 2), 1, 7)
	limit := clampInt(parseOptionalInt(r.URL.Query().Get("limit"), 12), 1, 50)
	today := models.DateOnlyFromTime(s.nowFunc())
	keys := service.GetMonthDayKeys(today, radius)

	cacheKey := "in-memory:" + today.String() + ":d" + strconv.Itoa(radius) + ":l" + strconv.Itoa(limit)
	opts := &cache.EntryOptions{
		Expiration:           6 * time.Hour,
		LocalCacheExpiration: 30 * time.Minute,
	}

	items, err := cache.GetOrCreate(r.Context(), s.cache, cacheKey, opts, func(ctx context.Context) ([]models.PersonDto, error) {
		records, err := s.repo.GetInMemory(ctx, keys, limit)
		if err != nil {
			return nil, err
		}
		dtos := make([]models.PersonDto, 0, len(records))
		for _, rec := range records {
			dtos = append(dtos, models.PersonDtoFromRecord(rec, &today))
		}
		return dtos, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch in-memory records."})
		return
	}
	if items == nil {
		items = []models.PersonDto{}
	}

	elapsedMs := time.Since(start).Milliseconds()
	w.Header().Set("X-Query-Time-Ms", strconv.FormatInt(elapsedMs, 10))

	writeJSON(w, http.StatusOK, models.InMemoryResponse{
		Date:        today.String(),
		RadiusDays:  radius,
		Count:       len(items),
		QueryTimeMs: elapsedMs,
		Items:       items,
	})
}

func parseOptionalInt(raw string, fallback int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	val, err := strconv.Atoi(trimmed)
	if err != nil {
		return fallback
	}
	return val
}

func clampInt(val, minVal, maxVal int) int {
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}
