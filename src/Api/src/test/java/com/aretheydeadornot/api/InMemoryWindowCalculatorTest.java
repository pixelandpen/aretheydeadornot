package com.aretheydeadornot.api;

import static org.junit.jupiter.api.Assertions.assertEquals;

import com.aretheydeadornot.api.service.InMemoryWindowCalculator;
import java.time.LocalDate;
import java.util.List;
import org.junit.jupiter.api.Test;

class InMemoryWindowCalculatorTest {
    @Test
    void handlesMidMonthWindow() {
        LocalDate today = LocalDate.of(2026, 11, 13);
        List<Short> keys = InMemoryWindowCalculator.getMonthDayKeys(today, 3);
        assertEquals(List.of((short) 1110, (short) 1111, (short) 1112, (short) 1113, (short) 1114, (short) 1115, (short) 1116), keys);
    }

    @Test
    void handlesYearBoundaryWrapAround() {
        LocalDate today = LocalDate.of(2026, 12, 31);
        List<Short> keys = InMemoryWindowCalculator.getMonthDayKeys(today, 2);
        assertEquals(List.of((short) 1229, (short) 1230, (short) 1231, (short) 101, (short) 102), keys);
    }

    @Test
    void handlesLeapYearFebruary() {
        LocalDate today = LocalDate.of(2024, 2, 28);
        List<Short> keys = InMemoryWindowCalculator.getMonthDayKeys(today, 1);
        assertEquals(List.of((short) 227, (short) 228, (short) 229), keys);
    }
}
