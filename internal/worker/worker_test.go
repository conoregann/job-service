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
	saveErrs []error // returned by Finish before it starts working
	finished map[string]job.Result
	recovers int
}

func (f *fakeStore) Recover(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recovers++
	return 0, nil
}

func (f *fakeStore) Claim(context.Context, time.Duration) (job.Job, error) {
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

func (f *fakeStore) Finish(ctx context.Context, claimed job.Job, result job.Result) (job.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if len(f.saveErrs) > 0 {
		err := f.saveErrs[0]
		f.saveErrs = f.saveErrs[1:]
		return "", err
	}
	f.finished[claimed.ID] = result
	return "", nil
}

func TestResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Result{}, claims: []any{
			job.Job{ID: "good", Attempts: 1}, job.Job{ID: "bad", Attempts: 1}, job.Job{ID: "wait", Attempts: 1},
		}}
		handle := func(_ context.Context, claimed job.Job) job.Result {
			return map[string]job.Result{
				"good": {HTTPStatus: 200},
				"bad":  {HTTPStatus: 503, Error: "no"},
				"wait": {HTTPStatus: 429, Error: "no", RetryIn: time.Hour},
			}[claimed.ID]
		}
		ctx, cancel := context.WithTimeout(t.Context(), 11*time.Second)
		defer cancel()
		Run(ctx, store, handle, 2, 100*time.Millisecond)

		if got := store.finished["good"]; got != (job.Result{HTTPStatus: 200}) {
			t.Errorf("good = %+v", got)
		}
		if got := store.finished["bad"].RetryIn; got < 5*time.Second || got > 10*time.Second {
			t.Errorf("bad job retries in %v, want 5 to 10 seconds", got)
		}
		if got := store.finished["wait"].RetryIn; got != time.Hour {
			t.Errorf("handler asked for an hour, job retries in %v", got)
		}
		if store.recovers != 3 {
			t.Errorf("%d recovery checks in 11 seconds, want 3", store.recovers)
		}
	})
}

func TestRetryDelay(t *testing.T) {
	for attempt, longest := range map[int]time.Duration{
		1: 10 * time.Second, 2: 20 * time.Second, 6: 320 * time.Second, 7: 10 * time.Minute, 1000: 10 * time.Minute,
	} {
		different := map[time.Duration]bool{}
		for range 1000 {
			got := retryDelay(attempt)
			if got < longest/2 || got > longest {
				t.Fatalf("attempt %d: delay = %v, want %v to %v", attempt, got, longest/2, longest)
			}
			different[got] = true
		}
		if len(different) < 100 {
			t.Errorf("attempt %d: only %d different delays", attempt, len(different))
		}
	}
}

func TestHandlerTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Result{}, claims: []any{job.Job{ID: "1", Attempts: 1}}}
		var took time.Duration
		handle := func(ctx context.Context, _ job.Job) job.Result {
			start := time.Now()
			<-ctx.Done()
			took = time.Since(start)
			return job.Result{Error: "timed out"}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		Run(ctx, store, handle, 1, time.Second)
		if took != handlerTimeout {
			t.Errorf("handler stopped after %v, want %v", took, handlerTimeout)
		}
		if store.finished["1"].Error == "" {
			t.Error("the timeout was not saved")
		}
	})
}

func TestSaveKeepsTrying(t *testing.T) {
	down := errors.New("connection refused")
	always := make([]error, 1000)
	for i := range always {
		always[i] = down
	}
	tests := []struct {
		name  string
		errs  []error
		saved bool
		took  time.Duration
	}{
		{"short problem", []error{down, down}, true, 3 * time.Second},
		{"claim lost", []error{job.ErrClaimLost}, false, 0},
		{"until the lease ends", always, false, lease},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &fakeStore{finished: map[string]job.Result{}, saveErrs: tt.errs}
				ctx, cancel := context.WithTimeout(t.Context(), lease)
				defer cancel()
				start := time.Now()
				_, err := save(ctx, store, job.Job{ID: "1"}, job.Result{})
				if (err == nil) != tt.saved {
					t.Errorf("error = %v, want saved = %v", err, tt.saved)
				}
				if took := time.Since(start); took != tt.took {
					t.Errorf("took %v, want %v", took, tt.took)
				}
			})
		})
	}
}

func TestStopWaitsForRunningJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Result{}, claims: []any{job.Job{ID: "1"}, job.Job{ID: "2"}}}
		handle := func(ctx context.Context, _ job.Job) job.Result {
			time.Sleep(5 * time.Second)
			if ctx.Err() != nil {
				return job.Result{Error: "cancelled"}
			}
			return job.Result{}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		Run(ctx, store, handle, 1, 100*time.Millisecond)

		if got, saved := store.finished["1"]; !saved || got.Error != "" {
			t.Errorf("running job = %+v, saved = %v, want it finished", got, saved)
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
