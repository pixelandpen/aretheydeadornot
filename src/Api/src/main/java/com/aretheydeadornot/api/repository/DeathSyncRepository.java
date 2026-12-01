package com.aretheydeadornot.api.repository;

import com.aretheydeadornot.api.model.SearchResponse.AlivePersonCursorItem;
import java.time.LocalDate;
import java.util.List;

public interface DeathSyncRepository {
    List<AlivePersonCursorItem> getNextAliveBatch(
            Integer lastSitelinks,
            String lastQid,
            int batchSize,
            Integer minSitelinks,
            Integer maxSitelinksExclusive
    );

    boolean markDeceased(String qid, LocalDate deathDate);
}
