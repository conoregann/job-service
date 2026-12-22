// Package httpapi serves the HTTP API.
package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"
)

const readyTimeout = 2 * time.Second

// Database is what the API needs from the database.
type Database interface {
	Ping(context.Context) error
}

// New returns the API's routes.
func New(db Database) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			slog.Warn("not ready", "error", err)
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ready\n")
	})
	return mux
}
