package com.aretheydeadornot.api.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.time.LocalDate;
import java.time.format.DateTimeFormatter;
import java.time.format.DateTimeParseException;
import java.util.Iterator;
import java.util.Map;
import java.util.TreeMap;

public final class WikidataDeathParser {
    private static final ObjectMapper MAPPER = new ObjectMapper();
    private static final DateTimeFormatter ISO_DATE = DateTimeFormatter.ofPattern("yyyy-MM-dd");

    private WikidataDeathParser() {}

    /**
     * Extracts P570 (date of death) values from a Wikidata wbgetentities JSON response.
     * Expects precision >= 11 (day precision) and ISO-like time strings such as "+2026-11-14T00:00:00Z".
     */
    public static Map<String, LocalDate> parseDeathDates(String json) {
        Map<String, LocalDate> results = new TreeMap<>(String.CASE_INSENSITIVE_ORDER);
        if (json == null || json.isBlank()) {
            return results;
        }

        try {
            JsonNode root = MAPPER.readTree(json);
            JsonNode entities = root.path("entities");
            if (!entities.isObject()) {
                return results;
            }

            Iterator<Map.Entry<String, JsonNode>> fields = entities.fields();
            while (fields.hasNext()) {
                Map.Entry<String, JsonNode> entry = fields.next();
                JsonNode p570 = entry.getValue().path("claims").path("P570");
                if (!p570.isArray()) {
                    continue;
                }

                for (JsonNode claim : p570) {
                    JsonNode value = claim.path("mainsnak").path("datavalue").path("value");
                    if (value.isMissingNode() || !value.isObject()) {
                        continue;
                    }

                    JsonNode precisionNode = value.get("precision");
                    if (precisionNode != null && precisionNode.isInt() && precisionNode.intValue() < 11) {
                        continue;
                    }

                    JsonNode timeNode = value.get("time");
                    if (timeNode == null || !timeNode.isTextual()) {
                        continue;
                    }

                    String raw = timeNode.asText();
                    while (raw.startsWith("+")) {
                        raw = raw.substring(1);
                    }
                    if (raw.length() >= 10) {
                        try {
                            LocalDate deathDate = LocalDate.parse(raw.substring(0, 10), ISO_DATE);
                            results.put(entry.getKey(), deathDate);
                            break;
                        } catch (DateTimeParseException ignored) {
                            // Ignore malformed dates
                        }
                    }
                }
            }
        } catch (Exception ignored) {
            // Return empty map on malformed JSON
        }

        return results;
    }
}
