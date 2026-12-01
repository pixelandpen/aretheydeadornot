package com.aretheydeadornot.api.repository;

import com.aretheydeadornot.api.model.PersonRecord;
import com.aretheydeadornot.api.model.SearchResponse.AlivePersonCursorItem;
import java.sql.Array;
import java.sql.Connection;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Statement;
import java.sql.Types;
import java.time.LocalDate;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Optional;
import javax.sql.DataSource;
import org.springframework.beans.factory.annotation.Qualifier;
import org.springframework.stereotype.Repository;

@Repository
public class PostgresPersonRepository implements PersonRepository, DeathSyncRepository {
    private static final String PG_QUERY_CANCELED = "57014";

    private final DataSource readReplica;
    private final DataSource primaryWrite;

    public PostgresPersonRepository(
            @Qualifier("readReplicaDataSource") DataSource readReplica,
            @Qualifier("primaryWriteDataSource") DataSource primaryWrite
    ) {
        this.readReplica = readReplica;
        this.primaryWrite = primaryWrite;
    }

    @Override
    public void pingReadReplica() throws SQLException {
        try (Connection conn = readReplica.getConnection();
             Statement stmt = conn.createStatement();
             ResultSet rs = stmt.executeQuery("SELECT 1")) {
            if (!rs.next()) {
                throw new SQLException("SELECT 1 returned no rows");
            }
        }
    }

    @Override
    public List<PersonRecord> searchByName(String normalizedName, int limit) {
        if (normalizedName == null || normalizedName.isBlank()) {
            return List.of();
        }
        int effectiveLimit = limit > 0 ? limit : 5;

        final String exactSql = """
                WITH matched AS (
                    SELECT qid, name, birth_date, death_date, sitelinks
                    FROM people
                    WHERE normalized_name = ?
                    ORDER BY sitelinks DESC
                    LIMIT ?
                )
                SELECT
                    m.qid,
                    m.name,
                    m.birth_date,
                    m.death_date,
                    m.sitelinks,
                    COALESCE(
                        ARRAY(
                            SELECT po.occupation_name
                            FROM person_occupations po
                            WHERE po.qid = m.qid
                            ORDER BY po.occupation_name
                        ),
                        ARRAY[]::text[]
                    ) AS occupations
                FROM matched m
                ORDER BY m.sitelinks DESC;
                """;

        try (Connection conn = readReplica.getConnection()) {
            List<PersonRecord> exactRows;
            try (PreparedStatement ps = conn.prepareStatement(exactSql)) {
                ps.setString(1, normalizedName);
                ps.setInt(2, effectiveLimit);
                try (ResultSet rs = ps.executeQuery()) {
                    exactRows = readPeople(rs);
                }
            }

            if (!exactRows.isEmpty() || normalizedName.codePointCount(0, normalizedName.length()) < 3) {
                return exactRows;
            }

            // Fallback to trigram similarity when exact normalized name has no match.
            // Tighter threshold + 1.5s statement timeout prevent cache-miss bursts from saturating DB CPU.
            final String fuzzySql = """
                    WITH matched AS (
                        SELECT qid, name, birth_date, death_date, sitelinks,
                               similarity(normalized_name, ?) AS sim
                        FROM people
                        WHERE normalized_name % ?
                        ORDER BY sim DESC, sitelinks DESC
                        LIMIT ?
                    )
                    SELECT
                        m.qid,
                        m.name,
                        m.birth_date,
                        m.death_date,
                        m.sitelinks,
                        COALESCE(
                            ARRAY(
                                SELECT po.occupation_name
                                FROM person_occupations po
                                WHERE po.qid = m.qid
                                ORDER BY po.occupation_name
                            ),
                            ARRAY[]::text[]
                        ) AS occupations
                    FROM matched m
                    ORDER BY m.sim DESC, m.sitelinks DESC;
                    """;

            boolean originalAutoCommit = conn.getAutoCommit();
            conn.setAutoCommit(false);
            try {
                try (Statement st = conn.createStatement()) {
                    st.execute("SET LOCAL pg_trgm.similarity_threshold = 0.55");
                    st.execute("SET LOCAL statement_timeout = '1500ms'");
                }
                List<PersonRecord> fuzzyRows;
                try (PreparedStatement ps = conn.prepareStatement(fuzzySql)) {
                    ps.setQueryTimeout(2);
                    ps.setString(1, normalizedName);
                    ps.setString(2, normalizedName);
                    ps.setInt(3, effectiveLimit);
                    try (ResultSet rs = ps.executeQuery()) {
                        fuzzyRows = readPeople(rs);
                    }
                }
                conn.commit();
                return fuzzyRows;
            } catch (SQLException ex) {
                try {
                    conn.rollback();
                } catch (SQLException ignored) {}
                if (PG_QUERY_CANCELED.equals(ex.getSQLState())) {
                    // Gracefully degrade on 1.5s fuzzy timeout rather than returning 500
                    return List.of();
                }
                throw ex;
            } finally {
                try {
                    conn.setAutoCommit(originalAutoCommit);
                } catch (SQLException ignored) {}
            }
        } catch (SQLException ex) {
            throw new RuntimeException("Database search failed", ex);
        }
    }

    @Override
    public Optional<PersonRecord> getByQid(String qid) {
        final String sql = """
                SELECT
                    p.qid,
                    p.name,
                    p.birth_date,
                    p.death_date,
                    p.sitelinks,
                    COALESCE(
                        ARRAY(
                            SELECT po.occupation_name
                            FROM person_occupations po
                            WHERE po.qid = p.qid
                            ORDER BY po.occupation_name
                        ),
                        ARRAY[]::text[]
                    ) AS occupations
                FROM people p
                WHERE p.qid = ?
                LIMIT 1;
                """;

        try (Connection conn = readReplica.getConnection();
             PreparedStatement ps = conn.prepareStatement(sql)) {
            ps.setString(1, qid);
            try (ResultSet rs = ps.executeQuery()) {
                if (!rs.next()) {
                    return Optional.empty();
                }
                return Optional.of(mapRow(rs));
            }
        } catch (SQLException ex) {
            throw new RuntimeException("Database lookup by QID failed", ex);
        }
    }

    @Override
    public List<PersonRecord> getRecentDeaths(int limit) {
        int effectiveLimit = limit > 0 ? limit : 12;
        final String sql = """
                WITH recent AS (
                    SELECT qid, name, birth_date, death_date, sitelinks
                    FROM people
                    WHERE death_date IS NOT NULL
                      AND death_date <= CURRENT_DATE
                    ORDER BY death_date DESC, sitelinks DESC
                    LIMIT ?
                )
                SELECT
                    r.qid,
                    r.name,
                    r.birth_date,
                    r.death_date,
                    r.sitelinks,
                    COALESCE(
                        ARRAY(
                            SELECT po.occupation_name
                            FROM person_occupations po
                            WHERE po.qid = r.qid
                            ORDER BY po.occupation_name
                        ),
                        ARRAY[]::text[]
                    ) AS occupations
                FROM recent r
                ORDER BY r.death_date DESC, r.sitelinks DESC;
                """;

        try (Connection conn = readReplica.getConnection();
             PreparedStatement ps = conn.prepareStatement(sql)) {
            ps.setInt(1, effectiveLimit);
            try (ResultSet rs = ps.executeQuery()) {
                return readPeople(rs);
            }
        } catch (SQLException ex) {
            throw new RuntimeException("Database recent deaths query failed", ex);
        }
    }

    @Override
    public List<PersonRecord> getInMemory(List<Short> monthDayKeys, int limit) {
        if (monthDayKeys == null || monthDayKeys.isEmpty()) {
            return List.of();
        }
        int effectiveLimit = limit > 0 ? limit : 12;

        final String sql = """
                WITH memorial AS (
                    SELECT qid, name, birth_date, death_date, sitelinks
                    FROM people
                    WHERE death_month_day = ANY(?)
                      AND death_date IS NOT NULL
                    ORDER BY sitelinks DESC
                    LIMIT ?
                )
                SELECT
                    m.qid,
                    m.name,
                    m.birth_date,
                    m.death_date,
                    m.sitelinks,
                    COALESCE(
                        ARRAY(
                            SELECT po.occupation_name
                            FROM person_occupations po
                            WHERE po.qid = m.qid
                            ORDER BY po.occupation_name
                        ),
                        ARRAY[]::text[]
                    ) AS occupations
                FROM memorial m
                ORDER BY m.death_date DESC, m.sitelinks DESC;
                """;

        try (Connection conn = readReplica.getConnection();
             PreparedStatement ps = conn.prepareStatement(sql)) {
            Array sqlArray = conn.createArrayOf("int2", monthDayKeys.toArray(new Short[0]));
            try {
                ps.setArray(1, sqlArray);
                ps.setInt(2, effectiveLimit);
                try (ResultSet rs = ps.executeQuery()) {
                    return readPeople(rs);
                }
            } finally {
                sqlArray.free();
            }
        } catch (SQLException ex) {
            throw new RuntimeException("Database in-memory query failed", ex);
        }
    }

    @Override
    public List<AlivePersonCursorItem> getNextAliveBatch(
            Integer lastSitelinks,
            String lastQid,
            int batchSize,
            Integer minSitelinks,
            Integer maxSitelinksExclusive
    ) {
        boolean isInitial = lastSitelinks == null || lastQid == null || lastQid.isEmpty();
        final String sql = isInitial
                ? """
                  SELECT qid, normalized_name, sitelinks
                  FROM people
                  WHERE death_date IS NULL
                    AND (?::int IS NULL OR sitelinks >= ?)
                    AND (?::int IS NULL OR sitelinks < ?)
                  ORDER BY sitelinks DESC, qid ASC
                  LIMIT ?;
                  """
                : """
                  SELECT qid, normalized_name, sitelinks
                  FROM people
                  WHERE death_date IS NULL
                    AND (?::int IS NULL OR sitelinks >= ?)
                    AND (?::int IS NULL OR sitelinks < ?)
                    AND (sitelinks < ? OR (sitelinks = ? AND qid > ?))
                  ORDER BY sitelinks DESC, qid ASC
                  LIMIT ?;
                  """;

        try (Connection conn = readReplica.getConnection();
             PreparedStatement ps = conn.prepareStatement(sql)) {
            ps.setObject(1, minSitelinks, Types.INTEGER);
            ps.setObject(2, minSitelinks, Types.INTEGER);
            ps.setObject(3, maxSitelinksExclusive, Types.INTEGER);
            ps.setObject(4, maxSitelinksExclusive, Types.INTEGER);
            if (isInitial) {
                ps.setInt(5, batchSize);
            } else {
                ps.setInt(5, lastSitelinks);
                ps.setInt(6, lastSitelinks);
                ps.setString(7, lastQid);
                ps.setInt(8, batchSize);
            }

            List<AlivePersonCursorItem> items = new ArrayList<>(batchSize);
            try (ResultSet rs = ps.executeQuery()) {
                while (rs.next()) {
                    items.add(new AlivePersonCursorItem(
                            rs.getString("qid"),
                            rs.getString("normalized_name"),
                            rs.getInt("sitelinks")
                    ));
                }
            }
            return items;
        } catch (SQLException ex) {
            throw new RuntimeException("Database death sync cursor query failed", ex);
        }
    }

    @Override
    public boolean markDeceased(String qid, LocalDate deathDate) {
        final String sql = """
                UPDATE people
                SET death_date = ?,
                    death_month_day = ?,
                    updated_at = NOW()
                WHERE qid = ?
                  AND death_date IS NULL;
                """;

        short monthDay = (short) (deathDate.getMonthValue() * 100 + deathDate.getDayOfMonth());
        try (Connection conn = primaryWrite.getConnection();
             PreparedStatement ps = conn.prepareStatement(sql)) {
            ps.setObject(1, deathDate);
            ps.setShort(2, monthDay);
            ps.setString(3, qid);
            return ps.executeUpdate() > 0;
        } catch (SQLException ex) {
            throw new RuntimeException("Database markDeceased update failed", ex);
        }
    }

    private static List<PersonRecord> readPeople(ResultSet rs) throws SQLException {
        List<PersonRecord> list = new ArrayList<>();
        while (rs.next()) {
            list.add(mapRow(rs));
        }
        return list;
    }

    private static PersonRecord mapRow(ResultSet rs) throws SQLException {
        String qid = rs.getString("qid");
        String name = rs.getString("name");
        LocalDate birthDate = rs.getObject("birth_date", LocalDate.class);
        LocalDate deathDate = rs.getObject("death_date", LocalDate.class);
        int sitelinks = rs.getInt("sitelinks");

        Array occArray = rs.getArray("occupations");
        List<String> occupations = List.of();
        if (occArray != null) {
            try {
                Object raw = occArray.getArray();
                if (raw instanceof String[] strArr) {
                    occupations = Arrays.asList(strArr);
                }
            } finally {
                occArray.free();
            }
        }

        return new PersonRecord(qid, name, birthDate, deathDate, sitelinks, occupations);
    }
}
