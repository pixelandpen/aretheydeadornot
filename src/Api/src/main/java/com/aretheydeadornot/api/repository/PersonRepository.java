package com.aretheydeadornot.api.repository;

import com.aretheydeadornot.api.model.PersonRecord;
import java.util.List;
import java.util.Optional;

public interface PersonRepository {
    List<PersonRecord> searchByName(String normalizedName, int limit);

    Optional<PersonRecord> getByQid(String qid);

    List<PersonRecord> getRecentDeaths(int limit);

    List<PersonRecord> getInMemory(List<Short> monthDayKeys, int limit);

    void pingReadReplica() throws Exception;
}
