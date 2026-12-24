// Package handler sends jobs to the apps that do the work.
package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/conoregann/job-service/internal/job"
)

const (
	maxRetryAfter = time.Hour
	maxError      = 500 // characters

	// Go keeps only two by default, so busy workers would keep reconnecting.
	maxIdleConns = 100
)

type target struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

// Caller calls the handler for each kind of job.
type Caller struct {
	targets map[string]target
	client  *http.Client
}

// New reads a JSON object that gives the url and secret for each kind of job.
// Its errors never contain a secret.
func New(config string) (*Caller, error) {
	var targets map[string]target
	if err := json.Unmarshal([]byte(config), &targets); err != nil || len(targets) == 0 {
		return nil, errors.New(`want JSON like {"kind": {"url": "https://...", "secret": "..."}}`)
	}
	for kind, t := range targets {
		address, err := url.Parse(t.URL)
		if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
			return nil, fmt.Errorf("%q needs an http or https url", kind)
		}
		if t.Secret == "" {
			return nil, fmt.Errorf("%q needs a secret", kind)
		}
	}
	// A redirect could lead to an address that isn't in the configuration.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = maxIdleConns
	client.Transport = transport
	return &Caller{targets, client}, nil
}

// Kinds returns the kinds of job that have a handler.
func (c *Caller) Kinds() []string { return slices.Collect(maps.Keys(c.targets)) }

// Call sends the job to its handler and explains the reply. The time limit
// comes from ctx.
func (c *Caller) Call(ctx context.Context, claimed job.Job) job.Result {
	t, ok := c.targets[claimed.Kind]
	if !ok {
		return job.Result{Error: "no handler for this kind of job"}
	}
	r, err := newRequest(ctx, t, claimed)
	if err != nil {
		slog.Error("handler request not created", "job_id", claimed.ID, "error", err)
		return job.Result{Error: "handler request not created"}
	}
	resp, err := c.client.Do(r)
	if err != nil {
		slog.Warn("handler call failed", "job_id", claimed.ID, "error", err)
		if errors.Is(err, context.DeadlineExceeded) {
			return job.Result{Error: "handler timed out"}
		}
		return job.Result{Error: "handler did not answer"}
	}
	defer resp.Body.Close()
	// The status is enough to decide, so an unreadable body doesn't matter.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*maxError))
	return explain(resp, body)
}

func newRequest(ctx context.Context, t target, claimed job.Job) (*http.Request, error) {
	body, err := json.Marshal(struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	}{claimed.Kind, claimed.Payload})
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	attempt := strconv.Itoa(claimed.Attempts)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Job-Id", claimed.ID)
	r.Header.Set("Job-Attempt", attempt)
	r.Header.Set("Job-Timestamp", timestamp)
	r.Header.Set("Job-Signature", Signature(t.Secret, timestamp, claimed.ID, attempt, body))
	return r, nil
}

// Signature returns the Job-Signature header for a request.
func Signature(secret, timestamp, id, attempt string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%s.%s.%s.", timestamp, id, attempt)
	mac.Write(body)
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}

func explain(resp *http.Response, body []byte) job.Result {
	code := resp.StatusCode
	result := job.Result{HTTPStatus: code}
	if code >= 200 && code < 300 {
		return result
	}
	result.Error = clean(fmt.Sprintf("handler returned %d: %s", code, body))
	switch {
	case code >= 500, code == http.StatusConflict, code == http.StatusRequestTimeout,
		code == http.StatusTooEarly, code == http.StatusTooManyRequests:
		result.RetryIn = retryAfter(resp.Header.Get("Retry-After"))
	default:
		result.Permanent = true
	}
	return result
}

// retryAfter reads a Retry-After header, which holds seconds or a date.
func retryAfter(value string) time.Duration {
	var wait time.Duration
	if seconds, err := strconv.Atoi(value); err == nil {
		wait = time.Duration(min(seconds, int(maxRetryAfter/time.Second))) * time.Second
	} else if date, err := http.ParseTime(value); err == nil {
		wait = time.Until(date)
	}
	return min(max(wait, 0), maxRetryAfter)
}

// clean makes text from a handler safe to store and show on one line.
func clean(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(text, "?"))
	if runes := []rune(text); len(runes) > maxError {
		text = string(runes[:maxError])
	}
	return strings.TrimRight(text, ": ")
}
