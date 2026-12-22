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
	Recover(context.Context) (int64, error)
}

// Handler does the work of one job.
type Handler func(context.Context, job.Job) job.Result

// Run starts count workers and the recovery loop. It returns once ctx is
// cancelled and every worker has finished its current job. Idle workers look
// for a job every interval.
func Run(ctx context.Context, store Store, handle Handler, count int, interval time.Duration) {
	var running sync.WaitGroup
	for range count {
		running.Go(func() { loop(ctx, store, handle, interval) })
	}
	running.Go(func() { recoverLoop(ctx, store) })
	running.Wait()
}

func loop(ctx context.Context, store Store, handle Handler, interval time.Duration) {
	errorDelay := interval
	for ctx.Err() == nil {
		// Not cancelled with ctx, so a job that has started can finish. It
		// starts before the claim, so it always ends before the lease does.
		leaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lease)
		claimed, err := claim(ctx, store)
		switch {
		case err == nil:
			errorDelay = interval
			work(leaseCtx, store, handle, claimed)
		case errors.Is(err, job.ErrNoneDue):
			errorDelay = interval
			wait(ctx, interval)
		case ctx.Err() == nil:
			slog.Error("claim failed", "error", err)
			wait(ctx, errorDelay)
			errorDelay = min(errorDelay*2, maxErrorDelay)
		}
		cancel()
	}
}

func claim(ctx context.Context, store Store) (job.Job, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return store.Claim(ctx, lease)
}

func work(ctx context.Context, store Store, handle Handler, claimed job.Job) {
	handlerCtx, cancel := context.WithTimeout(ctx, handlerTimeout)
	result := handle(handlerCtx, claimed)
	cancel()
	if result.Error != "" {
		result.RetryIn = max(result.RetryIn, retryDelay(claimed.Attempts))
	}

	log := slog.With("job_id", claimed.ID, "kind", claimed.Kind, "attempt", claimed.Attempts)
	status, err := save(ctx, store, claimed, result)
	if err != nil {
		log.Error("result not saved", "error", err)
		return
	}
	// The error can contain the handler's reply, so it is stored but not logged.
	log.Info("attempt finished", "status", status, "http_status", result.HTTPStatus)
}

// save keeps trying until the lease ends, so that a short database problem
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
		count, err := store.Recover(queryCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("recovery failed", "error", err)
		}
		if count > 0 {
			slog.Warn("recovered expired claims", "count", count)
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
