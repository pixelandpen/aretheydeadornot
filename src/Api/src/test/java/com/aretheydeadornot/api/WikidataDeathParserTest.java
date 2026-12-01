package com.aretheydeadornot.api;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.aretheydeadornot.api.service.WikidataDeathParser;
import java.time.LocalDate;
import java.util.Map;
import org.junit.jupiter.api.Test;

class WikidataDeathParserTest {
    @Test
    void extractsDayPrecisionP570() {
        String json = """
                {
                  "entities": {
                    "Q7611527": {
                      "claims": {
                        "P570": [
                          {
                            "mainsnak": {
                              "datavalue": {
                                "value": {
                                  "time": "+2026-11-14T00:00:00Z",
                                  "precision": 11
                                }
                              }
                            }
                          }
                        ]
                      }
                    },
                    "Q999999": {
                      "claims": {}
                    }
                  }
                }
                """;

        Map<String, LocalDate> result = WikidataDeathParser.parseDeathDates(json);
        assertEquals(1, result.size());
        assertEquals(LocalDate.of(2026, 11, 14), result.get("Q7611527"));
    }

    @Test
    void ignoresLowPrecisionDates() {
        String json = """
                {
                  "entities": {
                    "Q123": {
                      "claims": {
                        "P570": [
                          {
                            "mainsnak": {
                              "datavalue": {
                                "value": {
                                  "time": "+2026-00-00T00:00:00Z",
                                  "precision": 9
                                }
                              }
                            }
                          }
                        ]
                      }
                    }
                  }
                }
                """;

        Map<String, LocalDate> result = WikidataDeathParser.parseDeathDates(json);
        assertTrue(result.isEmpty());
    }
}
