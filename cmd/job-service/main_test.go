package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/conoregann/job-service/internal/fakehandler"
	"github.com/conoregann/job-service/internal/handler"
	"github.com/conoregann/job-service/internal/httpapi"
	"github.com/conoregann/job-service/internal/job"
	"github.com/conoregann/job-service/internal/postgres"
	"github.com/conoregann/job-service/internal/postgrestest"
	"github.com/conoregann/job-service/internal/worker"
)

const secret = "test-secret"

// The test program can also run as the service, so that a test can kill it.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_SERVICE") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func newDatabase(t *testing.T) (*postgres.Jobs, *pgxpool.Pool) {
	t.Helper()
	pool := postgrestest.New(t)
	if err := postgres.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return postgres.NewJobs(pool, 10), pool
}

func handlerConfig(url string) string {
	return fmt.Sprintf(`{"demo.task": {"url": %q, "secret": %q}}`, url, secret)
}

func outcomes(t *testing.T, pool *pgxpool.Pool, id string) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		"SELECT coalesce(outcome, 'running') FROM job_attempts WHERE job_id = $1::text::uuid ORDER BY number", id)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// waitFor checks a condition until it holds, for up to 15 seconds.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Jobs submitted over HTTP reach a real handler, and end as they should.
func TestJobs(t *testing.T) {
	jobs, pool := newDatabase(t)
	fake := fakehandler.New(secret)
	fakeServer := httptest.NewServer(fake)
	defer fakeServer.Close()
	handlers, err := handler.New(handlerConfig(fakeServer.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx, jobs, handlers.Call, 2, 10*time.Millisecond)
	}()
	defer func() { stop(); <-done }()

	keys := []httpapi.Key{{Client: "a", Hash: sha256.Sum256([]byte("key"))}}
	server := httptest.NewServer(httpapi.New(jobs, keys, handlers.Kinds()))
	defer server.Close()
	send := func(t *testing.T, method, path, key, body string) job.Job {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer key")
		r.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("%s %s: %s", method, path, resp.Status)
		}
		var got job.Job
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	always := slices.Repeat([]string{"failed"}, 8)
	tests := []struct {
		name     string
		payload  string
		status   job.Status
		outcomes []string
	}{
		{"succeeds", `{}`, job.Succeeded, []string{"succeeded"}},
		{"fails twice", `{"fail_times": 2}`, job.Succeeded, []string{"failed", "failed", "succeeded"}},
		{"always fails", `{"fail_times": 100}`, job.Dead, always},
		{"permanent error", `{"fail_times": 100, "status": 422}`, job.Dead, []string{"failed"}},
		{"dropped connection", `{"fail_times": 1, "drop": true}`, job.Succeeded, []string{"failed", "succeeded"}},
		{"lost reply", `{"lose_reply": true}`, job.Succeeded, []string{"failed", "succeeded"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saved := send(t, http.MethodPost, "/v1/jobs", tt.name, `{"kind": "demo.task", "payload": `+tt.payload+`}`)
			var got job.Job
			waitFor(t, "job finishes", func() bool {
				// Retries are made due at once.
				if _, err := pool.Exec(t.Context(), "UPDATE jobs SET run_at = now() WHERE status = 'queued'"); err != nil {
					t.Fatal(err)
				}
				got = send(t, http.MethodGet, "/v1/jobs/"+saved.ID, "", "")
				return got.FinishedAt != nil
			})
			if got.Status != tt.status {
				t.Errorf("status = %s, want %s", got.Status, tt.status)
			}
			if found := outcomes(t, pool, saved.ID); !slices.Equal(found, tt.outcomes) {
				t.Errorf("attempts = %v, want %v", found, tt.outcomes)
			}
			if n := fake.Received(saved.ID); n != len(tt.outcomes) {
				t.Errorf("handler received the job %d times, want %d", n, len(tt.outcomes))
			}
		})
	}
}

// A service is killed while its handler is running. Another copy finishes the
// job, and the first copy's claim can no longer change it.
func TestKilledServiceIsReplaced(t *testing.T) {
	jobs, pool := newDatabase(t)
	fake := fakehandler.New(secret)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			io.Copy(io.Discard, r.Body)
			<-r.Context().Done() // the service was killed
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()

	first := startService(t, pool, server.URL)
	saved, _, err := jobs.Submit(t.Context(), job.Request{Client: "a", Key: "1", Kind: "demo.task", Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "handler is called", func() bool { return calls.Load() == 1 })
	lost, err := jobs.Get(t.Context(), "a", saved.ID)
	if err != nil || lost.Status != job.Running {
		t.Fatalf("job = %+v, error = %v, want it running", lost, err)
	}
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	first.Wait()

	// Skip the wait for the lease to end.
	if _, err := pool.Exec(t.Context(), "UPDATE jobs SET lease_expires_at = now()"); err != nil {
		t.Fatal(err)
	}
	startService(t, pool, server.URL)
	waitFor(t, "another copy finishes the job", func() bool {
		found, err := jobs.Get(t.Context(), "a", saved.ID)
		return err == nil && found.Status == job.Succeeded
	})
	if got := outcomes(t, pool, saved.ID); !slices.Equal(got, []string{"expired", "succeeded"}) {
		t.Errorf("attempts = %v, want expired, then succeeded", got)
	}
	if _, err := jobs.Finish(t.Context(), lost, job.Result{Error: "late"}); !errors.Is(err, job.ErrClaimLost) {
		t.Errorf("late result: error = %v, want %v", err, job.ErrClaimLost)
	}
}

func startService(t *testing.T, pool *pgxpool.Pool, handlerURL string) *exec.Cmd {
	t.Helper()
	database, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	database.Path = "/" + pool.Config().ConnConfig.Database
	service := exec.Command(os.Args[0])
	service.Env = append(os.Environ(),
		"RUN_AS_SERVICE=1",
		"DATABASE_URL="+database.String(),
		"LISTEN_ADDR=localhost:0",
		"API_KEYS=a:"+strings.Repeat("00", sha256.Size),
		"HANDLERS="+handlerConfig(handlerURL))
	service.Stdout, service.Stderr = t.Output(), t.Output()
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		service.Process.Kill()
		service.Wait()
	})
	return service
}
