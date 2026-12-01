package repository

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"aretheydeadornot-api/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgQueryCanceledCode = "57014"

type PersonRepository interface {
	SearchByName(ctx context.Context, normalizedName string, limit int) ([]models.PersonRecord, error)
	GetByQid(ctx context.Context, qid string) (*models.PersonRecord, error)
	GetRecentDeaths(ctx context.Context, limit int) ([]models.PersonRecord, error)
	GetInMemory(ctx context.Context, monthDayKeys []int16, limit int) ([]models.PersonRecord, error)
	PingReadReplica(ctx context.Context) error
}

type DeathSyncRepository interface {
	GetNextAliveBatch(ctx context.Context, lastSitelinks *int, lastQid *string, batchSize int, minSitelinks *int, maxSitelinksExclusive *int) ([]models.AlivePersonCursorItem, error)
	MarkDeceased(ctx context.Context, qid string, deathDate models.DateOnly) (bool, error)
}

type PostgresRepository struct {
	readPool  *pgxpool.Pool
	writePool *pgxpool.Pool
}

func NewPostgresRepository(readPool, writePool *pgxpool.Pool) *PostgresRepository {
	if writePool == nil {
		writePool = readPool
	}
	return &PostgresRepository{
		readPool:  readPool,
		writePool: writePool,
	}
}

func (r *PostgresRepository) PingReadReplica(ctx context.Context) error {
	var one int
	return r.readPool.QueryRow(ctx, "SELECT 1").Scan(&one)
}

func (r *PostgresRepository) SearchByName(ctx context.Context, normalizedName string, limit int) ([]models.PersonRecord, error) {
	if strings.TrimSpace(normalizedName) == "" {
		return []models.PersonRecord{}, nil
	}
	if limit <= 0 {
		limit = 5
	}

	const exactSQL = `
		WITH matched AS (
			SELECT qid, name, birth_date, death_date, sitelinks
			FROM people
			WHERE normalized_name = $1
			ORDER BY sitelinks DESC
			LIMIT $2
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
		ORDER BY m.sitelinks DESC;`

	exactRows, err := r.queryPeople(ctx, r.readPool, exactSQL, normalizedName, limit)
	if err != nil {
		return nil, err
	}
	if len(exactRows) > 0 || utf8.RuneCountInString(normalizedName) < 3 {
		return exactRows, nil
	}

	// Fallback to trigram similarity when exact normalized name has no match.
	// Tighter threshold + 1.5s statement timeout prevent cache-miss bursts from saturating DB CPU.
	const fuzzySQL = `
		WITH matched AS (
			SELECT qid, name, birth_date, death_date, sitelinks,
				   similarity(normalized_name, $1) AS sim
			FROM people
			WHERE normalized_name % $1
			ORDER BY sim DESC, sitelinks DESC
			LIMIT $2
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
		ORDER BY m.sim DESC, m.sitelinks DESC;`

	tx, err := r.readPool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL pg_trgm.similarity_threshold = 0.55"); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '1500ms'"); err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, fuzzySQL, normalizedName, limit)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgQueryCanceledCode {
			return []models.PersonRecord{}, nil
		}
		return nil, err
	}

	results, scanErr := scanPeopleRows(rows)
	rows.Close()
	if scanErr != nil {
		var pgErr *pgconn.PgError
		if errors.As(scanErr, &pgErr) && pgErr.Code == pgQueryCanceledCode {
			return []models.PersonRecord{}, nil
		}
		return nil, scanErr
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return results, nil
}

func (r *PostgresRepository) GetByQid(ctx context.Context, qid string) (*models.PersonRecord, error) {
	const sql = `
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
		WHERE p.qid = $1
		LIMIT 1;`

	row := r.readPool.QueryRow(ctx, sql, qid)
	person, err := scanPersonRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &person, nil
}

func (r *PostgresRepository) GetRecentDeaths(ctx context.Context, limit int) ([]models.PersonRecord, error) {
	if limit <= 0 {
		limit = 12
	}

	const sql = `
		WITH recent AS (
			SELECT qid, name, birth_date, death_date, sitelinks
			FROM people
			WHERE death_date IS NOT NULL
			  AND death_date <= CURRENT_DATE
			ORDER BY death_date DESC, sitelinks DESC
			LIMIT $1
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
		ORDER BY r.death_date DESC, r.sitelinks DESC;`

	return r.queryPeople(ctx, r.readPool, sql, limit)
}

func (r *PostgresRepository) GetInMemory(ctx context.Context, monthDayKeys []int16, limit int) ([]models.PersonRecord, error) {
	if len(monthDayKeys) == 0 {
		return []models.PersonRecord{}, nil
	}
	if limit <= 0 {
		limit = 12
	}

	const sql = `
		WITH memorial AS (
			SELECT qid, name, birth_date, death_date, sitelinks
			FROM people
			WHERE death_month_day = ANY($1)
			  AND death_date IS NOT NULL
			ORDER BY sitelinks DESC
			LIMIT $2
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
		ORDER BY m.death_date DESC, m.sitelinks DESC;`

	return r.queryPeople(ctx, r.readPool, sql, monthDayKeys, limit)
}

func (r *PostgresRepository) GetNextAliveBatch(
	ctx context.Context,
	lastSitelinks *int,
	lastQid *string,
	batchSize int,
	minSitelinks *int,
	maxSitelinksExclusive *int,
) ([]models.AlivePersonCursorItem, error) {
	var rows pgx.Rows
	var err error

	if lastSitelinks == nil || lastQid == nil || *lastQid == "" {
		const initialSQL = `
			SELECT qid, normalized_name, sitelinks
			FROM people
			WHERE death_date IS NULL
			  AND ($1::int IS NULL OR sitelinks >= $1)
			  AND ($2::int IS NULL OR sitelinks < $2)
			ORDER BY sitelinks DESC, qid ASC
			LIMIT $3;`
		rows, err = r.readPool.Query(ctx, initialSQL, minSitelinks, maxSitelinksExclusive, batchSize)
	} else {
		const keysetSQL = `
			SELECT qid, normalized_name, sitelinks
			FROM people
			WHERE death_date IS NULL
			  AND ($1::int IS NULL OR sitelinks >= $1)
			  AND ($2::int IS NULL OR sitelinks < $2)
			  AND (sitelinks < $3 OR (sitelinks = $3 AND qid > $4))
			ORDER BY sitelinks DESC, qid ASC
			LIMIT $5;`
		rows, err = r.readPool.Query(ctx, keysetSQL, minSitelinks, maxSitelinksExclusive, *lastSitelinks, *lastQid, batchSize)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]models.AlivePersonCursorItem, 0, batchSize)
	for rows.Next() {
		var item models.AlivePersonCursorItem
		if err := rows.Scan(&item.Qid, &item.NormalizedName, &item.Sitelinks); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *PostgresRepository) MarkDeceased(ctx context.Context, qid string, deathDate models.DateOnly) (bool, error) {
	const sql = `
		UPDATE people
		SET death_date = $1,
			death_month_day = $2,
			updated_at = NOW()
		WHERE qid = $3
		  AND death_date IS NULL;`

	monthDay := int16(int(deathDate.Month)*100 + deathDate.Day)
	pgDate := pgtype.Date{Time: deathDate.TimeUTC(), Valid: true}

	tag, err := r.writePool.Exec(ctx, sql, pgDate, monthDay, qid)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *PostgresRepository) queryPeople(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) ([]models.PersonRecord, error) {
	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPeopleRows(rows)
}

func scanPeopleRows(rows pgx.Rows) ([]models.PersonRecord, error) {
	results := make([]models.PersonRecord, 0)
	for rows.Next() {
		person, err := scanPersonRow(rows)
		if err != nil {
			return nil, err
		}
		results = append(results, person)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func scanPersonRow(row pgx.Row) (models.PersonRecord, error) {
	var (
		qid         string
		name        string
		birthDate   pgtype.Date
		deathDate   pgtype.Date
		sitelinks   int
		occupations []string
	)
	if err := row.Scan(&qid, &name, &birthDate, &deathDate, &sitelinks, &occupations); err != nil {
		return models.PersonRecord{}, err
	}

	var birthPtr *models.DateOnly
	if birthDate.Valid {
		d := models.DateOnlyFromTime(birthDate.Time)
		birthPtr = &d
	}

	var deathPtr *models.DateOnly
	if deathDate.Valid {
		d := models.DateOnlyFromTime(deathDate.Time)
		deathPtr = &d
	}

	if occupations == nil {
		occupations = []string{}
	}

	return models.PersonRecord{
		Qid:         qid,
		Name:        name,
		BirthDate:   birthPtr,
		DeathDate:   deathPtr,
		Sitelinks:   sitelinks,
		Occupations: occupations,
	}, nil
}
