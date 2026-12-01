package com.aretheydeadornot.api.model;

import java.time.LocalDate;
import java.time.ZoneOffset;
import java.util.List;

public record PersonRecord(
        String qid,
        String name,
        LocalDate birthDate,
        LocalDate deathDate,
        int sitelinks,
        List<String> occupations
) {
    public PersonRecord {
        occupations = occupations == null ? List.of() : List.copyOf(occupations);
    }

    public boolean isDead() {
        return deathDate != null;
    }

    public Integer computeAge() {
        return computeAge(null);
    }

    public Integer computeAge(LocalDate referenceDate) {
        if (birthDate == null) {
            return null;
        }
        LocalDate end = deathDate != null
                ? deathDate
                : (referenceDate != null ? referenceDate : LocalDate.now(ZoneOffset.UTC));
        int age = end.getYear() - birthDate.getYear();
        if (end.isBefore(birthDate.plusYears(age))) {
            age--;
        }
        return age >= 0 ? age : null;
    }

    public String wikidataUrl() {
        return "https://www.wikidata.org/wiki/" + qid;
    }
}
