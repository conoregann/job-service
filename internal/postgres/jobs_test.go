package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/conoregann/job-service/internal/job"
	"github.com/conoregann/job-service/internal/postgrestest"
)

func newJobs(t *testing.T, maxUnfinished int) (*Jobs, *pgxpool.Pool) {
	t.Helper()
	pool := postgrestest.New(t)
	if err := Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return NewJobs(pool, maxUnfinished), pool
}

func request(key, payload string) job.Request {
	return job.Request{Client: "a", Key: key, Kind: "test", Payload: json.RawMessage(payload)}
}

func submit(t *testing.T, jobs *Jobs, key string) job.Job {
	t.Helper()
	saved, created, err := jobs.Submit(t.Context(), request(key, `{"n": 1}`))
	if err != nil || !created {
		t.Fatalf("submit %q: created = %v, error = %v", key, created, err)
	}
	return saved
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func TestSubmitRepeats(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	first, created, err := jobs.Submit(t.Context(), request("1", `{"a": 1, "b": 2}`))
	if err != nil || !created {
		t.Fatalf("created = %v, error = %v", created, err)
	}
	if first.Status != job.Queued || first.FinishedAt != nil {
		t.Errorf("new job = %+v, want it queued", first)
	}

	again, created, err := jobs.Submit(t.Context(), request("1", `{"b":2,"a":1}`))
	if err != nil || created || again.ID != first.ID {
		t.Errorf("repeat: ID = %s, created = %v, error = %v, want ID %s", again.ID, created, err, first.ID)
	}
	if _, _, err := jobs.Submit(t.Context(), request("1", `{"a": 2}`)); !errors.Is(err, job.ErrKeyConflict) {
		t.Errorf("changed payload: error = %v, want %v", err, job.ErrKeyConflict)
	}
	otherKind := request("1", `{"a": 1, "b": 2}`)
	otherKind.Kind = "other"
	if _, _, err := jobs.Submit(t.Context(), otherKind); !errors.Is(err, job.ErrKeyConflict) {
		t.Errorf("changed kind: error = %v, want %v", err, job.ErrKeyConflict)
	}
}

func TestSubmitTogether(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	type result struct {
		id      string
		created bool
		err     error
	}
	const requests = 20
	start := make(chan struct{})
	results := make(chan result, requests)
	for range requests {
		go func() {
			<-start
			saved, created, err := jobs.Submit(t.Context(), request("1", `{}`))
			results <- result{saved.ID, created, err}
		}()
	}
	close(start)

	ids := map[string]bool{}
	created := 0
	for range requests {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
		}
		ids[r.id] = true
		if r.created {
			created++
		}
	}
	if len(ids) != 1 || created != 1 {
		t.Errorf("%d job IDs and %d created, want 1 of each", len(ids), created)
	}
}

func TestSubmitLimit(t *testing.T) {
	jobs, pool := newJobs(t, 2)
	submit(t, jobs, "1")
	submit(t, jobs, "2")
	if _, _, err := jobs.Submit(t.Context(), request("3", `{}`)); !errors.Is(err, job.ErrTooMany) {
		t.Errorf("over the limit: error = %v, want %v", err, job.ErrTooMany)
	}
	if _, created, err := jobs.Submit(t.Context(), request("1", `{"n": 1}`)); err != nil || created {
		t.Errorf("repeat at the limit: created = %v, error = %v", created, err)
	}
	other := request("1", `{}`)
	other.Client = "b"
	if _, _, err := jobs.Submit(t.Context(), other); err != nil {
		t.Errorf("another client: %v", err)
	}
	exec(t, pool, "UPDATE jobs SET status = 'succeeded', finished_at = now() WHERE idempotency_key = '2'")
	submit(t, jobs, "3")
}

func TestSubmitRefusesWhatCannotBeStored(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	payloads := map[string]string{
		"null character":  `{"a": "\u0000"}`,
		"enormous number": `{"a": 1e999999}`,
		"deep nesting":    `{"a": ` + strings.Repeat("[", 9000) + strings.Repeat("]", 9000) + `}`,
	}
	for name, payload := range payloads {
		_, _, err := jobs.Submit(t.Context(), request(name, payload))
		if err != nil && !errors.Is(err, job.ErrInvalid) {
			t.Errorf("%s: error = %v, want %v", name, err, job.ErrInvalid)
		}
		if err == nil && name != "deep nesting" { // The depth allowed depends on the server.
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestGet(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	if found, err := jobs.Get(t.Context(), "a", saved.ID); err != nil || found.ID != saved.ID {
		t.Errorf("job = %+v, error = %v", found, err)
	}
	for name, args := range map[string][2]string{
		"another client": {"b", saved.ID},
		"unknown ID":     {"a", "00000000-0000-0000-0000-000000000000"},
		"not an ID":      {"a", "1"},
	} {
		if _, err := jobs.Get(t.Context(), args[0], args[1]); !errors.Is(err, job.ErrNotFound) {
			t.Errorf("%s: error = %v, want %v", name, err, job.ErrNotFound)
		}
	}
}

func claim(t *testing.T, jobs *Jobs) job.Job {
	t.Helper()
	claimed, err := jobs.Claim(t.Context(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return claimed
}

func get(t *testing.T, jobs *Jobs, id string) job.Job {
	t.Helper()
	found, err := jobs.Get(t.Context(), "a", id)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// attempts describes a job's attempts in order, such as "failed 503 down".
func attempts(t *testing.T, pool *pgxpool.Pool, id string) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT concat_ws(' ', coalesce(outcome, 'running'), http_status, error)
		FROM job_attempts WHERE job_id = $1::text::uuid ORDER BY number`, id)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestFinish(t *testing.T) {
	tests := []struct {
		name    string
		result  job.Result
		status  job.Status
		attempt string
	}{
		{"success", job.Result{HTTPStatus: 200}, job.Succeeded, "succeeded 200"},
		{"failure", job.Result{HTTPStatus: 503, Error: "down", RetryIn: time.Hour}, job.Queued, "failed 503 down"},
		{"no answer", job.Result{Error: "no answer", RetryIn: time.Hour}, job.Queued, "failed no answer"},
		{"released", job.Result{Error: "stopped", Released: true, RetryIn: time.Hour}, job.Queued, "released stopped"},
		{"permanent failure", job.Result{HTTPStatus: 422, Error: "bad", Permanent: true}, job.Dead, "failed 422 bad"},
	}
	jobs, pool := newJobs(t, 100)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saved := submit(t, jobs, tt.name)
			claimed := claim(t, jobs)
			status, err := jobs.Finish(t.Context(), claimed, tt.result)
			if err != nil || status != tt.status {
				t.Fatalf("status = %q, error = %v, want %q", status, err, tt.status)
			}
			found := get(t, jobs, saved.ID)
			if found.Status != tt.status || (found.FinishedAt == nil) != (tt.status == job.Queued) || found.LeaseToken != "" {
				t.Errorf("job = %+v", found)
			}
			if (tt.result.Error == "") != (found.LastError == nil) || found.LastError != nil && *found.LastError != tt.result.Error {
				t.Errorf("last error = %v, want %q", found.LastError, tt.result.Error)
			}
			if tt.status == job.Queued && time.Until(found.RunAt) < 50*time.Minute {
				t.Errorf("due at %v, want about an hour from now", found.RunAt)
			}
			if got := attempts(t, pool, saved.ID); !slices.Equal(got, []string{tt.attempt}) {
				t.Errorf("attempts = %q, want %q", got, tt.attempt)
			}
			if _, err := jobs.Finish(t.Context(), claimed, tt.result); !errors.Is(err, job.ErrClaimLost) {
				t.Errorf("second result: error = %v, want %v", err, job.ErrClaimLost)
			}
		})
	}
}

func TestRetriesEnd(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	for n := 1; n <= 8; n++ {
		claimed := claim(t, jobs)
		if claimed.Attempts != n {
			t.Fatalf("attempt = %d, want %d", claimed.Attempts, n)
		}
		want := job.Queued
		if n == 8 {
			want = job.Dead
		}
		if status, err := jobs.Finish(t.Context(), claimed, job.Result{Error: "down"}); err != nil || status != want {
			t.Fatalf("after attempt %d: status = %q, error = %v, want %q", n, status, err, want)
		}
	}
	if got := attempts(t, pool, saved.ID); len(got) != 8 {
		t.Errorf("%d attempts recorded, want 8", len(got))
	}
}

func TestLateResultIsRejected(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	late := claim(t, jobs)
	if got, err := jobs.Recover(t.Context()); err != nil || len(got) != 0 {
		t.Fatalf("recovered %d claims that had not expired, error = %v", len(got), err)
	}
	exec(t, pool, "UPDATE jobs SET lease_expires_at = now()")
	if got, err := jobs.Recover(t.Context()); err != nil || len(got) != 1 {
		t.Fatalf("recovered %d claims, error = %v, want 1", len(got), err)
	}
	if found := get(t, jobs, saved.ID); found.Status != job.Queued {
		t.Fatalf("recovered job is %s, want queued", found.Status)
	}

	current := claim(t, jobs)
	if _, err := jobs.Finish(t.Context(), late, job.Result{Error: "late", Permanent: true}); !errors.Is(err, job.ErrClaimLost) {
		t.Errorf("late result: error = %v, want %v", err, job.ErrClaimLost)
	}
	if found := get(t, jobs, saved.ID); found.Status != job.Running || found.LeaseToken != current.LeaseToken {
		t.Errorf("the late result changed the job: %+v", found)
	}
	if _, err := jobs.Finish(t.Context(), current, job.Result{HTTPStatus: 200}); err != nil {
		t.Errorf("current result: %v", err)
	}
	if got := attempts(t, pool, saved.ID); !slices.Equal(got, []string{"expired claim expired", "succeeded 200"}) {
		t.Errorf("attempts = %q", got)
	}
}

func TestExpiredLastAttemptIsDead(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	exec(t, pool, "UPDATE jobs SET attempts = 7")
	claim(t, jobs)
	exec(t, pool, "UPDATE jobs SET lease_expires_at = now()")
	if _, err := jobs.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if found := get(t, jobs, saved.ID); found.Status != job.Dead || found.FinishedAt == nil {
		t.Errorf("job = %+v, want it dead", found)
	}
}

func TestListAndRequeue(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	first, second := submit(t, jobs, "1"), submit(t, jobs, "2")
	if _, err := jobs.Requeue(t.Context(), "a", first.ID); !errors.Is(err, job.ErrNotDead) {
		t.Errorf("queued job: error = %v, want %v", err, job.ErrNotDead)
	}
	if _, err := jobs.Finish(t.Context(), claim(t, jobs), job.Result{Error: "bad", Permanent: true}); err != nil {
		t.Fatal(err)
	}

	list := func(client string, status job.Status) []string {
		t.Helper()
		found, err := jobs.List(t.Context(), client, status)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, f := range found {
			ids = append(ids, f.ID)
		}
		return ids
	}
	if got := list("a", ""); !slices.Equal(got, []string{second.ID, first.ID}) {
		t.Errorf("all jobs = %v, want the newest first", got)
	}
	if got := list("a", job.Dead); !slices.Equal(got, []string{first.ID}) {
		t.Errorf("dead jobs = %v, want %s", got, first.ID)
	}
	if got := list("b", ""); len(got) != 0 {
		t.Errorf("another client sees %v", got)
	}

	if _, err := jobs.Requeue(t.Context(), "b", first.ID); !errors.Is(err, job.ErrNotFound) {
		t.Errorf("another client: error = %v, want %v", err, job.ErrNotFound)
	}
	requeued, err := jobs.Requeue(t.Context(), "a", first.ID)
	if err != nil || requeued.Status != job.Queued || requeued.FinishedAt != nil || requeued.MaxAttempts != 9 {
		t.Errorf("requeued = %+v, error = %v, want it queued with 8 more attempts", requeued, err)
	}
}

// 20 workers empty a queue of 1,000 jobs. Each job must be claimed exactly once.
func TestClaimRace(t *testing.T) {
	const workers, total = 20, 1000
	jobs, pool := newJobs(t, total)
	exec(t, pool, `INSERT INTO jobs (client, kind, payload, idempotency_key)
		SELECT 'a', 'test', '{}', n::text FROM generate_series(1, $1::int) AS n`, total)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	type result struct {
		ids []string
		err error
	}
	start := make(chan struct{})
	results := make(chan result, workers)
	for range workers {
		go func() {
			<-start
			var r result
			for {
				claimed, err := jobs.Claim(ctx, time.Minute)
				if errors.Is(err, job.ErrNoneDue) {
					break
				}
				if err != nil {
					r.err = err
					break
				}
				r.ids = append(r.ids, claimed.ID)
			}
			results <- r
		}()
	}
	close(start)

	claims := map[string]int{}
	for range workers {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
		}
		for _, id := range r.ids {
			claims[id]++
		}
	}
	repeated := 0
	for _, n := range claims {
		if n > 1 {
			repeated++
		}
	}
	if len(claims) != total || repeated != 0 {
		t.Errorf("claimed %d different jobs, %d of them more than once; want %d and 0", len(claims), repeated, total)
	}
}

func TestClaimSkipsLockedJobs(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	locked := submit(t, jobs, "1")
	free := submit(t, jobs, "2")

	// Another worker is part-way through claiming the first job.
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(t.Context(), "SELECT FROM jobs WHERE id = $1::text::uuid FOR UPDATE", locked.ID); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	claimed, err := jobs.Claim(ctx, time.Minute)
	if err != nil {
		t.Fatalf("claim waited or failed: %v", err)
	}
	if claimed.ID != free.ID {
		t.Errorf("claimed %s, want the unlocked job %s", claimed.ID, free.ID)
	}
}

func TestClaimOrder(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	// The job submitted first is due last, so that ID order gives the wrong answer.
	for i, due := range []string{"-1 minute", "-2 minutes", "-3 minutes", "1 hour"} {
		saved := submit(t, jobs, fmt.Sprint(i))
		exec(t, pool, "UPDATE jobs SET run_at = now() + $2::text::interval WHERE id = $1::text::uuid", saved.ID, due)
	}
	var want []string
	rows, err := pool.Query(t.Context(), "SELECT id::text FROM jobs WHERE run_at <= now() ORDER BY run_at")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		want = append(want, id)
	}
	if rows.Err() != nil || len(want) != 3 {
		t.Fatalf("%d jobs due, want 3 (error: %v)", len(want), rows.Err())
	}

	for i, id := range want {
		claimed, err := jobs.Claim(t.Context(), time.Minute)
		if err != nil || claimed.ID != id {
			t.Fatalf("claim %d = %q, error = %v, want %s", i+1, claimed.ID, err, id)
		}
	}
	if _, err := jobs.Claim(t.Context(), time.Minute); !errors.Is(err, job.ErrNoneDue) {
		t.Errorf("with only a future job left: error = %v, want %v", err, job.ErrNoneDue)
	}
}

func TestClaimReturnsRunningJob(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	claimed, err := jobs.Claim(t.Context(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != saved.ID || claimed.Kind != "test" || string(claimed.Payload) != `{"n": 1}` || claimed.Status != job.Running ||
		claimed.Attempts != 1 || claimed.LeaseToken == "" {
		t.Errorf("claimed %+v with payload %s, want the whole job, running with a claim", claimed, claimed.Payload)
	}
	stored, err := jobs.Get(t.Context(), "a", saved.ID)
	if err != nil || stored.Status != job.Running {
		t.Errorf("stored status = %q, error = %v, want running", stored.Status, err)
	}
}

func TestClaimIgnoresOtherStates(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	exec(t, pool, `INSERT INTO jobs (client, kind, payload, idempotency_key, status, finished_at, lease_token, lease_expires_at) VALUES
		('a', 'test', '{}', '1', 'running', NULL, gen_random_uuid(), now()),
		('a', 'test', '{}', '2', 'succeeded', now(), NULL, NULL),
		('a', 'test', '{}', '3', 'dead', now(), NULL, NULL)`)
	if claimed, err := jobs.Claim(t.Context(), time.Minute); !errors.Is(err, job.ErrNoneDue) {
		t.Errorf("claimed %+v, error = %v, want %v", claimed, err, job.ErrNoneDue)
	}
}

func TestQueueMetrics(t *testing.T) {
	jobs, pool := newJobs(t, 10)
	exec(t, pool, `
		INSERT INTO jobs (client, idempotency_key, kind, payload, status, run_at, finished_at) VALUES
			('a', '1', 'test', '{}', 'queued', now() - interval '90 seconds', NULL),
			('a', '2', 'test', '{}', 'queued', now() + interval '1 hour', NULL),
			('a', '3', 'test', '{}', 'dead', now() - interval '1 day', now()),
			('a', '4', 'test', '{}', 'succeeded', now() - interval '1 day', now())`)
	want := `
		# HELP jobs_current Jobs that haven't succeeded.
		# TYPE jobs_current gauge
		jobs_current{status="dead"} 1
		jobs_current{status="queued"} 2
		jobs_current{status="running"} 0
	`
	if err := testutil.CollectAndCompare(jobs, strings.NewReader(want), "jobs_current"); err != nil {
		t.Error(err)
	}
	exec(t, pool, "DELETE FROM jobs WHERE idempotency_key <> '1'")
	registry := prometheus.NewRegistry()
	registry.MustRegister(jobs)
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() != "jobs_overdue_oldest_seconds" {
			continue
		}
		if got := family.GetMetric()[0].GetGauge().GetValue(); got < 90 || got > 100 {
			t.Errorf("a job due 90 seconds ago has waited %v seconds", got)
		}
	}

	// Without a database, the metrics are missing and not zero.
	pool.Close()
	if count := testutil.CollectAndCount(jobs); count != 0 {
		t.Errorf("%d metrics without a database", count)
	}
}
