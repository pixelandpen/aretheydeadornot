package com.aretheydeadornot.api;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.aretheydeadornot.api.model.PersonRecord;
import java.time.LocalDate;
import java.util.List;
import org.junit.jupiter.api.Test;

class PersonRecordTest {
    @Test
    void isDeadReflectsPresenceOfDeathDate() {
        PersonRecord alive = new PersonRecord("Q1", "Alive Person", LocalDate.of(1980, 1, 1), null, 10, List.of());
        PersonRecord dead = new PersonRecord("Q2", "Dead Person", LocalDate.of(1958, 8, 29), LocalDate.of(2009, 6, 25), 324, List.of());

        assertFalse(alive.isDead());
        assertTrue(dead.isDead());
        assertEquals(50, dead.computeAge());
    }

    @Test
    void computeAgeAccountsForBirthdayNotYetReached() {
        PersonRecord person = new PersonRecord("Q1", "Test", LocalDate.of(2000, 12, 25), null, 5, List.of());
        assertEquals(25, person.computeAge(LocalDate.of(2026, 11, 13)));
    }
}
