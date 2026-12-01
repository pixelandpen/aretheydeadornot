package com.aretheydeadornot.api;

import static org.junit.jupiter.api.Assertions.assertEquals;

import com.aretheydeadornot.api.service.NameNormalizer;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

class NameNormalizerTest {
    @ParameterizedTest
    @CsvSource(
            value = {
                "'Michael Jackson', 'michael jackson'",
                "'  Michael   Jackson  ', 'michael jackson'",
                "'Joséphine Baker', 'josephine baker'",
                "'Pelé', 'pele'",
                "'', ''",
                "'   ', ''",
                "NULL, ''"
            },
            nullValues = "NULL"
    )
    void normalizeProducesExpectedCanonicalForm(String input, String expected) {
        assertEquals(expected, NameNormalizer.normalize(input));
    }
}
