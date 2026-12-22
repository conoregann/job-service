package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/conoregann/job-service/internal/httpapi"
	"github.com/conoregann/job-service/internal/job"
	"github.com/conoregann/job-service/internal/postgres"
	"github.com/conoregann/job-service/internal/postgrestest"
	"github.com/conoregann/job-service/internal/worker"
)

// A job submitted over HTTP is claimed, run and reported as succeeded.
func TestJobSucceeds(t *testing.T) {
	pool := postgrestest.New(t)
	if err := postgres.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	jobs := postgres.NewJobs(pool, 10)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx, jobs, handlers, 2, 10*time.Millisecond)
	}()
	defer func() { stop(); <-done }()

	keys := []httpapi.Key{{Client: "a", Hash: sha256.Sum256([]byte("key"))}}
	server := httptest.NewServer(httpapi.New(jobs, keys, []string{"demo.noop"}))
	defer server.Close()
	send := func(method, path, body string) job.Job {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer key")
		r.Header.Set("Idempotency-Key", "1")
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

	saved := send(http.MethodPost, "/v1/jobs", `{"kind": "demo.noop", "payload": {}}`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := send(http.MethodGet, "/v1/jobs/"+saved.ID, "")
		if got.Status == job.Succeeded {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("job is still %s after 5 seconds", got.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
