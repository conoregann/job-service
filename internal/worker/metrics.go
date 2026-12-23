package worker

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/conoregann/job-service/internal/job"
)

var (
	attemptsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "job_attempts_total", Help: "Attempts that ended, by how.",
	}, []string{"kind", "outcome"})
	finishedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "jobs_finished_total", Help: "Jobs that succeeded or died.",
	}, []string{"kind", "status"})
	startDelay = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "job_start_delay_seconds", Help: "Time from when a job was due to when a worker took it.",
		Buckets: []float64{.1, .25, .5, 1, 2.5, 5, 10, 30, 60, 300},
	})
	handlerDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "job_handler_duration_seconds", Help: "Time spent in the handler.",
		Buckets: []float64{.1, .5, 1, 2.5, 5, 10, 30, 60, 120},
	}, []string{"kind"})
	workersBusy = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "workers_busy", Help: "Workers that hold a job.",
	})
	workersTotal = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "workers_total", Help: "Workers running.",
	})
)

// countAttempt records an attempt whose result is saved.
func countAttempt(kind, outcome string, status job.Status) {
	attemptsTotal.WithLabelValues(kind, outcome).Inc()
	if status == job.Succeeded || status == job.Dead {
		finishedTotal.WithLabelValues(kind, string(status)).Inc()
	}
}
