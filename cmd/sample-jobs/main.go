// Command sample-jobs submits one made-up job a minute, so that there is always
// something to see.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	interval       = time.Minute
	requestTimeout = 10 * time.Second
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	url, key := os.Getenv("JOB_SERVICE_URL"), os.Getenv("API_KEY")
	if url == "" || key == "" {
		slog.Error("JOB_SERVICE_URL and API_KEY must be set")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(time.Now().Truncate(interval).Add(interval))):
		}
		// A missed minute doesn't matter, so there are no retries.
		if err := submit(ctx, url, key, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("sample job not submitted", "error", err)
		}
	}
}

// submit sends the job for the current minute. The minute is its key, so
// restarting never sends the same job twice.
func submit(ctx context.Context, url, key string, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	minute := now.UTC().Truncate(interval)
	body := fmt.Sprintf(`{"kind": "demo.task", "payload": %s}`, payload(minute))
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/v1/jobs", strings.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Idempotency-Key", "sample:"+minute.Format(time.RFC3339))
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("service answered %s", resp.Status)
	}
	return nil
}

// payload chooses what the fake handler does. Every job succeeds in the end,
// because a dead one would set off an alert.
func payload(minute time.Time) string {
	switch minute.Minute() % 10 {
	case 3:
		return `{"fail_times": 1, "delay_ms": 300}`
	case 6:
		return `{"delay_ms": 8000}`
	case 9:
		return `{"fail_times": 2, "drop": true}`
	default:
		return `{"delay_ms": 400}`
	}
}
