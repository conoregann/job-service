// Command job-service runs the job service.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/conoregann/job-service/internal/httpapi"
	"github.com/conoregann/job-service/internal/job"
	"github.com/conoregann/job-service/internal/postgres"
	"github.com/conoregann/job-service/internal/worker"
)

const (
	startupTimeout  = 30 * time.Second
	shutdownTimeout = 10 * time.Second

	workerCount   = 10
	idleInterval  = 500 * time.Millisecond
	maxUnfinished = 10_000
)

// handlers holds the kinds of job the service accepts. demo.noop does nothing,
// and stands in until handlers are called over HTTP.
var handlers = map[string]worker.Handler{
	"demo.noop": func(context.Context, job.Job) error { return nil },
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	addr := os.Getenv("LISTEN_ADDR")
	if databaseURL == "" || addr == "" {
		return errors.New("DATABASE_URL and LISTEN_ADDR must be set")
	}
	keys, err := httpapi.ParseKeys(os.Getenv("API_KEYS"))
	if err != nil {
		return fmt.Errorf("read API_KEYS: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	pool, err := postgres.Open(startCtx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(startCtx, pool); err != nil {
		return err
	}

	jobs := postgres.NewJobs(pool, maxUnfinished)
	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		worker.Run(ctx, jobs, handlers, workerCount, idleInterval)
	}()
	// Runs before the pool closes, so that workers can save their results.
	defer func() {
		stop()
		<-workersDone
	}()

	server := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(jobs, keys, slices.Collect(maps.Keys(handlers))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("listening", "addr", addr)

	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	slog.Info("stopping")
	stopCtx, cancelStop := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelStop()
	if err := server.Shutdown(stopCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}
