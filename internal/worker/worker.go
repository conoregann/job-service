// Package worker claims jobs and runs their handlers.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

const maxErrorDelay = 10 * time.Second

// Store is what workers need from the database.
type Store interface {
	Claim(context.Context) (job.Job, error)
	Finish(ctx context.Context, id string, status job.Status) error
}

// Handler does the work of one job.
type Handler func(context.Context, job.Job) error

// Run starts count workers and returns once ctx is cancelled and every worker
// has finished its current job. Idle workers look for a job every interval.
func Run(ctx context.Context, store Store, handlers map[string]Handler, count int, interval time.Duration) {
	var workers sync.WaitGroup
	for range count {
		workers.Go(func() { loop(ctx, store, handlers, interval) })
	}
	workers.Wait()
}

func loop(ctx context.Context, store Store, handlers map[string]Handler, interval time.Duration) {
	errorDelay := interval
	for ctx.Err() == nil {
		claimed, err := store.Claim(ctx)
		switch {
		case err == nil:
			errorDelay = interval
			// Not cancelled with ctx, so a job that has started can finish.
			work(context.WithoutCancel(ctx), store, handlers, claimed)
		case errors.Is(err, job.ErrNoneDue):
			errorDelay = interval
			wait(ctx, interval)
		case ctx.Err() == nil:
			slog.Error("claim failed", "error", err)
			wait(ctx, errorDelay)
			errorDelay = min(errorDelay*2, maxErrorDelay)
		}
	}
}

func work(ctx context.Context, store Store, handlers map[string]Handler, claimed job.Job) {
	log := slog.With("job_id", claimed.ID, "kind", claimed.Kind)
	status := job.Succeeded
	if err := handle(ctx, handlers, claimed); err != nil {
		log.Warn("job failed", "error", err)
		status = job.Dead
	}
	if err := store.Finish(ctx, claimed.ID, status); err != nil {
		log.Error("result not saved", "error", err)
		return
	}
	log.Info("job finished", "status", status)
}

func handle(ctx context.Context, handlers map[string]Handler, claimed job.Job) error {
	handler, ok := handlers[claimed.Kind]
	if !ok {
		return fmt.Errorf("no handler for kind %q", claimed.Kind)
	}
	return handler(ctx, claimed)
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
