// Package job defines a job and the errors shared by the code that handles it.
package job

import (
	"encoding/json"
	"errors"
	"time"
)

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Dead      Status = "dead"
)

// Job is one piece of work. The payload is left out of API replies because
// clients already have it and it may be sensitive.
type Job struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Payload     json.RawMessage `json:"-"`
	Status      Status          `json:"status"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	RunAt       time.Time       `json:"run_at"`
	CreatedAt   time.Time       `json:"created_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
	LastError   *string         `json:"last_error"`

	// LeaseToken proves who holds a running job. It is empty otherwise.
	LeaseToken string `json:"-"`
}

// Request is a client's request to run a job.
type Request struct {
	Client  string
	Key     string
	Kind    string
	Payload json.RawMessage
}

// Result is how one attempt at a job ended.
type Result struct {
	Error      string // short reason for a failure, or empty if the job succeeded
	HTTPStatus int    // what the handler returned, or 0 if it didn't answer
	Permanent  bool   // trying again wouldn't help
	Released   bool   // the service stopped before the handler answered
	RetryIn    time.Duration
}

// SamplesClient is the client whose jobs are made up, and so are public.
const SamplesClient = "samples"

// Detail is a job as the admin page shows it.
type Detail struct {
	Job
	Client  string
	History []Attempt // left out of lists
}

// Attempt is one try at a job. FinishedAt is nil while it runs.
type Attempt struct {
	Number     int
	DueAt      time.Time
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    string
	HTTPStatus int
	Error      string
}

// Filter chooses jobs for a list.
type Filter struct {
	Status Status
	Kind   string
	Before string // a job ID
}

// Counts sums up all jobs as they are now.
type Counts struct {
	Queued, Running, Succeeded, Dead int
	Overdue                          time.Duration // of the job that has waited longest
	Submitted                        int           // in the last 24 hours
}

// Overview adds the attempts started in the last 24 hours.
type Overview struct {
	Counts
	Started, StartedOnTime int
	Moves                  Moves
}

// Moves counts attempts by where they sent their job. ByHand counts attempts
// that started because the operator retried a dead job.
type Moves struct {
	Succeeded, Retried, Lost, GaveUp, ByHand int
}

var (
	ErrNotFound    = errors.New("job not found")
	ErrKeyConflict = errors.New("idempotency key was used for a different job")
	ErrTooMany     = errors.New("client has too many unfinished jobs")
	ErrInvalid     = errors.New("job can't be stored")
	ErrNoneDue     = errors.New("no job is due")
	ErrClaimLost   = errors.New("job is no longer held by this claim")
	ErrNotDead     = errors.New("job is not dead")
)
