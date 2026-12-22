package postgres

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/conoregann/job-service/internal/job"
)

const metricsTimeout = 5 * time.Second

var (
	currentDesc = prometheus.NewDesc("jobs_current", "Jobs that haven't succeeded.", []string{"status"}, nil)
	overdueDesc = prometheus.NewDesc("jobs_overdue_oldest_seconds", "How long the oldest due job has waited.", nil, nil)
)

// Describe is part of prometheus.Collector.
func (j *Jobs) Describe(ch chan<- *prometheus.Desc) {
	ch <- currentDesc
	ch <- overdueDesc
}

// Collect reads the queue each time metrics are requested. If the database
// doesn't answer, these metrics are missing instead of wrong.
func (j *Jobs) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), metricsTimeout)
	defer cancel()
	var queued, running, dead, overdue float64
	err := j.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE status = 'queued'),
			count(*) FILTER (WHERE status = 'running'),
			count(*) FILTER (WHERE status = 'dead'),
			coalesce(extract(epoch FROM now() - min(run_at) FILTER (WHERE status = 'queued' AND run_at <= now())), 0)::float8
		FROM jobs WHERE status <> 'succeeded'`).Scan(&queued, &running, &dead, &overdue)
	if err != nil {
		slog.Warn("queue metrics not read", "error", err)
		return
	}
	for status, count := range map[job.Status]float64{job.Queued: queued, job.Running: running, job.Dead: dead} {
		ch <- prometheus.MustNewConstMetric(currentDesc, prometheus.GaugeValue, count, string(status))
	}
	ch <- prometheus.MustNewConstMetric(overdueDesc, prometheus.GaugeValue, overdue)
}
