package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/conoregann/job-service/internal/job"
)

var errDown = errors.New("connection refused")

type fakeStore struct {
	created bool
	err     error
	got     job.Request // what Submit received
	client  string      // what Get received
}

func (f *fakeStore) Ping(context.Context) error { return f.err }

func (f *fakeStore) Submit(_ context.Context, r job.Request) (job.Job, bool, error) {
	f.got = r
	return job.Job{ID: "id", Kind: r.Kind, Payload: r.Payload, Status: job.Queued}, f.created, f.err
}

func (f *fakeStore) Get(_ context.Context, client, id string) (job.Job, error) {
	f.client = client
	return job.Job{ID: id, Payload: json.RawMessage(`{"secret": 1}`)}, f.err
}

func (f *fakeStore) List(_ context.Context, client string, status job.Status) ([]job.Job, error) {
	f.client = client
	return []job.Job{{ID: "id", Status: status}}, f.err
}

func (f *fakeStore) Requeue(_ context.Context, client, id string) (job.Job, error) {
	f.client = client
	return job.Job{ID: id, Status: job.Queued}, f.err
}

func newAPI(store Store) http.Handler {
	keys := []Key{{"a", sha256.Sum256([]byte("key-a"))}, {"b", sha256.Sum256([]byte("key-b"))}}
	return New(store, keys, []string{"test"})
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Error struct{ Code string } }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	return body.Error.Code
}

func TestHealth(t *testing.T) {
	tests := []struct {
		name string
		path string
		err  error
		want int
	}{
		{"healthy", "/healthz", nil, http.StatusOK},
		{"healthy without a database", "/healthz", errDown, http.StatusOK},
		{"ready", "/readyz", nil, http.StatusOK},
		{"not ready without a database", "/readyz", errDown, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			newAPI(&fakeStore{err: tt.err}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}

func TestAuthentication(t *testing.T) {
	for header, want := range map[string]int{
		"":              http.StatusUnauthorized,
		"key-a":         http.StatusUnauthorized,
		"Bearer ":       http.StatusUnauthorized,
		"Bearer wrong":  http.StatusUnauthorized,
		"Bearer key-b":  http.StatusOK,
		"Bearer key-b ": http.StatusUnauthorized,
	} {
		store := &fakeStore{}
		r := httptest.NewRequest(http.MethodGet, "/v1/jobs/1", nil)
		r.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		newAPI(store).ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%q: status = %d, want %d", header, w.Code, want)
		}
		if want == http.StatusOK && store.client != "b" {
			t.Errorf("%q: client = %q, want b", header, store.client)
		}
	}
}

func TestSubmit(t *testing.T) {
	const good = `{"kind": "test", "payload": {"n": 1}}`
	tests := []struct {
		name  string
		key   string
		body  string
		store fakeStore
		want  int
		code  string
	}{
		{"new", "1", good, fakeStore{created: true}, 201, ""},
		{"repeat", "1", good, fakeStore{}, 200, ""},
		{"no key", "", good, fakeStore{}, 400, "invalid_key"},
		{"long key", strings.Repeat("k", 201), good, fakeStore{}, 400, "invalid_key"},
		{"not JSON", "1", `{`, fakeStore{}, 400, "invalid_body"},
		{"two values", "1", good + good, fakeStore{}, 400, "invalid_body"},
		{"unknown kind", "1", `{"kind": "x", "payload": {}}`, fakeStore{}, 400, "unknown_kind"},
		{"no payload", "1", `{"kind": "test"}`, fakeStore{}, 400, "invalid_payload"},
		{"list payload", "1", `{"kind": "test", "payload": []}`, fakeStore{}, 400, "invalid_payload"},
		{"too large", "1", `{"kind": "` + strings.Repeat("x", maxBody) + `"}`, fakeStore{}, 413, "too_large"},
		{"conflict", "1", good, fakeStore{err: job.ErrKeyConflict}, 409, "key_conflict"},
		{"at the limit", "1", good, fakeStore{err: job.ErrTooMany}, 429, "too_many_jobs"},
		{"can't be stored", "1", good, fakeStore{err: job.ErrInvalid}, 400, "invalid_payload"},
		{"database down", "1", good, fakeStore{err: errDown}, 503, "unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/v1/jobs", strings.NewReader(tt.body))
			r.Header.Set("Authorization", "Bearer key-a")
			r.Header.Set("Idempotency-Key", tt.key)
			w := httptest.NewRecorder()
			newAPI(&tt.store).ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d. Body: %s", w.Code, tt.want, w.Body)
			}
			if tt.code != "" {
				if got := errorCode(t, w); got != tt.code {
					t.Errorf("code = %q, want %q", got, tt.code)
				}
				return
			}
			got := tt.store.got
			if got.Client != "a" || got.Key != "1" || got.Kind != "test" || string(got.Payload) != `{"n": 1}` {
				t.Errorf("stored %+v", got)
			}
			if strings.Contains(w.Body.String(), "payload") {
				t.Errorf("reply contains the payload: %s", w.Body)
			}
		})
	}
}

func TestGetErrors(t *testing.T) {
	for err, want := range map[error]int{job.ErrNotFound: 404, errDown: 503} {
		r := httptest.NewRequest(http.MethodGet, "/v1/jobs/1", nil)
		r.Header.Set("Authorization", "Bearer key-a")
		w := httptest.NewRecorder()
		newAPI(&fakeStore{err: err}).ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%v: status = %d, want %d", err, w.Code, want)
		}
	}
}

func TestListAndRequeue(t *testing.T) {
	tests := []struct {
		name, method, path string
		err                error
		want               int
		body               string // part of the reply
	}{
		{"list", "GET", "/v1/jobs?status=dead", nil, 200, `{"jobs":[{"id":"id"`},
		{"list all", "GET", "/v1/jobs", nil, 200, `{"jobs":[`},
		{"list unknown status", "GET", "/v1/jobs?status=x", nil, 400, "invalid_status"},
		{"list, database down", "GET", "/v1/jobs", errDown, 503, "unavailable"},
		{"requeue", "POST", "/v1/jobs/1/requeue", nil, 200, `"status":"queued"`},
		{"requeue missing job", "POST", "/v1/jobs/1/requeue", job.ErrNotFound, 404, "not_found"},
		{"requeue live job", "POST", "/v1/jobs/1/requeue", job.ErrNotDead, 409, "not_dead"},
		{"requeue, database down", "POST", "/v1/jobs/1/requeue", errDown, 503, "unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{err: tt.err}
			r := httptest.NewRequest(tt.method, tt.path, nil)
			w := httptest.NewRecorder()
			newAPI(store).ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Errorf("without a key: status = %d, want 401", w.Code)
			}
			r.Header.Set("Authorization", "Bearer key-b")
			w = httptest.NewRecorder()
			newAPI(store).ServeHTTP(w, r)
			if w.Code != tt.want || !strings.Contains(w.Body.String(), tt.body) {
				t.Errorf("reply = %d %s, want %d with %s", w.Code, w.Body, tt.want, tt.body)
			}
			if tt.want == http.StatusOK && store.client != "b" {
				t.Errorf("client = %q, want b", store.client)
			}
		})
	}
}

func TestParseKeys(t *testing.T) {
	hash := strings.Repeat("ab", sha256.Size)
	keys, err := ParseKeys("a:" + hash + ", a:" + hash)
	if err != nil || len(keys) != 2 || keys[1].Client != "a" {
		t.Errorf("keys = %v, error = %v", keys, err)
	}
	for _, bad := range []string{"", "a", ":" + hash, "a:my-secret-key", "a:abcd", "a:" + hash + ","} {
		_, err := ParseKeys(bad)
		if err == nil {
			t.Errorf("%q was accepted", bad)
		} else if strings.Contains(err.Error(), "my-secret-key") {
			t.Errorf("error repeats the key: %v", err)
		}
	}
}

// An ID in a label would create a new series for every job.
func TestMetricsHaveNoIDs(t *testing.T) {
	api := newAPI(&fakeStore{created: true})
	for _, path := range []string{"/v1/jobs/secret-id", "/unknown/secret-id"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer key-a")
		api.ServeHTTP(httptest.NewRecorder(), r)
	}
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if strings.Contains(label.GetValue(), "secret-id") {
					t.Errorf("%s has the label %s=%q", family.GetName(), label.GetName(), label.GetValue())
				}
				if label.GetName() == "route" {
					routes[label.GetValue()] = true
				}
			}
		}
	}
	if !routes["GET /v1/jobs/{id}"] {
		t.Errorf("routes = %v, want GET /v1/jobs/{id}", routes)
	}
}

// slowStore answers only when it is told to, like a database that is struggling.
type slowStore struct {
	fakeStore
	waiting chan struct{}
	answer  chan struct{}
}

func (s *slowStore) Get(context.Context, string, string) (job.Job, error) {
	s.waiting <- struct{}{}
	<-s.answer
	return job.Job{}, nil
}

func TestFloodIsRefused(t *testing.T) {
	store := &slowStore{waiting: make(chan struct{}), answer: make(chan struct{})}
	api := newAPI(store)
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer key-a")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	var running sync.WaitGroup
	for range maxInProgress {
		running.Go(func() {
			if w := get("/v1/jobs/1"); w.Code != http.StatusOK {
				t.Errorf("status = %d for a request within the limit", w.Code)
			}
		})
		<-store.waiting
	}

	w := get("/v1/jobs")
	if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "overloaded" || w.Header().Get("Retry-After") == "" {
		t.Errorf("status = %d, body %s, headers %v", w.Code, w.Body, w.Header())
	}
	if w := get("/readyz"); w.Code != http.StatusOK {
		t.Errorf("health check = %d during a flood", w.Code)
	}

	close(store.answer)
	running.Wait()
	if w := get("/v1/jobs"); w.Code != http.StatusOK {
		t.Errorf("status = %d after the flood", w.Code)
	}
}
