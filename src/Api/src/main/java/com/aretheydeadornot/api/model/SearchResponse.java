package com.aretheydeadornot.api.model;

import java.time.LocalDate;
import java.util.List;

public record SearchResponse(
        String query,
        boolean found,
        PersonDto person,
        List<DidYouMeanCandidate> didYouMean,
        long queryTimeMs
) {
    public SearchResponse {
        didYouMean = didYouMean == null ? List.of() : List.copyOf(didYouMean);
    }

    public record RecentDeathsResponse(
            int count,
            long queryTimeMs,
            List<PersonDto> items
    ) {
        public RecentDeathsResponse {
            items = items == null ? List.of() : List.copyOf(items);
        }
    }

    public record InMemoryResponse(
            LocalDate date,
            int radiusDays,
            int count,
            long queryTimeMs,
            List<PersonDto> items
    ) {
        public InMemoryResponse {
            items = items == null ? List.of() : List.copyOf(items);
        }
    }

    public record AlivePersonCursorItem(
            String qid,
            String normalizedName,
            int sitelinks
    ) {}
}
