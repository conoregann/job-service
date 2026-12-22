package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/conoregann/job-service/internal/job"
)

const jobColumns = "id::text, kind, payload, status, run_at, created_at, finished_at"

// Jobs stores jobs in PostgreSQL.
type Jobs struct {
	pool          *pgxpool.Pool
	maxUnfinished int
}

// NewJobs returns a store that allows each client about maxUnfinished
// unfinished jobs. Submissions at the same moment can pass the limit slightly.
func NewJobs(pool *pgxpool.Pool, maxUnfinished int) *Jobs {
	return &Jobs{pool: pool, maxUnfinished: maxUnfinished}
}

// Ping reports whether the database answers.
func (j *Jobs) Ping(ctx context.Context) error { return j.pool.Ping(ctx) }

// Submit saves a job. If the client has already used the key for the same
// kind and payload, it returns that job and false.
func (j *Jobs) Submit(ctx context.Context, r job.Request) (job.Job, bool, error) {
	created, err := scanJob(j.pool.QueryRow(ctx, `
		INSERT INTO jobs (client, idempotency_key, kind, payload)
		SELECT $1, $2, $3, $4::jsonb
		WHERE (
			SELECT count(*) FROM (
				SELECT FROM jobs
				WHERE client = $1 AND status IN ('queued', 'running')
				LIMIT $5
			) AS unfinished
		) < $5
		ON CONFLICT (client, idempotency_key) DO NOTHING
		RETURNING `+jobColumns,
		r.Client, r.Key, r.Kind, string(r.Payload), j.maxUnfinished))
	if err == nil {
		return created, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		if badValue(err) {
			return job.Job{}, false, job.ErrInvalid
		}
		return job.Job{}, false, fmt.Errorf("submit job: %w", err)
	}

	// Nothing was inserted: the key is taken, or the client is at its limit.
	// This is a separate statement so that it sees a job another request has
	// only just saved.
	var id string
	var same bool
	err = j.pool.QueryRow(ctx, `
		SELECT id::text, kind = $3 AND payload = $4::jsonb
		FROM jobs WHERE client = $1 AND idempotency_key = $2`,
		r.Client, r.Key, r.Kind, string(r.Payload)).Scan(&id, &same)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return job.Job{}, false, job.ErrTooMany
	case err != nil:
		return job.Job{}, false, fmt.Errorf("find submitted job: %w", err)
	case !same:
		return job.Job{}, false, job.ErrKeyConflict
	}
	existing, err := j.Get(ctx, r.Client, id)
	return existing, false, err
}

// Get returns one of the client's jobs.
func (j *Jobs) Get(ctx context.Context, client, id string) (job.Job, error) {
	var parsed pgtype.UUID
	if err := parsed.Scan(id); err != nil {
		return job.Job{}, job.ErrNotFound
	}
	found, err := scanJob(j.pool.QueryRow(ctx,
		"SELECT "+jobColumns+" FROM jobs WHERE id = $1 AND client = $2", parsed, client))
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.ErrNotFound
	}
	if err != nil {
		return job.Job{}, fmt.Errorf("get job: %w", err)
	}
	return found, nil
}

// Claim marks the job that has been due longest as running and returns it.
// Jobs being claimed by another worker are skipped, not waited for. It returns
// job.ErrNoneDue if there is nothing to claim.
func (j *Jobs) Claim(ctx context.Context) (job.Job, error) {
	claimed, err := scanJob(j.pool.QueryRow(ctx, `
		UPDATE jobs SET status = 'running'
		WHERE id = (
			SELECT id FROM jobs
			WHERE status = 'queued' AND run_at <= now()
			ORDER BY run_at, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING `+jobColumns))
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.ErrNoneDue
	}
	if err != nil {
		return job.Job{}, fmt.Errorf("claim job: %w", err)
	}
	return claimed, nil
}

// Finish records how a running job ended.
func (j *Jobs) Finish(ctx context.Context, id string, status job.Status) error {
	done, err := j.pool.Exec(ctx, `
		UPDATE jobs SET status = $2, finished_at = now()
		WHERE id = $1::text::uuid AND status = 'running'`, id, string(status))
	if err != nil {
		return fmt.Errorf("finish job: %w", err)
	}
	if done.RowsAffected() == 0 {
		return job.ErrNotRunning
	}
	return nil
}

func scanJob(row pgx.Row) (job.Job, error) {
	var found job.Job
	err := row.Scan(&found.ID, &found.Kind, &found.Payload, &found.Status,
		&found.RunAt, &found.CreatedAt, &found.FinishedAt)
	return found, err
}

// badValue reports whether PostgreSQL refused the value itself. Some valid
// JSON can't be stored as jsonb, such as text containing \u0000.
func badValue(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	const tooDeep = "54001"
	return ok && (strings.HasPrefix(pgErr.Code, "22") || pgErr.Code == tooDeep)
}
