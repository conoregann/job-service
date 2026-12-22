package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

// fakeStore hands out its results in order, then has nothing due.
type fakeStore struct {
	mu       sync.Mutex
	claims   []any // job.Job or error
	claimed  []time.Time
	finished map[string]job.Status
}

func (f *fakeStore) Claim(context.Context) (job.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimed = append(f.claimed, time.Now())
	if len(f.claims) == 0 {
		return job.Job{}, job.ErrNoneDue
	}
	next := f.claims[0]
	f.claims = f.claims[1:]
	if err, ok := next.(error); ok {
		return job.Job{}, err
	}
	return next.(job.Job), nil
}

func (f *fakeStore) Finish(ctx context.Context, id string, status job.Status) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ctx.Err() == nil {
		f.finished[id] = status
	}
	return ctx.Err()
}

func TestResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Status{}, claims: []any{
			job.Job{ID: "1", Kind: "good"}, job.Job{ID: "2", Kind: "bad"}, job.Job{ID: "3", Kind: "unknown"},
		}}
		handlers := map[string]Handler{
			"good": func(context.Context, job.Job) error { return nil },
			"bad":  func(context.Context, job.Job) error { return errors.New("no") },
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		Run(ctx, store, handlers, 2, 100*time.Millisecond)

		want := map[string]job.Status{"1": job.Succeeded, "2": job.Dead, "3": job.Dead}
		for id, status := range want {
			if store.finished[id] != status {
				t.Errorf("job %s = %q, want %q", id, store.finished[id], status)
			}
		}
	})
}

func TestStopWaitsForRunningJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Status{}, claims: []any{
			job.Job{ID: "1", Kind: "slow"}, job.Job{ID: "2", Kind: "slow"},
		}}
		handlers := map[string]Handler{"slow": func(ctx context.Context, _ job.Job) error {
			time.Sleep(5 * time.Second)
			return ctx.Err()
		}}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		Run(ctx, store, handlers, 1, 100*time.Millisecond)

		if store.finished["1"] != job.Succeeded {
			t.Errorf("running job = %q, want it finished", store.finished["1"])
		}
		if len(store.claimed) != 1 {
			t.Errorf("claimed %d jobs, want none after stopping", len(store.claimed)-1)
		}
	})
}

func TestErrorsSlowDownClaims(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		down := errors.New("connection refused")
		store := &fakeStore{claims: []any{down, down, down, down, down, down, down}}
		ctx, cancel := context.WithTimeout(t.Context(), 42*time.Second)
		defer cancel()
		Run(ctx, store, nil, 1, 500*time.Millisecond)

		want := []time.Duration{500, 1000, 2000, 4000, 8000, 10000, 10000}
		if len(store.claimed) <= len(want) {
			t.Fatalf("%d claims, want more than %d", len(store.claimed), len(want))
		}
		for i, ms := range want {
			if got := store.claimed[i+1].Sub(store.claimed[i]); got != ms*time.Millisecond {
				t.Errorf("wait %d = %v, want %v", i+1, got, ms*time.Millisecond)
			}
		}
	})
}
