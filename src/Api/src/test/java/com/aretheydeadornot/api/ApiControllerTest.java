package com.aretheydeadornot.api;

import static org.hamcrest.Matchers.containsString;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.content;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.header;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.aretheydeadornot.api.cache.HybridCache;
import com.aretheydeadornot.api.model.PersonRecord;
import com.aretheydeadornot.api.observability.AppMetrics;
import com.aretheydeadornot.api.repository.PersonRepository;
import com.aretheydeadornot.api.service.DisambiguationService;
import com.aretheydeadornot.api.web.ApiController;
import com.aretheydeadornot.api.web.MetricsFilter;
import com.aretheydeadornot.api.web.PerIpRateLimiter;
import com.aretheydeadornot.api.web.RateLimitFilter;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.SerializationFeature;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.LocalDate;
import java.util.List;
import java.util.Optional;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.converter.StringHttpMessageConverter;
import org.springframework.http.converter.json.MappingJackson2HttpMessageConverter;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.setup.MockMvcBuilders;

class ApiControllerTest {
    private MockMvc mockMvc;

    @BeforeEach
    void setUp() {
        PersonRecord mj = new PersonRecord(
                "Q2831",
                "Michael Jackson",
                LocalDate.of(1958, 8, 29),
                LocalDate.of(2009, 6, 25),
                324,
                List.of("singer")
        );

        PersonRepository stubRepo = new PersonRepository() {
            @Override
            public List<PersonRecord> searchByName(String normalizedName, int limit) {
                return List.of(mj);
            }

            @Override
            public Optional<PersonRecord> getByQid(String qid) {
                return "Q2831".equals(qid) ? Optional.of(mj) : Optional.empty();
            }

            @Override
            public List<PersonRecord> getRecentDeaths(int limit) {
                return List.of(mj);
            }

            @Override
            public List<PersonRecord> getInMemory(List<Short> monthDayKeys, int limit) {
                return List.of(mj);
            }

            @Override
            public void pingReadReplica() {}
        };

        ObjectMapper mapper = new ObjectMapper()
                .registerModule(new JavaTimeModule())
                .disable(SerializationFeature.WRITE_DATES_AS_TIMESTAMPS);

        HybridCache cache = new HybridCache(null, mapper);
        AppMetrics metrics = new AppMetrics();
        PerIpRateLimiter rateLimiter = new PerIpRateLimiter(5, Duration.ofSeconds(10));

        ApiController controller = new ApiController(stubRepo, new DisambiguationService(), cache, metrics);
        mockMvc = MockMvcBuilders.standaloneSetup(controller)
                .setMessageConverters(
                        new StringHttpMessageConverter(StandardCharsets.UTF_8),
                        new MappingJackson2HttpMessageConverter(mapper)
                )
                .addFilters(new MetricsFilter(metrics), new RateLimitFilter(rateLimiter))
                .build();
    }

    @Test
    void verifiesApiContractRateLimitingAndMetrics() throws Exception {
        // 1. Search valid
        mockMvc.perform(get("/api/v1/search").param("name", "Michael Jackson"))
                .andExpect(status().isOk())
                .andExpect(header().exists("X-Query-Time-Ms"))
                .andExpect(jsonPath("$.query").value("Michael Jackson"))
                .andExpect(jsonPath("$.found").value(true))
                .andExpect(jsonPath("$.person.qid").value("Q2831"))
                .andExpect(jsonPath("$.person.isDead").value(true))
                .andExpect(jsonPath("$.person.birthDate").value("1958-08-29"))
                .andExpect(jsonPath("$.person.deathDate").value("2009-06-25"))
                .andExpect(jsonPath("$.person.age").value(50))
                .andExpect(jsonPath("$.didYouMean").isArray());

        // 2. Empty search -> 400
        mockMvc.perform(get("/api/v1/search").param("name", "   "))
                .andExpect(status().isBadRequest());

        // 3. Get by QID -> 200 and 404
        mockMvc.perform(get("/api/v1/person/q2831"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.person.qid").value("Q2831"));

        mockMvc.perform(get("/api/v1/person/Q9999999"))
                .andExpect(status().isNotFound());

        // 4. Recent deaths
        mockMvc.perform(get("/api/v1/recent-deaths").param("limit", "8"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.count").value(1))
                .andExpect(jsonPath("$.items[0].qid").value("Q2831"));

        // 5. 6th request hits per-IP rate limit -> 429
        mockMvc.perform(get("/api/v1/in-memory").param("days", "2").param("limit", "8"))
                .andExpect(status().isTooManyRequests())
                .andExpect(header().exists("Retry-After"));

        // 6. Health & Metrics endpoints (not rate-limited)
        mockMvc.perform(get("/health/live"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.status").value("alive"));

        mockMvc.perform(get("/health/ready"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.status").value("ready"));

        mockMvc.perform(get("/metrics"))
                .andExpect(status().isOk())
                .andExpect(content().string(containsString("http_server_request_duration_seconds")))
                .andExpect(content().string(containsString("atdon_search_requests_total")))
                .andExpect(content().string(containsString("atdon_search_duration_ms_bucket")))
                .andExpect(content().string(containsString("atdon_death_sync_checked_total")))
                .andExpect(content().string(containsString("atdon_death_sync_updated_total")));
    }
}
