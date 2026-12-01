package com.aretheydeadornot.api;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.aretheydeadornot.api.model.DidYouMeanCandidate;
import com.aretheydeadornot.api.model.PersonRecord;
import com.aretheydeadornot.api.service.DisambiguationService;
import java.time.LocalDate;
import java.util.List;
import org.junit.jupiter.api.Test;

class DisambiguationServiceTest {
    private final DisambiguationService sut = new DisambiguationService();

    @Test
    void selectBestMatchReturnsNullWhenNoCandidates() {
        DisambiguationService.Result res = sut.selectBestMatch(List.of());
        assertNull(res.primary());
        assertTrue(res.didYouMean().isEmpty());
    }

    @Test
    void selectBestMatchReturnsTopBySitelinksAndExcludesDistantCandidates() {
        List<PersonRecord> candidates = List.of(
                new PersonRecord("Q2", "Michael Jackson", null, null, 25, List.of("journalist")),
                new PersonRecord("Q1", "Michael Jackson", null, LocalDate.of(2009, 6, 25), 324, List.of())
        );

        DisambiguationService.Result res = sut.selectBestMatch(candidates);
        assertNotNull(res.primary());
        assertEquals("Q1", res.primary().qid());
        assertTrue(res.didYouMean().isEmpty());
    }

    @Test
    void selectBestMatchIncludesCloseSecondAndThirdInDidYouMean() {
        List<PersonRecord> candidates = List.of(
                new PersonRecord("Q1", "John Williams", null, null, 120, List.of()),
                new PersonRecord("Q2", "John Williams", null, null, 60, List.of()),
                new PersonRecord("Q3", "John Williams", null, null, 30, List.of()),
                new PersonRecord("Q4", "John Williams", null, null, 25, List.of())
        );

        DisambiguationService.Result res = sut.selectBestMatch(candidates);
        assertNotNull(res.primary());
        assertEquals("Q1", res.primary().qid());
        assertEquals(2, res.didYouMean().size());
        assertEquals(List.of("Q2", "Q3"), res.didYouMean().stream().map(DidYouMeanCandidate::qid).toList());
    }
}
