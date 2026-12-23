package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/conoregann/job-service/internal/fakehandler"
)

func TestSubmit(t *testing.T) {
	var keys []string
	status := http.StatusCreated
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/jobs" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("got %s %s with %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.WriteHeader(status)
	}))
	defer server.Close()

	start := time.Date(2026, 12, 23, 9, 30, 5, 0, time.UTC)
	for _, now := range []time.Time{start, start.Add(50 * time.Second), start.Add(time.Minute)} {
		if err := submit(t.Context(), server.URL, "secret", now); err != nil {
			t.Fatal(err)
		}
	}
	if keys[0] != keys[1] {
		t.Errorf("the same minute gave two keys: %q and %q", keys[0], keys[1])
	}
	if keys[1] == keys[2] {
		t.Errorf("two minutes gave the same key: %q", keys[1])
	}

	status = http.StatusUnauthorized
	if err := submit(t.Context(), server.URL, "secret", start); err == nil {
		t.Error("a refused job gave no error")
	}
}

// A sample that ends dead, or many that fail at first, would set off an alert.
func TestSamplesDoNotSetOffAlerts(t *testing.T) {
	failures := 0
	for minute := range 60 {
		var got fakehandler.Behaviour
		if err := json.Unmarshal([]byte(payload(time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC))), &got); err != nil {
			t.Fatal(err)
		}
		if got.FailTimes > 2 || got.Status != 0 {
			t.Errorf("minute %d could end dead: %+v", minute, got)
		}
		failures += got.FailTimes
	}
	if failures*3 > 60 {
		t.Errorf("%d failures for 60 jobs is too close to the alert's limit of half", failures)
	}
}
