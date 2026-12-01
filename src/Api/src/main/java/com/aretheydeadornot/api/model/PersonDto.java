package com.aretheydeadornot.api.model;

import com.fasterxml.jackson.annotation.JsonProperty;
import java.time.LocalDate;
import java.util.List;

public record PersonDto(
        String qid,
        String name,
        @JsonProperty("isDead") boolean isDead,
        LocalDate birthDate,
        LocalDate deathDate,
        Integer age,
        int sitelinks,
        List<String> occupations,
        String wikidataUrl
) {
    public PersonDto {
        occupations = occupations == null ? List.of() : List.copyOf(occupations);
    }

    public static PersonDto fromRecord(PersonRecord record) {
        return fromRecord(record, null);
    }

    public static PersonDto fromRecord(PersonRecord record, LocalDate referenceDate) {
        return new PersonDto(
                record.qid(),
                record.name(),
                record.isDead(),
                record.birthDate(),
                record.deathDate(),
                record.computeAge(referenceDate),
                record.sitelinks(),
                record.occupations(),
                record.wikidataUrl()
        );
    }
}
