package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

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

func TestFinish(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	if err := jobs.Finish(t.Context(), saved.ID, job.Succeeded); !errors.Is(err, job.ErrNotRunning) {
		t.Errorf("queued job: error = %v, want %v", err, job.ErrNotRunning)
	}
	exec(t, pool, "UPDATE jobs SET status = 'running'")
	if err := jobs.Finish(t.Context(), saved.ID, job.Succeeded); err != nil {
		t.Fatal(err)
	}
	found, err := jobs.Get(t.Context(), "a", saved.ID)
	if err != nil || found.Status != job.Succeeded || found.FinishedAt == nil {
		t.Errorf("job = %+v, error = %v, want it succeeded", found, err)
	}
	if err := jobs.Finish(t.Context(), saved.ID, job.Dead); !errors.Is(err, job.ErrNotRunning) {
		t.Errorf("finished job: error = %v, want %v", err, job.ErrNotRunning)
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
				claimed, err := jobs.Claim(ctx)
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
	claimed, err := jobs.Claim(ctx)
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
		claimed, err := jobs.Claim(t.Context())
		if err != nil || claimed.ID != id {
			t.Fatalf("claim %d = %q, error = %v, want %s", i+1, claimed.ID, err, id)
		}
	}
	if _, err := jobs.Claim(t.Context()); !errors.Is(err, job.ErrNoneDue) {
		t.Errorf("with only a future job left: error = %v, want %v", err, job.ErrNoneDue)
	}
}

func TestClaimReturnsRunningJob(t *testing.T) {
	jobs, _ := newJobs(t, 100)
	saved := submit(t, jobs, "1")
	claimed, err := jobs.Claim(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != saved.ID || claimed.Kind != "test" || string(claimed.Payload) != `{"n": 1}` || claimed.Status != job.Running {
		t.Errorf("claimed %+v with payload %s, want the whole job, running", claimed, claimed.Payload)
	}
	stored, err := jobs.Get(t.Context(), "a", saved.ID)
	if err != nil || stored.Status != job.Running {
		t.Errorf("stored status = %q, error = %v, want running", stored.Status, err)
	}
}

func TestClaimIgnoresOtherStates(t *testing.T) {
	jobs, pool := newJobs(t, 100)
	exec(t, pool, `INSERT INTO jobs (client, kind, payload, idempotency_key, status, finished_at) VALUES
		('a', 'test', '{}', '1', 'running', NULL),
		('a', 'test', '{}', '2', 'succeeded', now()),
		('a', 'test', '{}', '3', 'dead', now())`)
	if claimed, err := jobs.Claim(t.Context()); !errors.Is(err, job.ErrNoneDue) {
		t.Errorf("claimed %+v, error = %v, want %v", claimed, err, job.ErrNoneDue)
	}
}
