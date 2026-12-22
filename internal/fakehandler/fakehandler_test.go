package fakehandler

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/conoregann/job-service/internal/handler"
)

func TestSignatureIsChecked(t *testing.T) {
	const body = `{"payload": {}}`
	now := time.Now()
	tests := []struct {
		name string
		sent time.Time
		sign string // the body that was signed
		id   string // the job ID that was signed
		want int
	}{
		{"valid", now, body, "1", http.StatusOK},
		{"old", now.Add(-6 * time.Minute), body, "1", http.StatusUnauthorized},
		{"from the future", now.Add(6 * time.Minute), body, "1", http.StatusUnauthorized},
		{"changed body", now, `{}`, "1", http.StatusUnauthorized},
		{"changed ID", now, body, "2", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timestamp := strconv.FormatInt(tt.sent.Unix(), 10)
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			r.Header.Set("Job-Id", "1")
			r.Header.Set("Job-Attempt", "1")
			r.Header.Set("Job-Timestamp", timestamp)
			r.Header.Set("Job-Signature", handler.Signature("s", timestamp, tt.id, "1", []byte(tt.sign)))
			w := httptest.NewRecorder()
			fake := New("s")
			fake.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
			if accepted := fake.Received("1") == 1; accepted != (tt.want == http.StatusOK) {
				t.Errorf("recorded = %v", accepted)
			}
		})
	}
}
