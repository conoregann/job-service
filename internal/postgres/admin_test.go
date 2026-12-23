package postgres

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/conoregann/job-service/internal/job"
)

// addHistory saves a job whose attempts ended as given. "" is still running.
func addHistory(t *testing.T, pool *pgxpool.Pool, client, status string, maxAttempts int, age string, outcomes ...string) string {
	t.Helper()
	var id string
	err := pool.QueryRow(t.Context(), `
		INSERT INTO jobs (client, idempotency_key, kind, payload, status, attempts, max_attempts, created_at, finished_at, lease_token, lease_expires_at)
		VALUES ($1, gen_random_uuid()::text, 'test', '{}', $2, $3, $4, now() - $5::interval,
			CASE WHEN $2 IN ('succeeded', 'dead') THEN now() END,
			CASE WHEN $2 = 'running' THEN gen_random_uuid() END,
			CASE WHEN $2 = 'running' THEN now() + interval '1 minute' END)
		RETURNING id::text`, client, status, len(outcomes), maxAttempts, age).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	for i, outcome := range outcomes {
		exec(t, pool, `
			INSERT INTO job_attempts (job_id, number, due_at, started_at, finished_at, outcome)
			VALUES ($1::text::uuid, $2, now(), now() - $3::interval, CASE WHEN $4 <> '' THEN now() - $3::interval END, nullif($4, ''))`,
			id, i+1, age, outcome)
	}
	return id
}

// Every attempt that ended must be counted on exactly one path.
func TestMovesAreCountedOnce(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	const hour, old = "1 hour", "2 days"
	add := func(status string, max int, age string, outcomes ...string) {
		addHistory(t, pool, job.SamplesClient, status, max, age, outcomes...)
	}
	add("succeeded", 8, hour, "failed", "released", "expired", "succeeded")
	add("running", 8, hour, "failed", "")
	add("dead", 8, hour, "failed", "failed")                    // a permanent failure
	add("dead", 2, hour, "failed", "expired")                   // a lost worker, with no attempts left
	add("succeeded", 10, hour, "failed", "failed", "succeeded") // dead after 2, then retried by hand
	add("dead", 8, old, "failed")
	addHistory(t, pool, "private-client", "dead", 8, hour, "failed")

	got, err := jobs.Overview(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	want := job.Moves{Succeeded: 2, Retried: 6, Lost: 1, GaveUp: 3, ByHand: 1}
	if got.Moves != want {
		t.Errorf("moves = %+v, want %+v", got.Moves, want)
	}
	if got.Submitted != 5 || got.Dead != 3 {
		t.Errorf("submitted = %d, dead = %d, want 5 and 3", got.Submitted, got.Dead)
	}
	all, err := jobs.Overview(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	if all.Moves.GaveUp != 4 {
		t.Errorf("the operator sees %d that gave up, want 4", all.Moves.GaveUp)
	}
}

func TestRecentHasAttempts(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	first := addHistory(t, pool, job.SamplesClient, "succeeded", 8, "0", "failed", "succeeded")
	addHistory(t, pool, "private-client", "succeeded", 8, "0", "succeeded")
	addHistory(t, pool, job.SamplesClient, "queued", 8, "0")

	got, err := jobs.Recent(t.Context(), false, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(got[0].History) != 0 || got[1].ID != first || len(got[1].History) != 2 || got[1].History[1].Outcome != "succeeded" {
		t.Errorf("recent = %+v, want both sample jobs with their own attempts", got)
	}
	if got, err := jobs.Recent(t.Context(), false, 1); err != nil || len(got) != 1 {
		t.Errorf("limited to 1 = %d jobs, error = %v", len(got), err)
	}
}
