package adminpage

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	sessionCookie = "__Host-session"
	sessionLength = 12 * time.Hour

	// Failed logins allowed from one address in each window.
	maxFailures   = 5
	failureWindow = time.Minute
)

// ParsePassword reads the SHA-256 of the operator's password, in hex. The
// password is long and random, so it needs no slower hash. An empty string
// means that nobody can log in.
func ParsePassword(s string) ([]byte, error) {
	hash, err := hex.DecodeString(s)
	if err != nil || (len(hash) != 0 && len(hash) != sha256.Size) {
		return nil, errors.New("want a SHA-256 hash in hex")
	}
	return hash, nil
}

// sessions are kept in memory, so restarting the service logs the operator out.
type sessions struct {
	password []byte

	mu          sync.Mutex
	expiry      map[[sha256.Size]byte]time.Time
	failures    map[string]int
	windowStart time.Time
}

// logIn returns a new session if the password is right.
func (s *sessions) logIn(password, address string, now time.Time) (token string, ok, limited bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.windowStart) >= failureWindow {
		s.failures, s.windowStart = map[string]int{}, now
	}
	if s.failures[address] >= maxFailures {
		return "", false, true
	}
	hash := sha256.Sum256([]byte(password))
	if subtle.ConstantTimeCompare(hash[:], s.password) != 1 {
		s.failures[address]++
		return "", false, false
	}
	for id, expires := range s.expiry {
		if !now.Before(expires) {
			delete(s.expiry, id)
		}
	}
	token = rand.Text()
	s.expiry[sha256.Sum256([]byte(token))] = now.Add(sessionLength)
	return token, true, false
}

func (s *sessions) valid(r *http.Request, now time.Time) bool {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.expiry[sha256.Sum256([]byte(cookie.Value))])
}

func (s *sessions) logOut(r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.expiry, sha256.Sum256([]byte(cookie.Value)))
	}
}

func setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

// address is where a login came from. On the server, requests arrive only
// through the tunnel, and Cloudflare always sets this header itself.
func address(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}
