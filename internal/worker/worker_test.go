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
	statuses map[string]job.Status // returned by Finish
	expired  []job.Job             // returned by the first Recover

	claimTakes time.Duration
}

func (f *fakeStore) Recover(context.Context) ([]job.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recovers++
	expired := f.expired
	f.expired = nil
	return expired, nil
}

func (f *fakeStore) Claim(ctx context.Context, _ time.Duration) (job.Job, error) {
	wait(ctx, f.claimTakes)
	if ctx.Err() != nil {
		return job.Job{}, ctx.Err()
	}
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
	return f.statuses[claimed.ID], nil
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
		ctx, cancel := context.WithTimeout(t.Context(), handlerTimeout+time.Second)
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

// Handlers that are still running after stopTimeout are cancelled, and their
// jobs handed back. An answer that arrives in time still counts.
func TestStopHandsBackSlowJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Result{}, claims: []any{
			job.Job{ID: "slow", Attempts: 1}, job.Job{ID: "answered", Attempts: 1},
		}}
		handle := func(ctx context.Context, claimed job.Job) job.Result {
			<-ctx.Done()
			if claimed.ID == "answered" {
				return job.Result{HTTPStatus: 503, Error: "down"}
			}
			return job.Result{Error: "handler did not answer"}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		Run(ctx, store, handle, 2, 100*time.Millisecond)

		if took := time.Since(start); took != time.Second+stopTimeout {
			t.Errorf("stopped after %v, want %v", took, time.Second+stopTimeout)
		}
		if got := store.finished["slow"]; !got.Released || got.RetryIn < 5*time.Second {
			t.Errorf("slow job = %+v, want it released with a retry delay", got)
		}
		if got := store.finished["answered"]; got.Released || got.HTTPStatus != 503 {
			t.Errorf("answered job = %+v, want the handler's reply", got)
		}
	})
}

func TestStopEndsWithoutDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{finished: map[string]job.Result{}, claims: []any{job.Job{ID: "1", Attempts: 1}}}
		for range 1000 {
			store.saveErrs = append(store.saveErrs, errors.New("connection refused"))
		}
		handle := func(context.Context, job.Job) job.Result { return job.Result{HTTPStatus: 200} }
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		Run(ctx, store, handle, 1, 100*time.Millisecond)
		if took := time.Since(start); took != time.Second+stopTimeout+saveTimeout {
			t.Errorf("stopped after %v, want %v", took, time.Second+stopTimeout+saveTimeout)
		}
	})
}

// A claim that is under way when the service stops is still used. Otherwise
// its job would wait for the lease to end.
func TestStopKeepsClaimUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{claimTakes: 2 * time.Second, finished: map[string]job.Result{}, claims: []any{job.Job{ID: "1"}}}
		handle := func(context.Context, job.Job) job.Result { return job.Result{HTTPStatus: 200} }
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		Run(ctx, store, handle, 1, 100*time.Millisecond)
		if _, saved := store.finished["1"]; !saved {
			t.Error("the claimed job was not run")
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

func TestOneIdleWorkerLooksForJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Five jobs arrive together, and each keeps its worker busy to the end.
		store := &fakeStore{finished: map[string]job.Result{}}
		for _, id := range []string{"1", "2", "3", "4", "5"} {
			store.claims = append(store.claims, job.Job{ID: id})
		}
		handle := func(ctx context.Context, _ job.Job) job.Result {
			wait(ctx, 10*time.Second)
			return job.Result{HTTPStatus: 200}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 9900*time.Millisecond)
		defer cancel()
		started := time.Now()
		Run(ctx, store, handle, 50, 500*time.Millisecond)

		if len(store.finished) != 5 || store.claimed[4].Sub(started) != 0 {
			t.Errorf("%d of 5 jobs ran, the last after %v; want all at once", len(store.finished), store.claimed[4].Sub(started))
		}
		if idle := len(store.claimed) - 5; idle != 20 {
			t.Errorf("idle workers looked %d times in 10 seconds, want 20", idle)
		}
	})
}
