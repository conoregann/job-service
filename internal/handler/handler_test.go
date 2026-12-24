package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

var testJob = job.Job{ID: "id-1", Kind: "test", Payload: json.RawMessage(`{"n": 1}`), Attempts: 2}

func newCaller(t *testing.T, url string) *Caller {
	t.Helper()
	caller, err := New(fmt.Sprintf(`{"test": {"url": %q, "secret": "s"}}`, url))
	if err != nil {
		t.Fatal(err)
	}
	return caller
}

func TestReplies(t *testing.T) {
	tests := []struct {
		status     int
		retryAfter string
		failed     bool
		permanent  bool
		retryIn    time.Duration
	}{
		{200, "", false, false, 0},
		{204, "", false, false, 0},
		{302, "", true, true, 0},
		{400, "", true, true, 0},
		{422, "60", true, true, 0},
		{408, "", true, false, 0},
		{409, "", true, false, 0},
		{425, "", true, false, 0},
		{429, "60", true, false, time.Minute},
		{500, "", true, false, 0},
		{503, "999999999999", true, false, time.Hour},
		{503, "-5", true, false, 0},
		{503, "soon", true, false, 0},
		{503, "Fri, 31 Dec 2100 23:59:59 GMT", true, false, time.Hour},
		{503, "Fri, 31 Dec 1999 23:59:59 GMT", true, false, 0},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.status, " ", tt.retryAfter), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Location", "/elsewhere")
				w.Header().Set("Retry-After", tt.retryAfter)
				w.WriteHeader(tt.status)
			}))
			defer server.Close()
			got := newCaller(t, server.URL).Call(t.Context(), testJob)
			if got.HTTPStatus != tt.status || (got.Error != "") != tt.failed || got.Permanent != tt.permanent || got.RetryIn != tt.retryIn {
				t.Errorf("result = %+v, want %+v", got, tt)
			}
			if calls != 1 {
				t.Errorf("%d requests, want 1", calls)
			}
		})
	}
}

func TestNoReply(t *testing.T) {
	stopped := httptest.NewServer(nil)
	stopped.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // or the server doesn't notice when the client leaves
		<-r.Context().Done()
	}))
	defer slow.Close()
	dropped := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer dropped.Close()

	for url, want := range map[string]string{
		stopped.URL: "handler did not answer",
		dropped.URL: "handler did not answer",
		slow.URL:    "handler timed out",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		got := newCaller(t, url).Call(ctx, testJob)
		cancel()
		if got != (job.Result{Error: want}) {
			t.Errorf("result = %+v, want a temporary failure: %s", got, want)
		}
	}

	other := testJob
	other.Kind = "other"
	if got := newCaller(t, slow.URL).Call(t.Context(), other); got.Error == "" || got.Permanent {
		t.Errorf("unknown kind = %+v, want a temporary failure", got)
	}
}

func TestErrorTextIsCleaned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("bad\x00\xff\nthing" + strings.Repeat("é", 5000)))
	}))
	defer server.Close()
	got := newCaller(t, server.URL).Call(t.Context(), testJob).Error
	if !strings.HasPrefix(got, "handler returned 500: bad ? thingé") || len([]rune(got)) != maxError {
		t.Errorf("error has %d characters: %q", len([]rune(got)), got)
	}
}

// The expected value was made with a different tool, so handlers written in
// other languages can rely on it:
// printf '100.id-1.2.{}' | openssl dgst -sha256 -hmac s
func TestSignature(t *testing.T) {
	const want = "v1=9d7969a37dbf64bc3dff9d0a28a6676f61c890ee24af722e9dd792050cf67bb5"
	if got := Signature("s", "100", "id-1", "2", []byte("{}")); got != want {
		t.Errorf("signature = %s, want %s", got, want)
	}
}

func TestConfig(t *testing.T) {
	for _, bad := range []string{
		"", "{}", "my-secret", `{"a": "my-secret"}`,
		`{"a": {"url": "https://example.com"}}`,
		`{"a": {"secret": "my-secret"}}`,
		`{"a": {"url": "file:///etc/passwd", "secret": "my-secret"}}`,
		`{"a": {"url": "example.com", "secret": "my-secret"}}`,
	} {
		_, err := New(bad)
		if err == nil {
			t.Errorf("%s was accepted", bad)
		} else if strings.Contains(err.Error(), "my-secret") {
			t.Errorf("error repeats the secret: %v", err)
		}
	}
}

func TestConnectionsAreReused(t *testing.T) {
	const workers = 20
	var opened atomic.Int32
	var arrived sync.WaitGroup
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		// Every worker must have its own connection before any can finish.
		arrived.Done()
		arrived.Wait()
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	server.Start()
	defer server.Close()
	caller := newCaller(t, server.URL)
	for range 5 {
		arrived.Add(workers)
		var calls sync.WaitGroup
		for range workers {
			calls.Go(func() { caller.Call(t.Context(), testJob) })
		}
		calls.Wait()
	}
	if got := opened.Load(); got > workers+5 {
		t.Errorf("%d connections for %d workers", got, workers)
	}
}
