package com.aretheydeadornot.api.wikidata;

import com.aretheydeadornot.api.service.WikidataDeathParser;
import java.io.IOException;
import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZonedDateTime;
import java.time.format.DateTimeFormatter;
import java.util.List;
import java.util.Map;
import java.util.stream.Collectors;
import org.springframework.stereotype.Component;

@Component
public class WikidataDeathClient {
    private static final String USER_AGENT =
            "AreTheyDeadOrNot-DeathSync/1.0 (https://github.com/pixelandpen/aretheydeadornot)";

    private final HttpClient httpClient;

    public WikidataDeathClient() {
        this.httpClient = HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(10))
                .build();
    }

    public Map<String, LocalDate> fetchDeathDates(List<String> qids) throws IOException, InterruptedException {
        if (qids == null || qids.isEmpty()) {
            return Map.of();
        }

        String joinedIds = qids.stream().limit(50).collect(Collectors.joining("|"));
        String encodedIds = URLEncoder.encode(joinedIds, StandardCharsets.UTF_8);
        URI uri = URI.create(
                "https://www.wikidata.org/w/api.php?action=wbgetentities&ids=" + encodedIds + "&props=claims&format=json"
        );

        HttpRequest request = HttpRequest.newBuilder(uri)
                .timeout(Duration.ofSeconds(15))
                .header("User-Agent", USER_AGENT)
                .GET()
                .build();

        HttpResponse<String> response = httpClient.send(request, HttpResponse.BodyHandlers.ofString());
        int status = response.statusCode();
        if (status == 429 || status == 503) {
            Duration retryAfter = parseRetryAfter(response.headers().firstValue("Retry-After").orElse(null));
            throw new WikidataRateLimitException(retryAfter);
        }
        if (status < 200 || status >= 300) {
            throw new IOException("Wikidata API returned HTTP " + status);
        }

        return WikidataDeathParser.parseDeathDates(response.body());
    }

    private static Duration parseRetryAfter(String header) {
        if (header == null || header.isBlank()) {
            return Duration.ofSeconds(30);
        }
        String trimmed = header.trim();
        try {
            long seconds = Long.parseLong(trimmed);
            return seconds > 0 ? Duration.ofSeconds(seconds) : Duration.ofSeconds(30);
        } catch (NumberFormatException ignored) {
            try {
                ZonedDateTime target = ZonedDateTime.parse(trimmed, DateTimeFormatter.RFC_1123_DATE_TIME);
                Duration d = Duration.between(Instant.now(), target.toInstant());
                return !d.isNegative() && !d.isZero() ? d : Duration.ofSeconds(30);
            } catch (Exception ignored2) {
                return Duration.ofSeconds(30);
            }
        }
    }
}
