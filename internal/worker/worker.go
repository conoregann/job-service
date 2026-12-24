// Package worker claims jobs, runs their handlers and recovers lost jobs.
package worker

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

const (
	handlerTimeout = 120 * time.Second
	// The lease is longer than the time limit, so a healthy worker always
	// finishes or gives up before its job can be taken over.
	lease = handlerTimeout + 30*time.Second

	// When stopping, running handlers get stopTimeout to finish. Results then
	// get saveTimeout, so stopping always ends.
	stopTimeout = 30 * time.Second
	saveTimeout = 10 * time.Second

	recoveryInterval = 5 * time.Second
	queryTimeout     = 5 * time.Second
	maxErrorDelay    = 10 * time.Second

	firstRetry = 10 * time.Second
	maxRetry   = 10 * time.Minute
)

// Store is what workers need from the database.
type Store interface {
	Claim(ctx context.Context, lease time.Duration) (job.Job, error)
	Finish(context.Context, job.Job, job.Result) (job.Status, error)
	Recover(context.Context) ([]job.Job, error)
}

// Handler does the work of one job.
type Handler func(context.Context, job.Job) job.Result

// Run starts count workers and the recovery loop. Workers take turns to look
// for a job, every interval, so that having many of them costs nothing while
// they are idle. When ctx is cancelled, workers claim nothing more and have
// stopTimeout to finish. Jobs still running then go back to the queue.
func Run(ctx context.Context, store Store, handle Handler, count int, interval time.Duration) {
	handleCtx, cancelHandle := outlive(ctx, stopTimeout)
	defer cancelHandle()
	saveCtx, cancelSave := outlive(ctx, stopTimeout+saveTimeout)
	defer cancelSave()

	workersTotal.Set(float64(count))
	turn := make(chan struct{}, 1)
	var running sync.WaitGroup
	for range count {
		running.Go(func() { loop(ctx, handleCtx, saveCtx, store, handle, interval, turn) })
	}
	running.Go(func() { recoverLoop(ctx, store) })
	running.Wait()
}

// outlive returns a context that is cancelled d after ctx is.
func outlive(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	later, cancel := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() {
		wait(later, d)
		cancel()
	})
	return later, cancel
}

func loop(ctx, handleCtx, saveCtx context.Context, store Store, handle Handler, interval time.Duration, turn chan struct{}) {
	for {
		select {
		case turn <- struct{}{}:
		case <-ctx.Done():
			return
		}
		claimed, leaseCtx, cancel := next(ctx, saveCtx, store, interval)
		<-turn
		if cancel == nil {
			return
		}
		work(handleCtx, leaseCtx, store, handle, claimed)
		cancel()
	}
}

// next waits for a job and claims it. The returned context ends before the
// lease does. When ctx is cancelled first, cancel is nil.
func next(ctx, saveCtx context.Context, store Store, interval time.Duration) (claimed job.Job, leaseCtx context.Context, cancel context.CancelFunc) {
	errorDelay := interval
	for ctx.Err() == nil {
		// This starts before the claim, so it always ends before the lease does.
		leaseCtx, cancel := context.WithTimeout(saveCtx, lease)
		// Not cancelled with ctx. The database could have saved the claim
		// already, and the job would then wait for its lease to end.
		claimed, err := claim(leaseCtx, store)
		if err == nil {
			return claimed, leaseCtx, cancel
		}
		cancel()
		if errors.Is(err, job.ErrNoneDue) {
			errorDelay = interval
			wait(ctx, interval)
			continue
		}
		slog.Error("claim failed", "error", err)
		wait(ctx, errorDelay)
		errorDelay = min(errorDelay*2, maxErrorDelay)
	}
	return job.Job{}, nil, nil
}

func claim(ctx context.Context, store Store) (job.Job, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return store.Claim(ctx, lease)
}

func work(handleCtx, leaseCtx context.Context, store Store, handle Handler, claimed job.Job) {
	workersBusy.Inc()
	defer workersBusy.Dec()
	startDelay.Observe(time.Since(claimed.RunAt).Seconds())

	handlerCtx, cancel := context.WithTimeout(handleCtx, handlerTimeout)
	started := time.Now()
	result := handle(handlerCtx, claimed)
	handlerDuration.WithLabelValues(claimed.Kind).Observe(time.Since(started).Seconds())
	if result.Error != "" && result.HTTPStatus == 0 && errors.Is(handlerCtx.Err(), context.Canceled) {
		result = job.Result{Error: "service stopped", Released: true}
	}
	cancel()
	if result.Error != "" {
		result.RetryIn = max(result.RetryIn, retryDelay(claimed.Attempts))
	}

	log := slog.With("job_id", claimed.ID, "kind", claimed.Kind, "attempt", claimed.Attempts)
	status, err := save(leaseCtx, store, claimed, result)
	if err != nil {
		log.Error("result not saved", "error", err)
		return
	}
	outcome := "succeeded"
	if result.Released {
		outcome = "released"
	} else if result.Error != "" {
		outcome = "failed"
	}
	countAttempt(claimed.Kind, outcome, status)
	// The error can contain the handler's reply, so it is stored but not logged.
	log.Info("attempt finished", "status", status, "http_status", result.HTTPStatus)
}

// save keeps trying until ctx ends, so that a short database problem
// doesn't cause finished work to be repeated.
func save(ctx context.Context, store Store, claimed job.Job, result job.Result) (job.Status, error) {
	for delay := time.Second; ; delay = min(delay*2, maxErrorDelay) {
		queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
		status, err := store.Finish(queryCtx, claimed, result)
		cancel()
		if err == nil || errors.Is(err, job.ErrClaimLost) || ctx.Err() != nil {
			return status, err
		}
		wait(ctx, delay)
	}
}

// retryDelay doubles with each attempt, up to maxRetry. Half of it is random,
// so jobs that failed together don't all return together.
func retryDelay(attempt int) time.Duration {
	const enoughDoublings = 10 // more could overflow
	base := min(firstRetry<<min(attempt-1, enoughDoublings), maxRetry)
	return base/2 + rand.N(base/2+1)
}

func recoverLoop(ctx context.Context, store Store) {
	for ctx.Err() == nil {
		queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
		recovered, err := store.Recover(queryCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("recovery failed", "error", err)
		}
		for _, j := range recovered {
			countAttempt(j.Kind, "expired", j.Status)
		}
		if len(recovered) > 0 {
			slog.Warn("recovered expired claims", "count", len(recovered))
		}
		wait(ctx, recoveryInterval)
	}
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
