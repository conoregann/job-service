package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/conoregann/job-service/internal/job"
)

// These queries serve the admin page. Each takes all, which is true only for
// the operator. Without it they return nothing but sample jobs.
const visible = `($1::boolean OR client = '` + job.SamplesClient + `')`

// Overview counts jobs, and measures what happened to them in 24 hours.
func (j *Jobs) Overview(ctx context.Context, all bool) (job.Overview, error) {
	counts, err := j.Counts(ctx, all)
	if err != nil {
		return job.Overview{}, err
	}
	o := job.Overview{Counts: counts}
	// An attempt gave up if it is a dead job's last. A retry by hand raises
	// max_attempts to extraAttempts more than were used, which shows where the
	// job was dead before. Only the latest such retry can be seen.
	err = j.pool.QueryRow(ctx, `
		WITH recent AS (
			SELECT outcome, number, job_attempts.started_at - due_at <= interval '5 seconds' AS on_time,
				max_attempts > $2 AND number = max_attempts - $2 + 1 AS by_hand,
				(status = 'dead' AND number = attempts)
					OR (max_attempts > $2 AND number = max_attempts - $2) AS last
			FROM job_attempts JOIN jobs ON jobs.id = job_id
			WHERE started_at > now() - interval '24 hours' AND `+visible+`
		)
		SELECT
			count(*),
			count(*) FILTER (WHERE on_time),
			count(*) FILTER (WHERE outcome = 'succeeded'),
			count(*) FILTER (WHERE outcome IN ('failed', 'released') AND NOT last),
			count(*) FILTER (WHERE outcome = 'expired' AND NOT last),
			count(*) FILTER (WHERE outcome <> 'succeeded' AND last),
			count(*) FILTER (WHERE by_hand)
		FROM recent`, all, extraAttempts).Scan(&o.Started, &o.StartedOnTime,
		&o.Moves.Succeeded, &o.Moves.Retried, &o.Moves.Lost, &o.Moves.GaveUp, &o.Moves.ByHand)
	if err != nil {
		return o, fmt.Errorf("count moves: %w", err)
	}
	return o, nil
}

// Counts says how many jobs are in each state now.
func (j *Jobs) Counts(ctx context.Context, all bool) (job.Counts, error) {
	var c job.Counts
	err := j.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE status = 'queued'),
			count(*) FILTER (WHERE status = 'running'),
			count(*) FILTER (WHERE status = 'succeeded'),
			count(*) FILTER (WHERE status = 'dead'),
			coalesce(now() - min(run_at) FILTER (WHERE status = 'queued' AND run_at <= now()), interval '0'),
			count(*) FILTER (WHERE created_at > now() - interval '24 hours')
		FROM jobs WHERE `+visible, all).Scan(&c.Queued, &c.Running, &c.Succeeded, &c.Dead, &c.Overdue, &c.Submitted)
	if err != nil {
		return c, fmt.Errorf("count jobs: %w", err)
	}
	return c, nil
}

// Browse returns up to limit jobs, newest first. Empty filters match
// everything. If before is set, it continues after the job with that ID.
func (j *Jobs) Browse(ctx context.Context, all bool, f job.Filter, limit int) ([]job.Detail, error) {
	var before pgtype.UUID
	if f.Before != "" {
		if err := before.Scan(f.Before); err != nil {
			return nil, nil
		}
	}
	rows, err := j.pool.Query(ctx, `
		SELECT client, `+jobColumns+` FROM jobs
		WHERE `+visible+`
			AND ($2::text = '' OR status = $2)
			AND ($3::text = '' OR kind = $3)
			AND ($4::uuid IS NULL OR id < $4)
		ORDER BY id DESC LIMIT $5`, all, string(f.Status), f.Kind, before, limit)
	if err != nil {
		return nil, fmt.Errorf("browse jobs: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (job.Detail, error) { return scanDetail(row) })
	if err != nil {
		return nil, fmt.Errorf("browse jobs: %w", err)
	}
	return found, nil
}

// Detail returns a job with its attempts.
func (j *Jobs) Detail(ctx context.Context, all bool, id string) (job.Detail, error) {
	var parsed pgtype.UUID
	if err := parsed.Scan(id); err != nil {
		return job.Detail{}, job.ErrNotFound
	}
	found, err := scanDetail(j.pool.QueryRow(ctx,
		"SELECT client, "+jobColumns+" FROM jobs WHERE "+visible+" AND id = $2", all, parsed))
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Detail{}, job.ErrNotFound
	}
	if err != nil {
		return job.Detail{}, fmt.Errorf("get job: %w", err)
	}
	history, err := j.histories(ctx, []string{found.ID})
	if err != nil {
		return job.Detail{}, err
	}
	found.History = history[found.ID]
	return found, nil
}

// Recent returns up to limit jobs with their attempts, newest first.
func (j *Jobs) Recent(ctx context.Context, all bool, limit int) ([]job.Detail, error) {
	found, err := j.Browse(ctx, all, job.Filter{}, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(found))
	for i, d := range found {
		ids[i] = d.ID
	}
	history, err := j.histories(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range found {
		found[i].History = history[found[i].ID]
	}
	return found, nil
}

// histories returns the attempts of each job. It doesn't check who may see
// them, so the caller must have.
func (j *Jobs) histories(ctx context.Context, ids []string) (map[string][]job.Attempt, error) {
	rows, err := j.pool.Query(ctx, `
		SELECT job_id::text, number, due_at, started_at, finished_at, coalesce(outcome, 'running'),
			coalesce(http_status, 0), coalesce(error, '')
		FROM job_attempts WHERE job_id = ANY($1::text[]::uuid[]) ORDER BY job_id, number`, ids)
	if err != nil {
		return nil, fmt.Errorf("get attempts: %w", err)
	}
	found := map[string][]job.Attempt{}
	var id string
	var a job.Attempt
	_, err = pgx.ForEachRow(rows, []any{&id, &a.Number, &a.DueAt, &a.StartedAt, &a.FinishedAt, &a.Outcome, &a.HTTPStatus, &a.Error}, func() error {
		found[id] = append(found[id], a)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("get attempts: %w", err)
	}
	return found, nil
}

func scanDetail(row pgx.Row) (job.Detail, error) {
	var d job.Detail
	err := row.Scan(&d.Client, &d.ID, &d.Kind, &d.Payload, &d.Status, &d.Attempts, &d.MaxAttempts,
		&d.RunAt, &d.CreatedAt, &d.FinishedAt, &d.LastError, &d.LeaseToken)
	return d, err
}
