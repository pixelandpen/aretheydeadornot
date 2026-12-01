package com.aretheydeadornot.api.service;

import java.time.LocalDate;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

public final class InMemoryWindowCalculator {
    private InMemoryWindowCalculator() {}

    /**
     * Computes the set of MMDD keys (e.g. 1113 for Nov 13) for [today - radiusDays, today + radiusDays].
     * Handles month and year boundaries seamlessly (e.g. Dec 30 -> Jan 2).
     */
    public static List<Short> getMonthDayKeys(LocalDate today, int radiusDays) {
        int clampedRadius = Math.clamp(radiusDays, 0, 14);
        Set<Short> seen = new LinkedHashSet<>(clampedRadius * 2 + 1);

        for (int offset = -clampedRadius; offset <= clampedRadius; offset++) {
            LocalDate date = today.plusDays(offset);
            short key = (short) (date.getMonthValue() * 100 + date.getDayOfMonth());
            seen.add(key);
        }

        return new ArrayList<>(seen);
    }
}
