// Command fake-handler runs a handler that fails on request, for local use.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/conoregann/job-service/internal/fakehandler"
)

func main() {
	addr, secret := os.Getenv("HANDLER_ADDR"), os.Getenv("HANDLER_SECRET")
	if addr == "" || secret == "" {
		slog.Error("HANDLER_ADDR and HANDLER_SECRET must be set")
		os.Exit(1)
	}
	server := &http.Server{Addr: addr, Handler: fakehandler.New(secret), ReadTimeout: 10 * time.Second}
	slog.Info("listening", "addr", addr)
	slog.Error("stopped", "error", server.ListenAndServe())
	os.Exit(1)
}
