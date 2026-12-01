package com.aretheydeadornot.api.model;

import com.fasterxml.jackson.annotation.JsonProperty;
import java.time.LocalDate;
import java.util.List;

public record DidYouMeanCandidate(
        String qid,
        String name,
        @JsonProperty("isDead") boolean isDead,
        LocalDate birthDate,
        LocalDate deathDate,
        int sitelinks,
        List<String> occupations
) {
    public DidYouMeanCandidate {
        occupations = occupations == null ? List.of() : List.copyOf(occupations);
    }
}
