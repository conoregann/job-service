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

// Overview counts jobs, and measures how late they start.
func (j *Jobs) Overview(ctx context.Context, all bool) (job.Overview, error) {
	var o job.Overview
	err := j.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE status = 'queued'),
			count(*) FILTER (WHERE status = 'running'),
			count(*) FILTER (WHERE status = 'succeeded'),
			count(*) FILTER (WHERE status = 'dead'),
			coalesce(now() - min(run_at) FILTER (WHERE status = 'queued' AND run_at <= now()), interval '0')
		FROM jobs WHERE `+visible, all).Scan(&o.Queued, &o.Running, &o.Succeeded, &o.Dead, &o.Overdue)
	if err != nil {
		return o, fmt.Errorf("count jobs: %w", err)
	}
	err = j.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE job_attempts.started_at - due_at <= interval '5 seconds')
		FROM job_attempts JOIN jobs ON jobs.id = job_id
		WHERE started_at > now() - interval '24 hours' AND `+visible, all).Scan(&o.Started, &o.StartedOnTime)
	if err != nil {
		return o, fmt.Errorf("measure start delay: %w", err)
	}
	return o, nil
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
	rows, err := j.pool.Query(ctx, `
		SELECT number, due_at, started_at, finished_at, coalesce(outcome, 'running'),
			coalesce(http_status, 0), coalesce(error, '')
		FROM job_attempts WHERE job_id = $1 ORDER BY number`, parsed)
	if err != nil {
		return job.Detail{}, fmt.Errorf("get attempts: %w", err)
	}
	found.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[job.Attempt])
	if err != nil {
		return job.Detail{}, fmt.Errorf("get attempts: %w", err)
	}
	return found, nil
}

func scanDetail(row pgx.Row) (job.Detail, error) {
	var d job.Detail
	err := row.Scan(&d.Client, &d.ID, &d.Kind, &d.Payload, &d.Status, &d.Attempts, &d.MaxAttempts,
		&d.RunAt, &d.CreatedAt, &d.FinishedAt, &d.LastError, &d.LeaseToken)
	return d, err
}
