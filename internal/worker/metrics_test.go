package worker

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/conoregann/job-service/internal/job"
)

func TestAttemptMetrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{
			finished: map[string]job.Result{},
			statuses: map[string]job.Status{"good": job.Succeeded, "bad": job.Queued, "last": job.Dead},
			claims: []any{
				job.Job{ID: "good", Kind: "metrics", RunAt: time.Now(), Attempts: 1},
				job.Job{ID: "bad", Kind: "metrics", RunAt: time.Now(), Attempts: 1},
				job.Job{ID: "last", Kind: "metrics", RunAt: time.Now(), Attempts: 8},
			},
			expired: []job.Job{
				{Kind: "metrics", Status: job.Queued}, {Kind: "metrics", Status: job.Dead},
			},
		}
		handle := func(_ context.Context, claimed job.Job) job.Result {
			if claimed.ID == "good" {
				return job.Result{HTTPStatus: 200}
			}
			return job.Result{HTTPStatus: 503, Error: "no"}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		Run(ctx, store, handle, 1, 100*time.Millisecond)

		for outcome, want := range map[string]float64{"succeeded": 1, "failed": 2, "expired": 2, "released": 0} {
			if got := testutil.ToFloat64(attemptsTotal.WithLabelValues("metrics", outcome)); got != want {
				t.Errorf("%s attempts = %v, want %v", outcome, got, want)
			}
		}
		for status, want := range map[string]float64{"succeeded": 1, "dead": 2, "queued": 0} {
			if got := testutil.ToFloat64(finishedTotal.WithLabelValues("metrics", status)); got != want {
				t.Errorf("%s jobs = %v, want %v", status, got, want)
			}
		}
		if got := testutil.ToFloat64(workersBusy); got != 0 {
			t.Errorf("%v workers busy after stopping", got)
		}
	})
}
