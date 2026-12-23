package adminpage

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/conoregann/job-service/internal/job"
	"github.com/conoregann/job-service/internal/postgres"
	"github.com/conoregann/job-service/internal/postgrestest"
)

const password = "correct-password"

// site is the pages in front of a real database.
type site struct {
	http.Handler
	t    *testing.T
	pool *pgxpool.Pool
}

func newSite(t *testing.T) site {
	t.Helper()
	pool := postgrestest.New(t)
	if err := postgres.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(password))
	return site{New(postgres.NewJobs(pool, 100), hash[:], []string{"demo.task", "private.kind"}), t, pool}
}

// add saves a job with one failed attempt, and returns its ID.
func (s site) add(client, kind, status, text string) string {
	s.t.Helper()
	var id string
	err := s.pool.QueryRow(s.t.Context(), `
		WITH added AS (
			INSERT INTO jobs (client, idempotency_key, kind, payload, status, attempts, last_error, finished_at)
			VALUES ($1, gen_random_uuid()::text, $2, jsonb_build_object('note', $4::text), $3::text, 1, $4,
				CASE WHEN $3 IN ('succeeded', 'dead') THEN now() END)
			RETURNING id
		)
		INSERT INTO job_attempts (job_id, number, due_at, finished_at, outcome, http_status, error)
		SELECT id, 1, now(), now(), 'failed', 503, $4 FROM added RETURNING job_id::text`,
		client, kind, status, text).Scan(&id)
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s site) send(method, path, session string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	if session != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func (s site) get(path, session string) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.send(http.MethodGet, path, session, nil)
}

func (s site) logIn() string {
	s.t.Helper()
	w := s.send(http.MethodPost, "/login", "", url.Values{"password": {password}})
	if w.Code != http.StatusSeeOther {
		s.t.Fatalf("login = %d", w.Code)
	}
	return w.Result().Cookies()[0].Value
}

// Visitors must not learn anything about a real job, not even that it exists.
func TestVisitorsSeeSamplesOnly(t *testing.T) {
	s := newSite(t)
	sample := s.add(job.SamplesClient, "demo.task", "dead", "sample text")
	private := s.add("private-client", "private.kind", "dead", "private text")
	s.add("private-client", "private.kind", "succeeded", "private text")

	paths := []string{
		"/", "/jobs", "/jobs?status=dead", "/jobs?status=succeeded", "/jobs?kind=private.kind",
		"/jobs?before=ffffffff-ffff-ffff-ffff-ffffffffffff", "/jobs/" + sample, "/jobs/" + private, "/login", "/nowhere",
	}
	for _, session := range []string{"", "made-up-session"} {
		for _, path := range paths {
			body := s.get(path, session).Body.String()
			// The kind that a visitor typed in the address may be shown back.
			if path == "/jobs?kind=private.kind" {
				body = strings.ReplaceAll(body, "kind=private.kind", "")
			}
			for _, secret := range []string{"private-client", "private.kind", "private text"} {
				if strings.Contains(body, secret) {
					t.Errorf("%s shows a visitor %q", path, secret)
				}
			}
		}
		if body := s.get("/", session).Body.String(); !strings.Contains(body, "1 job needs a person") || !strings.Contains(body, `aria-label="Succeeded: 0"`) {
			t.Error("the overview counts jobs that aren't samples")
		}
		if w := s.get("/jobs/"+sample, session); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "/retry") {
			t.Errorf("sample job = %d, or it offers to retry", w.Code)
		}
	}
	missing := s.get("/jobs/00000000-0000-7000-8000-000000000000", "")
	hidden := s.get("/jobs/"+private, "")
	if hidden.Code != http.StatusNotFound || missing.Code != http.StatusNotFound {
		t.Errorf("hidden job = %d, missing job = %d, want 404", hidden.Code, missing.Code)
	}
	if w := s.send(http.MethodPost, "/jobs/"+sample+"/retry", "", nil); w.Code != http.StatusForbidden {
		t.Errorf("a visitor's retry = %d, want 403", w.Code)
	}
}

func TestOperatorRetries(t *testing.T) {
	s := newSite(t)
	id := s.add("private-client", "private.kind", "dead", "private text")
	session := s.logIn()

	if body := s.get("/jobs", session).Body.String(); !strings.Contains(body, "private-client") {
		t.Error("the operator doesn't see every client's jobs")
	}
	if body := s.get("/jobs/"+id, session).Body.String(); !strings.Contains(body, "/retry") || !strings.Contains(body, "private text") {
		t.Error("the operator can't see or retry the dead job")
	}
	retry := "/jobs/" + id + "/retry"
	if w := s.send(http.MethodPost, retry, session, nil, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("retry from another site = %d, want 403", w.Code)
	}
	if w := s.send(http.MethodPost, retry, session, nil, "Sec-Fetch-Site", "same-origin"); w.Code != http.StatusSeeOther {
		t.Errorf("retry = %d, want 303", w.Code)
	}
	if w := s.send(http.MethodPost, retry, session, nil); w.Code != http.StatusConflict {
		t.Errorf("second retry = %d, want 409", w.Code)
	}
	if body := s.get("/jobs/"+id, session).Body.String(); !strings.Contains(body, "Waiting") || !strings.Contains(body, "1 of 9") {
		t.Error("the retried job isn't waiting with 8 more attempts")
	}

	// Logging out ends the session itself, and not only the cookie.
	s.send(http.MethodPost, "/logout", session, nil)
	if w := s.get("/jobs/"+id, session); w.Code != http.StatusNotFound {
		t.Errorf("private job after logging out = %d, want 404", w.Code)
	}
}

func TestLogin(t *testing.T) {
	s := newSite(t)
	try := func(password, address string) *httptest.ResponseRecorder {
		return s.send(http.MethodPost, "/login", "", url.Values{"password": {password}}, "CF-Connecting-IP", address)
	}
	for range maxFailures {
		if w := try("wrong", "1.1.1.1"); w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
			t.Fatalf("wrong password = %d with %d cookies", w.Code, len(w.Result().Cookies()))
		}
	}
	if w := try(password, "1.1.1.1"); w.Code != http.StatusTooManyRequests {
		t.Errorf("after %d failures = %d, want 429", maxFailures, w.Code)
	}
	w := try(password, "2.2.2.2")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("another address = %d, want 303", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v", cookie)
	}
}

func TestSessionsAndFailuresExpire(t *testing.T) {
	hash := sha256.Sum256([]byte(password))
	s := &sessions{password: hash[:], expiry: map[[sha256.Size]byte]time.Time{}}
	now := time.Now()
	for range maxFailures {
		s.logIn("wrong", "a", now)
	}
	if _, _, limited := s.logIn(password, "a", now.Add(failureWindow-time.Second)); !limited {
		t.Error("the limit ended early")
	}
	token, ok, _ := s.logIn(password, "a", now.Add(failureWindow))
	if !ok {
		t.Fatal("the limit didn't end")
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	end := now.Add(failureWindow + sessionLength)
	if !s.valid(r, end.Add(-time.Second)) || s.valid(r, end) {
		t.Errorf("the session doesn't last exactly %v", sessionLength)
	}

	nobody := &sessions{expiry: map[[sha256.Size]byte]time.Time{}}
	for _, guess := range []string{"", password} {
		if _, ok, _ := nobody.logIn(guess, "a", now); ok {
			t.Errorf("%q logged in although no password is set", guess)
		}
	}
}

// Caches keep the stylesheet, so its address must change when it does.
func TestStylesheetAddress(t *testing.T) {
	s := newSite(t)
	if !regexp.MustCompile(`^/style\.css\?v=[0-9a-f]{8}$`).MatchString(styleURL) {
		t.Errorf("address = %q, want it to end with a hash", styleURL)
	}
	if !strings.Contains(s.get("/login", "").Body.String(), `href="`+styleURL+`"`) {
		t.Error("the page doesn't link to the current stylesheet")
	}
	if w := s.get(styleURL, ""); w.Code != http.StatusOK || w.Body.String() != string(style) {
		t.Errorf("stylesheet = %d with %d bytes", w.Code, w.Body.Len())
	}
}

func TestTextIsEscaped(t *testing.T) {
	s := newSite(t)
	const attack = `<script>alert(1)</script>`
	id := s.add(job.SamplesClient, attack, "dead", attack)
	for _, path := range []string{"/jobs", "/jobs/" + id, "/jobs?kind=" + url.QueryEscape(attack), "/jobs?status=" + url.QueryEscape(attack)} {
		w := s.get(path, "")
		if strings.Contains(w.Body.String(), "<script") {
			t.Errorf("%s contains a script", path)
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'none'") || strings.Contains(w.Body.String(), "style=") {
			t.Errorf("%s has the policy %q", path, csp)
		}
	}
}

func TestPagesOfJobs(t *testing.T) {
	s := newSite(t)
	for i := range pageSize + 1 {
		s.add(job.SamplesClient, fmt.Sprintf("kind-%02d", i), "succeeded", "x")
	}
	first := s.get("/jobs?status=succeeded", "").Body.String()
	if !strings.Contains(first, ">kind-50<") || strings.Contains(first, ">kind-00<") {
		t.Error("the first page doesn't hold the newest 50 jobs")
	}
	_, rest, found := strings.Cut(first, `href="/jobs?before=`)
	if !found {
		t.Fatal("no link to older jobs")
	}
	query, _, _ := strings.Cut(rest, `"`)
	second := s.get("/jobs?before="+strings.ReplaceAll(query, "&amp;", "&"), "").Body.String()
	if !strings.Contains(second, ">kind-00<") || strings.Contains(second, ">kind-01<") || strings.Contains(second, "Older jobs") {
		t.Error("the second page doesn't hold only the oldest job")
	}
}

// Without a database, zeros would look like good news.
func TestDatabaseDown(t *testing.T) {
	s := newSite(t)
	s.pool.Close()
	for _, path := range []string{"/", "/jobs", "/jobs/00000000-0000-7000-8000-000000000000"} {
		w := s.get(path, "")
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "Job data is unavailable right now") {
			t.Errorf("%s = %d", path, w.Code)
		}
	}
}

func TestEmptyStates(t *testing.T) {
	s := newSite(t)
	for path, want := range map[string]string{
		"/":                  "No jobs yet",
		"/jobs":              "Submit the first one",
		"/jobs?status=dead":  "No jobs need a person",
		"/jobs/not-an-id":    "This job doesn&#39;t exist or has been deleted",
		"/jobs?before=wrong": "See all jobs",
	} {
		if body := s.get(path, "").Body.String(); !strings.Contains(body, want) && !strings.Contains(body, strings.ReplaceAll(want, "&#39;", "'")) {
			t.Errorf("%s doesn't say %q", path, want)
		}
	}
}

func TestVerdict(t *testing.T) {
	for want, o := range map[string]job.Overview{
		"No jobs yet":           {},
		"Everything is running": {Counts: job.Counts{Succeeded: 5, Overdue: 30 * time.Second}},
		"Jobs are running late": {Counts: job.Counts{Queued: 5, Overdue: 2 * time.Minute}},
		"1 job needs a person":  {Counts: job.Counts{Dead: 1, Overdue: 2 * time.Minute}},
		"12 jobs need a person": {Counts: job.Counts{Dead: 12}},
	} {
		if got := verdict(o).Heading; got != want {
			t.Errorf("verdict(%+v) = %q, want %q", o, got, want)
		}
	}
}
