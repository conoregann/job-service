// Package httpapi serves the HTTP API.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

const (
	readyTimeout   = 2 * time.Second
	requestTimeout = 5 * time.Second
	maxBody        = 64 << 10
	maxKeyLength   = 200
)

// Store is what the API needs from the database.
type Store interface {
	Ping(context.Context) error
	Submit(context.Context, job.Request) (job.Job, bool, error)
	Get(ctx context.Context, client, id string) (job.Job, error)
	List(ctx context.Context, client string, status job.Status) ([]job.Job, error)
	Requeue(ctx context.Context, client, id string) (job.Job, error)
}

type api struct {
	store Store
	keys  []Key
	kinds []string
}

// New returns the API's routes. Only the given kinds of job are accepted.
func New(store Store, keys []Key, kinds []string) http.Handler {
	a := api{store, keys, kinds}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", a.ready)
	mux.HandleFunc("POST /v1/jobs", a.withClient(a.submit))
	mux.HandleFunc("GET /v1/jobs", a.withClient(a.list))
	mux.HandleFunc("GET /v1/jobs/{id}", a.withClient(a.get))
	mux.HandleFunc("POST /v1/jobs/{id}/requeue", a.withClient(a.requeue))
	return mux
}

func (a api) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	if err := a.store.Ping(ctx); err != nil {
		slog.Warn("not ready", "error", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	io.WriteString(w, "ready\n")
}

// withClient checks the API key, and limits how long the request can take.
func (a api) withClient(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, ok := client(r, a.keys)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			fail(w, http.StatusUnauthorized, "unauthorized", "Send a valid API key.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		next(w, r.WithContext(ctx), name)
	}
}

func (a api) submit(w http.ResponseWriter, r *http.Request, client string) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > maxKeyLength {
		fail(w, http.StatusBadRequest, "invalid_key", "Send an Idempotency-Key of 1 to 200 characters.")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			fail(w, http.StatusRequestEntityTooLarge, "too_large", "The body must be 64 KB or smaller.")
			return
		}
		fail(w, http.StatusBadRequest, "invalid_body", "The body could not be read.")
		return
	}
	var input struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(body, &input); err != nil {
		fail(w, http.StatusBadRequest, "invalid_body", "The body must be a JSON object with a kind and a payload.")
		return
	}
	if !slices.Contains(a.kinds, input.Kind) {
		fail(w, http.StatusBadRequest, "unknown_kind", "This kind of job doesn't exist.")
		return
	}
	if len(input.Payload) == 0 || input.Payload[0] != '{' {
		fail(w, http.StatusBadRequest, "invalid_payload", "The payload must be a JSON object.")
		return
	}

	saved, created, err := a.store.Submit(r.Context(), job.Request{
		Client: client, Key: key, Kind: input.Kind, Payload: input.Payload,
	})
	switch {
	case errors.Is(err, job.ErrKeyConflict):
		fail(w, http.StatusConflict, "key_conflict", "This idempotency key was used for a different job.")
	case errors.Is(err, job.ErrTooMany):
		fail(w, http.StatusTooManyRequests, "too_many_jobs", "Too many unfinished jobs. Try again later.")
	case errors.Is(err, job.ErrInvalid):
		fail(w, http.StatusBadRequest, "invalid_payload", "The key or payload contains a value that can't be stored.")
	case err != nil:
		unavailable(w, err)
	case created:
		reply(w, http.StatusCreated, saved)
	default:
		reply(w, http.StatusOK, saved)
	}
}

func (a api) get(w http.ResponseWriter, r *http.Request, client string) {
	found, err := a.store.Get(r.Context(), client, r.PathValue("id"))
	switch {
	case errors.Is(err, job.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", "This job doesn't exist.")
	case err != nil:
		unavailable(w, err)
	default:
		reply(w, http.StatusOK, found)
	}
}

func (a api) list(w http.ResponseWriter, r *http.Request, client string) {
	status := job.Status(r.URL.Query().Get("status"))
	switch status {
	case "", job.Queued, job.Running, job.Succeeded, job.Dead:
	default:
		fail(w, http.StatusBadRequest, "invalid_status", "The status must be queued, running, succeeded or dead.")
		return
	}
	found, err := a.store.List(r.Context(), client, status)
	if err != nil {
		unavailable(w, err)
		return
	}
	reply(w, http.StatusOK, struct {
		Jobs []job.Job `json:"jobs"`
	}{found})
}

func (a api) requeue(w http.ResponseWriter, r *http.Request, client string) {
	requeued, err := a.store.Requeue(r.Context(), client, r.PathValue("id"))
	switch {
	case errors.Is(err, job.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", "This job doesn't exist.")
	case errors.Is(err, job.ErrNotDead):
		fail(w, http.StatusConflict, "not_dead", "Only dead jobs can be requeued.")
	case err != nil:
		unavailable(w, err)
	default:
		reply(w, http.StatusOK, requeued)
	}
}

func unavailable(w http.ResponseWriter, err error) {
	slog.Error("request failed", "error", err)
	fail(w, http.StatusServiceUnavailable, "unavailable", "Try again with the same request.")
}

func fail(w http.ResponseWriter, status int, code, message string) {
	type detail struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	reply(w, status, struct {
		Error detail `json:"error"`
	}{detail{code, message}})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
