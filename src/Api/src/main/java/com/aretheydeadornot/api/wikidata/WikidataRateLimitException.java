package com.aretheydeadornot.api.wikidata;

import java.time.Duration;

public class WikidataRateLimitException extends RuntimeException {
    private final Duration retryAfter;

    public WikidataRateLimitException(Duration retryAfter) {
        super(String.format("Wikidata rate-limited request; retry after %ds.", retryAfter.toSeconds()));
        this.retryAfter = retryAfter;
    }

    public Duration getRetryAfter() {
        return retryAfter;
    }
}
