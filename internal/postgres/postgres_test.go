package postgres

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/conoregann/job-service/internal/postgrestest"
)

func TestMigrateTogether(t *testing.T) {
	pool := postgrestest.New(t)
	const programs = 4
	start := make(chan struct{})
	results := make(chan error, programs)
	for range programs {
		go func() {
			<-start
			results <- Migrate(t.Context(), pool)
		}()
	}
	close(start)
	for range programs {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}

	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM schema_migrations").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(files) {
		t.Errorf("applied %d migrations, want %d", applied, len(files))
	}
}

func TestJobRules(t *testing.T) {
	pool := postgrestest.New(t)
	if err := Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO jobs (client, kind, payload, idempotency_key, status, finished_at,
			lease_token, lease_expires_at, attempts)
		VALUES ($1, 'test', $2::text::jsonb, $3, $4, CASE WHEN $5 THEN now() END,
			CASE WHEN $6 THEN gen_random_uuid() END, CASE WHEN $6 THEN now() END, $7)`

	tests := []struct {
		name       string
		client     string
		payload    string
		key        string
		status     string
		finished   bool
		claimed    bool
		attempts   int
		constraint string // empty if the job is allowed
	}{
		{"new job", "a", `{}`, "1", "queued", false, false, 0, ""},
		{"same key", "a", `{}`, "1", "queued", false, false, 0, "jobs_key_unique"},
		{"same key, other client", "b", `{}`, "1", "queued", false, false, 0, ""},
		{"finished job", "a", `{}`, "2", "succeeded", true, false, 0, ""},
		{"finished without a time", "a", `{}`, "3", "dead", false, false, 0, "jobs_finished_at_matches"},
		{"unfinished with a time", "a", `{}`, "4", "running", true, true, 0, "jobs_finished_at_matches"},
		{"unknown status", "a", `{}`, "5", "paused", false, false, 0, "jobs_status_known"},
		{"payload is not an object", "a", `[]`, "6", "queued", false, false, 0, "jobs_payload_object"},
		{"running job", "a", `{}`, "7", "running", false, true, 1, ""},
		{"running without a claim", "a", `{}`, "8", "running", false, false, 1, "jobs_claim_matches"},
		{"claim without running", "a", `{}`, "9", "queued", false, true, 1, "jobs_claim_matches"},
		{"too many attempts", "a", `{}`, "10", "queued", false, false, 9, "jobs_attempts_limited"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(t.Context(), insert, tt.client, tt.payload, tt.key, tt.status, tt.finished, tt.claimed, tt.attempts)
			var broken string
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
				broken = pgErr.ConstraintName
			}
			if broken != tt.constraint || (tt.constraint == "" && err != nil) {
				t.Errorf("constraint = %q, want %q (error: %v)", broken, tt.constraint, err)
			}
		})
	}
}
