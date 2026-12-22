// Package fakehandler is a handler that fails on request, for tests and demos.
package fakehandler

import (
	"crypto/hmac"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/conoregann/job-service/internal/handler"
)

const (
	maxBody = 128 << 10
	maxAge  = 5 * time.Minute
)

// Behaviour is the payload of a job. An empty one succeeds at once.
type Behaviour struct {
	DelayMS   int  `json:"delay_ms"`   // wait before answering
	FailTimes int  `json:"fail_times"` // fail this many attempts, then succeed
	Status    int  `json:"status"`     // status for those failures, normally 503
	Drop      bool `json:"drop"`       // close the connection instead of sending that status
	LoseReply bool `json:"lose_reply"` // do the work, then close the connection
}

// Handler records the jobs it receives. It is safe to use from many requests.
type Handler struct {
	secret string

	mu       sync.Mutex
	received map[string]int
	done     map[string]bool
}

func New(secret string) *Handler {
	return &Handler{secret: secret, received: map[string]int{}, done: map[string]bool{}}
}

// Received returns how many times a job has arrived.
func (h *Handler) Received(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.received[id]
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "unreadable_body", http.StatusBadRequest)
		return
	}
	id := r.Header.Get("Job-Id")
	if !h.signed(r, id, body) {
		http.Error(w, "bad_signature", http.StatusUnauthorized)
		return
	}
	var input struct {
		Payload Behaviour `json:"payload"`
	}
	attempt, attemptErr := strconv.Atoi(r.Header.Get("Job-Attempt"))
	status := http.StatusServiceUnavailable
	err = json.Unmarshal(body, &input)
	if input.Payload.Status != 0 {
		status = input.Payload.Status
	}
	if err != nil || attemptErr != nil || status < 300 || status > 599 {
		http.Error(w, "bad_request", http.StatusBadRequest)
		return
	}

	h.mu.Lock()
	h.received[id]++
	done := h.done[id]
	h.mu.Unlock()
	if done {
		io.WriteString(w, "already done\n")
		return
	}

	select {
	case <-r.Context().Done():
		return
	case <-time.After(time.Duration(input.Payload.DelayMS) * time.Millisecond):
	}
	if attempt <= input.Payload.FailTimes {
		if input.Payload.Drop {
			panic(http.ErrAbortHandler)
		}
		http.Error(w, "asked_to_fail", status)
		return
	}
	h.mu.Lock()
	h.done[id] = true
	h.mu.Unlock()
	if input.Payload.LoseReply {
		panic(http.ErrAbortHandler)
	}
	io.WriteString(w, "done\n")
}

func (h *Handler) signed(r *http.Request, id string, body []byte) bool {
	timestamp := r.Header.Get("Job-Timestamp")
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || time.Since(time.Unix(seconds, 0)).Abs() > maxAge {
		return false
	}
	want := handler.Signature(h.secret, timestamp, id, r.Header.Get("Job-Attempt"), body)
	return hmac.Equal([]byte(want), []byte(r.Header.Get("Job-Signature")))
}
