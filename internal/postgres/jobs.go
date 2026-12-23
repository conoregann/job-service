package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/conoregann/job-service/internal/job"
)

const (
	jobColumns = `id::text, kind, payload, status, attempts, max_attempts, run_at,
		created_at, finished_at, last_error, coalesce(lease_token::text, '')`

	listLimit     = 100
	recoverLimit  = 100
	extraAttempts = 8 // added when a dead job is requeued
)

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

// List returns the client's newest jobs, up to listLimit. An empty status
// means any status.
func (j *Jobs) List(ctx context.Context, client string, status job.Status) ([]job.Job, error) {
	rows, err := j.pool.Query(ctx, `
		SELECT `+jobColumns+` FROM jobs
		WHERE client = $1 AND ($2::text = '' OR status = $2)
		ORDER BY id DESC LIMIT $3`, client, string(status), listLimit)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (job.Job, error) { return scanJob(row) })
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	return found, nil
}

// Requeue makes one of the client's dead jobs due now, with more attempts.
func (j *Jobs) Requeue(ctx context.Context, client, id string) (job.Job, error) {
	found, err := j.Get(ctx, client, id)
	if err != nil {
		return job.Job{}, err
	}
	requeued, err := scanJob(j.pool.QueryRow(ctx, `
		UPDATE jobs SET status = 'queued', run_at = now(), finished_at = NULL, max_attempts = attempts + $2
		WHERE id = $1::text::uuid AND status = 'dead'
		RETURNING `+jobColumns, found.ID, extraAttempts))
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.ErrNotDead
	}
	if err != nil {
		return job.Job{}, fmt.Errorf("requeue job: %w", err)
	}
	return requeued, nil
}

// Claim takes the job that has been due longest, and holds it for the length
// of the lease. Jobs being claimed by another worker are skipped, not waited
// for. It returns job.ErrNoneDue if there is nothing to claim.
func (j *Jobs) Claim(ctx context.Context, lease time.Duration) (job.Job, error) {
	claimed, err := scanJob(j.pool.QueryRow(ctx, `
		WITH claimed AS (
			UPDATE jobs SET
				status = 'running',
				attempts = attempts + 1,
				lease_token = gen_random_uuid(),
				lease_expires_at = now() + $1::interval
			WHERE id = (
				SELECT id FROM jobs
				WHERE status = 'queued' AND run_at <= now()
				ORDER BY run_at, id
				LIMIT 1
				FOR UPDATE SKIP LOCKED
			)
			RETURNING *
		), attempt AS (
			INSERT INTO job_attempts (job_id, number, due_at)
			SELECT id, attempts, run_at FROM claimed
		)
		SELECT `+jobColumns+` FROM claimed`, lease))
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.ErrNoneDue
	}
	if err != nil {
		return job.Job{}, fmt.Errorf("claim job: %w", err)
	}
	return claimed, nil
}

// Finish records the result of a claimed job and returns its new status. A
// failed job is queued again unless the failure is permanent or no attempts
// are left. It returns job.ErrClaimLost if the job was claimed again since.
func (j *Jobs) Finish(ctx context.Context, claimed job.Job, result job.Result) (job.Status, error) {
	status, outcome := job.Succeeded, "succeeded"
	if result.Error != "" {
		status, outcome = job.Queued, "failed"
		if result.Permanent || claimed.Attempts >= claimed.MaxAttempts {
			status = job.Dead
		}
		if result.Released {
			outcome = "released"
		}
	}
	saved, err := j.pool.Exec(ctx, `
		WITH finished AS (
			UPDATE jobs SET
				status = $3::text,
				run_at = CASE WHEN $3 = 'queued' THEN now() + $4::interval ELSE run_at END,
				finished_at = CASE WHEN $3 <> 'queued' THEN now() END,
				last_error = coalesce(nullif($5::text, ''), last_error),
				lease_token = NULL,
				lease_expires_at = NULL
			WHERE id = $1::text::uuid AND status = 'running' AND lease_token = $2::text::uuid
			RETURNING id, attempts
		)
		UPDATE job_attempts SET
			finished_at = now(),
			outcome = $6,
			http_status = nullif($7::integer, 0),
			error = nullif($5, '')
		FROM finished
		WHERE job_id = finished.id AND number = finished.attempts`,
		claimed.ID, claimed.LeaseToken, string(status), result.RetryIn, result.Error, outcome, result.HTTPStatus)
	if err != nil {
		return "", fmt.Errorf("finish job: %w", err)
	}
	if saved.RowsAffected() == 0 {
		return "", job.ErrClaimLost
	}
	return status, nil
}

// Recover ends claims that have expired, up to recoverLimit. Their jobs are due
// now, or dead if no attempts are left. It returns each job's ID, kind and new
// status.
func (j *Jobs) Recover(ctx context.Context) ([]job.Job, error) {
	rows, err := j.pool.Query(ctx, `
		WITH expired AS (
			SELECT id FROM jobs
			WHERE status = 'running' AND lease_expires_at <= now()
			ORDER BY lease_expires_at
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		), recovered AS (
			UPDATE jobs SET
				status = CASE WHEN attempts < max_attempts THEN 'queued' ELSE 'dead' END,
				run_at = CASE WHEN attempts < max_attempts THEN now() ELSE run_at END,
				finished_at = CASE WHEN attempts >= max_attempts THEN now() END,
				last_error = 'claim expired',
				lease_token = NULL,
				lease_expires_at = NULL
			FROM expired WHERE jobs.id = expired.id
			RETURNING jobs.id, kind, status, attempts
		)
		UPDATE job_attempts SET finished_at = now(), outcome = 'expired', error = 'claim expired'
		FROM recovered
		WHERE job_id = recovered.id AND number = recovered.attempts
		RETURNING recovered.id::text, kind, status`, recoverLimit)
	if err != nil {
		return nil, fmt.Errorf("recover jobs: %w", err)
	}
	recovered, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (job.Job, error) {
		var found job.Job
		err := row.Scan(&found.ID, &found.Kind, &found.Status)
		return found, err
	})
	if err != nil {
		return nil, fmt.Errorf("recover jobs: %w", err)
	}
	return recovered, nil
}

func scanJob(row pgx.Row) (job.Job, error) {
	var found job.Job
	err := row.Scan(&found.ID, &found.Kind, &found.Payload, &found.Status,
		&found.Attempts, &found.MaxAttempts, &found.RunAt,
		&found.CreatedAt, &found.FinishedAt, &found.LastError, &found.LeaseToken)
	return found, err
}

// badValue reports whether PostgreSQL refused the value itself. Some valid
// JSON can't be stored as jsonb, such as text containing \u0000.
func badValue(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	const tooDeep = "54001"
	return ok && (strings.HasPrefix(pgErr.Code, "22") || pgErr.Code == tooDeep)
}
