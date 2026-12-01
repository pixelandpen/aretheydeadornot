package com.aretheydeadornot.api.web;

import com.aretheydeadornot.api.cache.HybridCache;
import com.aretheydeadornot.api.model.DidYouMeanCandidate;
import com.aretheydeadornot.api.model.PersonDto;
import com.aretheydeadornot.api.model.PersonRecord;
import com.aretheydeadornot.api.model.SearchResponse;
import com.aretheydeadornot.api.model.SearchResponse.InMemoryResponse;
import com.aretheydeadornot.api.model.SearchResponse.RecentDeathsResponse;
import com.aretheydeadornot.api.observability.AppMetrics;
import com.aretheydeadornot.api.repository.PersonRepository;
import com.aretheydeadornot.api.service.DisambiguationService;
import com.aretheydeadornot.api.service.InMemoryWindowCalculator;
import com.aretheydeadornot.api.service.NameNormalizer;
import com.fasterxml.jackson.core.type.TypeReference;
import java.io.IOException;
import java.time.Duration;
import java.time.LocalDate;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class ApiController {
    private static final String QUERY_TIME_HEADER = "X-Query-Time-Ms";

    private static final TypeReference<CachedSearchResult> SEARCH_CACHE_TYPE = new TypeReference<>() {};
    private static final TypeReference<CachedPerson> PERSON_CACHE_TYPE = new TypeReference<>() {};
    private static final TypeReference<List<PersonDto>> PERSON_LIST_CACHE_TYPE = new TypeReference<>() {};

    private record CachedSearchResult(
            boolean found,
            PersonDto person,
            List<DidYouMeanCandidate> didYouMean
    ) {}

    private record CachedPerson(PersonDto person) {}

    private final PersonRepository repository;
    private final DisambiguationService disambiguation;
    private final HybridCache cache;
    private final AppMetrics metrics;

    public ApiController(
            PersonRepository repository,
            DisambiguationService disambiguation,
            HybridCache cache,
            AppMetrics metrics
    ) {
        this.repository = repository;
        this.disambiguation = disambiguation;
        this.cache = cache;
        this.metrics = metrics;
    }

    @GetMapping(value = "/metrics", produces = "text/plain; version=0.0.4; charset=utf-8")
    public ResponseEntity<String> metrics() throws IOException {
        return ResponseEntity.ok()
                .header(HttpHeaders.CONTENT_TYPE, "text/plain; version=0.0.4; charset=utf-8")
                .body(metrics.scrapePrometheusText());
    }

    @GetMapping("/health/live")
    public ResponseEntity<Map<String, String>> healthLive() {
        return ResponseEntity.ok(Map.of("status", "alive"));
    }

    @GetMapping("/health/ready")
    public ResponseEntity<Map<String, Object>> healthReady() {
        try {
            repository.pingReadReplica();
            return ResponseEntity.ok(Map.of("status", "ready"));
        } catch (Exception ex) {
            return ResponseEntity.status(HttpStatus.SERVICE_UNAVAILABLE)
                    .contentType(MediaType.APPLICATION_PROBLEM_JSON)
                    .body(Map.of(
                            "title", "Read replica unavailable",
                            "detail", ex.getMessage() != null ? ex.getMessage() : "Database unavailable",
                            "status", HttpStatus.SERVICE_UNAVAILABLE.value()
                    ));
        }
    }

    @GetMapping("/api/v1/search")
    public ResponseEntity<?> search(@RequestParam(name = "name", required = false) String name) {
        long startNanos = System.nanoTime();
        String normalized = NameNormalizer.normalize(name);

        if (normalized.isEmpty()) {
            return ResponseEntity.badRequest()
                    .body(Map.of("error", "Query parameter 'name' is required."));
        }

        String cacheKey = "search:" + normalized;
        CachedSearchResult cached = cache.getOrCreate(cacheKey, SEARCH_CACHE_TYPE, () -> {
            List<PersonRecord> matches = repository.searchByName(normalized, 5);
            DisambiguationService.Result result = disambiguation.selectBestMatch(matches);
            PersonDto dto = result.primary() == null ? null : PersonDto.fromRecord(result.primary());
            return new CachedSearchResult(result.primary() != null, dto, result.didYouMean());
        });

        long elapsedNanos = System.nanoTime() - startNanos;
        long elapsedMs = elapsedNanos / 1_000_000L;
        metrics.recordSearch(cached.found(), elapsedNanos / 1_000_000.0);

        SearchResponse body = new SearchResponse(
                name.trim(),
                cached.found(),
                cached.person(),
                cached.didYouMean(),
                elapsedMs
        );
        return ResponseEntity.ok()
                .header(QUERY_TIME_HEADER, Long.toString(elapsedMs))
                .body(body);
    }

    @GetMapping("/api/v1/person/{qid}")
    public ResponseEntity<?> getByQid(@PathVariable("qid") String qid) {
        long startNanos = System.nanoTime();
        String cleanQid = qid.trim().toUpperCase(Locale.ROOT);

        CachedPerson cached = cache.getOrCreate("person:" + cleanQid, PERSON_CACHE_TYPE, () -> {
            Optional<PersonRecord> rec = repository.getByQid(cleanQid);
            return new CachedPerson(rec.map(PersonDto::fromRecord).orElse(null));
        });

        long elapsedMs = (System.nanoTime() - startNanos) / 1_000_000L;

        if (cached.person() == null) {
            return ResponseEntity.status(HttpStatus.NOT_FOUND)
                    .header(QUERY_TIME_HEADER, Long.toString(elapsedMs))
                    .body(Map.of("error", "Person '" + cleanQid + "' not found."));
        }

        SearchResponse body = new SearchResponse(
                cached.person().name(),
                true,
                cached.person(),
                List.of(),
                elapsedMs
        );
        return ResponseEntity.ok()
                .header(QUERY_TIME_HEADER, Long.toString(elapsedMs))
                .body(body);
    }

    @GetMapping("/api/v1/recent-deaths")
    public ResponseEntity<RecentDeathsResponse> recentDeaths(
            @RequestParam(name = "limit", required = false) Integer limit
    ) {
        long startNanos = System.nanoTime();
        int clampedLimit = Math.clamp(limit != null ? limit : 12, 1, 50);

        HybridCache.EntryOptions opts = new HybridCache.EntryOptions(
                Duration.ofMinutes(15),
                Duration.ofMinutes(5)
        );
        List<PersonDto> items = cache.getOrCreate(
                "recent-deaths:" + clampedLimit,
                opts,
                PERSON_LIST_CACHE_TYPE,
                () -> repository.getRecentDeaths(clampedLimit).stream()
                        .map(PersonDto::fromRecord)
                        .toList()
        );

        long elapsedMs = (System.nanoTime() - startNanos) / 1_000_000L;
        return ResponseEntity.ok()
                .header(QUERY_TIME_HEADER, Long.toString(elapsedMs))
                .body(new RecentDeathsResponse(items.size(), elapsedMs, items));
    }

    @GetMapping("/api/v1/in-memory")
    public ResponseEntity<InMemoryResponse> inMemory(
            @RequestParam(name = "days", required = false) Integer days,
            @RequestParam(name = "limit", required = false) Integer limit
    ) {
        long startNanos = System.nanoTime();
        int radius = Math.clamp(days != null ? days : 2, 1, 7);
        int clampedLimit = Math.clamp(limit != null ? limit : 12, 1, 50);
        LocalDate today = LocalDate.now(ZoneOffset.UTC);
        List<Short> keys = InMemoryWindowCalculator.getMonthDayKeys(today, radius);

        String cacheKey = String.format("in-memory:%s:d%d:l%d", today, radius, clampedLimit);
        HybridCache.EntryOptions opts = new HybridCache.EntryOptions(
                Duration.ofHours(6),
                Duration.ofMinutes(30)
        );

        List<PersonDto> items = cache.getOrCreate(
                cacheKey,
                opts,
                PERSON_LIST_CACHE_TYPE,
                () -> repository.getInMemory(keys, clampedLimit).stream()
                        .map(r -> PersonDto.fromRecord(r, today))
                        .toList()
        );

        long elapsedMs = (System.nanoTime() - startNanos) / 1_000_000L;
        return ResponseEntity.ok()
                .header(QUERY_TIME_HEADER, Long.toString(elapsedMs))
                .body(new InMemoryResponse(today, radius, items.size(), elapsedMs, items));
    }
}
