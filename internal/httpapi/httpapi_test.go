package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeDatabase struct{ err error }

func (f fakeDatabase) Ping(context.Context) error { return f.err }

func TestHealth(t *testing.T) {
	down := errors.New("connection refused")
	tests := []struct {
		name string
		path string
		err  error
		want int
	}{
		{"healthy", "/healthz", nil, http.StatusOK},
		{"healthy without a database", "/healthz", down, http.StatusOK},
		{"ready", "/readyz", nil, http.StatusOK},
		{"not ready without a database", "/readyz", down, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			New(fakeDatabase{tt.err}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}
