// Package adminpage serves the pages that show jobs to people. Visitors see
// sample jobs only. The operator logs in to see everything and to retry.
package adminpage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

const (
	queryTimeout = 5 * time.Second
	pageSize     = 50
	latestJobs   = 8
	maxForm      = 4 << 10
)

// Store is what the pages need from the database. Unless all is true, it
// returns sample jobs only.
type Store interface {
	Overview(ctx context.Context, all bool) (job.Overview, error)
	Counts(ctx context.Context, all bool) (job.Counts, error)
	Browse(ctx context.Context, all bool, f job.Filter, limit int) ([]job.Detail, error)
	Recent(ctx context.Context, all bool, limit int) ([]job.Detail, error)
	Detail(ctx context.Context, all bool, id string) (job.Detail, error)
	Requeue(ctx context.Context, client, id string) (job.Job, error)
}

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed style.css
var style []byte

// styleURL changes with the stylesheet. Cloudflare and browsers keep it for
// hours, so new pages would otherwise be shown with old styles.
var styleURL = fmt.Sprintf("/style.css?v=%.4x", sha256.Sum256(style))

//go:embed fonts/ibm-plex-mono.ttf
var font []byte

var pages = func() map[string]*template.Template {
	base := template.Must(template.New("").Funcs(functions).ParseFS(templateFiles, "templates/layout.html"))
	parsed := map[string]*template.Template{}
	for _, name := range []string{"overview", "jobs", "job", "login", "message"} {
		parsed[name] = template.Must(template.Must(base.Clone()).ParseFS(templateFiles, "templates/"+name+".html"))
	}
	return parsed
}()

type admin struct {
	store    Store
	sessions *sessions
	kinds    []string
}

// page is what every template gets.
type page struct {
	Name     string // of the template
	Title    string
	Operator bool
	Now      time.Time
	Data     any
}

// New returns the pages. Only the operator sees the list of kinds.
func New(store Store, password []byte, kinds []string) http.Handler {
	a := &admin{store, &sessions{password: password, expiry: map[[sha256.Size]byte]time.Time{}}, kinds}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.overview)
	mux.HandleFunc("GET /jobs", a.list)
	mux.HandleFunc("GET /jobs/{id}", a.detail)
	mux.HandleFunc("POST /jobs/{id}/retry", a.retry)
	mux.HandleFunc("GET /login", a.loginForm)
	mux.HandleFunc("POST /login", a.logIn)
	mux.HandleFunc("POST /logout", a.logOut)
	mux.HandleFunc("GET /style.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=300")
		w.Write(style)
	})
	mux.HandleFunc("GET /ibm-plex-mono.ttf", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "font/ttf")
		w.Header().Set("Cache-Control", "max-age=2592000")
		w.Write(font)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		a.message(w, r, http.StatusNotFound, "This page doesn't exist", "Check the address, or start from the overview.")
	})
	// Refuses forms sent from other sites.
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
		defer cancel()
		protected.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *admin) operator(r *http.Request) bool { return a.sessions.valid(r, time.Now()) }

type overview struct {
	job.Overview
	Latest timeline
}

func (a *admin) overview(w http.ResponseWriter, r *http.Request) {
	found, err := a.store.Overview(r.Context(), a.operator(r))
	if err != nil {
		a.unavailable(w, r, err)
		return
	}
	latest, err := a.store.Recent(r.Context(), a.operator(r), latestJobs)
	if err != nil {
		a.unavailable(w, r, err)
		return
	}
	a.render(w, r, http.StatusOK, "overview", "Overview", overview{found, newTimeline(latest, time.Now())})
}

type list struct {
	Days     []jobsOfDay
	Filter   job.Filter
	Statuses []tab
	Kinds    []tab
	Older    string // address of the next page, if there is one
}

// jobsOfDay saves repeating the date on every row.
type jobsOfDay struct {
	Day  string
	Jobs []job.Detail
}

// tab is a filter that can be chosen.
type tab struct {
	Name, URL string
	Count     string
	Current   bool
}

func statusTabs(o job.Counts, f job.Filter) []tab {
	tabs := []tab{{"All", jobsURL("", f.Kind, ""), number(o.Queued + o.Running + o.Succeeded + o.Dead), f.Status == ""}}
	for _, s := range []struct {
		status job.Status
		count  int
	}{{job.Queued, o.Queued}, {job.Running, o.Running}, {job.Succeeded, o.Succeeded}, {job.Dead, o.Dead}} {
		tabs = append(tabs, tab{statusWord(s.status), jobsURL(s.status, f.Kind, ""), number(s.count), f.Status == s.status})
	}
	if f.Kind != "" { // the counts are of every kind
		for i := range tabs {
			tabs[i].Count = ""
		}
	}
	return tabs
}

func kindTabs(kinds []string, f job.Filter) []tab {
	tabs := []tab{{"Any kind", jobsURL(f.Status, "", ""), "", f.Kind == ""}}
	for _, kind := range kinds {
		tabs = append(tabs, tab{kind, jobsURL(f.Status, kind, ""), "", f.Kind == kind})
	}
	return tabs
}

func (a *admin) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := job.Filter{Status: job.Status(query.Get("status")), Kind: query.Get("kind"), Before: query.Get("before")}
	counts, err := a.store.Counts(r.Context(), a.operator(r))
	if err != nil {
		a.unavailable(w, r, err)
		return
	}
	data := list{Filter: filter, Statuses: statusTabs(counts, filter)}
	if a.operator(r) {
		data.Kinds = kindTabs(a.kinds, filter)
	}
	// One more than a page, to know whether there is another.
	found, err := a.store.Browse(r.Context(), a.operator(r), filter, pageSize+1)
	if err != nil {
		a.unavailable(w, r, err)
		return
	}
	if len(found) > pageSize {
		found = found[:pageSize]
		data.Older = jobsURL(filter.Status, filter.Kind, found[pageSize-1].ID)
	}
	for _, d := range found {
		if n := len(data.Days); n == 0 || data.Days[n-1].Day != day(d.CreatedAt) {
			data.Days = append(data.Days, jobsOfDay{Day: day(d.CreatedAt)})
		}
		last := &data.Days[len(data.Days)-1]
		last.Jobs = append(last.Jobs, d)
	}
	a.render(w, r, http.StatusOK, "jobs", "Jobs", data)
}

func (a *admin) detail(w http.ResponseWriter, r *http.Request) {
	found, err := a.store.Detail(r.Context(), a.operator(r), r.PathValue("id"))
	if err != nil {
		a.notFoundOr503(w, r, err)
		return
	}
	a.render(w, r, http.StatusOK, "job", found.Kind, found)
}

func (a *admin) retry(w http.ResponseWriter, r *http.Request) {
	if !a.operator(r) {
		a.message(w, r, http.StatusForbidden, "Log in to retry a job", "Only the operator can do this.")
		return
	}
	found, err := a.store.Detail(r.Context(), true, r.PathValue("id"))
	if err != nil {
		a.notFoundOr503(w, r, err)
		return
	}
	_, err = a.store.Requeue(r.Context(), found.Client, found.ID)
	switch {
	case errors.Is(err, job.ErrNotDead):
		a.message(w, r, http.StatusConflict, "This job was already retried", "It isn't dead any more, so nothing was changed.")
	case err != nil:
		a.notFoundOr503(w, r, err)
	default:
		slog.Info("job retried by operator", "job_id", found.ID, "kind", found.Kind)
		http.Redirect(w, r, "/jobs/"+found.ID, http.StatusSeeOther)
	}
}

func (a *admin) loginForm(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusOK, "login", "Log in", "")
}

func (a *admin) logIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	token, ok, limited := a.sessions.logIn(r.PostFormValue("password"), address(r), time.Now())
	switch {
	case limited:
		a.render(w, r, http.StatusTooManyRequests, "login", "Log in", "Too many wrong passwords. Wait a minute, then try again.")
	case !ok:
		slog.Warn("login failed")
		a.render(w, r, http.StatusUnauthorized, "login", "Log in", "That password is wrong.")
	default:
		slog.Info("operator logged in")
		setCookie(w, token, int(sessionLength.Seconds()))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func (a *admin) logOut(w http.ResponseWriter, r *http.Request) {
	a.sessions.logOut(r)
	setCookie(w, "", -1)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

type message struct{ Heading, Text string }

func (a *admin) message(w http.ResponseWriter, r *http.Request, status int, heading, text string) {
	a.render(w, r, status, "message", heading, message{heading, text})
}

// notFoundOr503 gives the same answer for a job that doesn't exist and one
// that the visitor may not see.
func (a *admin) notFoundOr503(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, job.ErrNotFound) {
		a.message(w, r, http.StatusNotFound, "This job doesn't exist or has been deleted", "Check the address, or look for it in the job list.")
		return
	}
	a.unavailable(w, r, err)
}

func (a *admin) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("page failed", "error", err)
	a.message(w, r, http.StatusServiceUnavailable, "Job data is unavailable right now", "The database didn't answer. Reload the page in a minute.")
}

// render builds the whole page first, so an error can't leave half of one.
func (a *admin) render(w http.ResponseWriter, r *http.Request, status int, name, title string, data any) {
	var body bytes.Buffer
	err := pages[name].ExecuteTemplate(&body, "layout", page{name, title, a.operator(r), time.Now(), data})
	if err != nil {
		slog.Error("page not rendered", "page", name, "error", err)
		http.Error(w, "The page could not be shown.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	body.WriteTo(w)
}

// jobsURL is the address of a filtered list.
func jobsURL(status job.Status, kind, before string) string {
	query := url.Values{}
	for name, value := range map[string]string{"status": string(status), "kind": kind, "before": before} {
		if value != "" {
			query.Set(name, value)
		}
	}
	if len(query) == 0 {
		return "/jobs"
	}
	return "/jobs?" + query.Encode()
}
