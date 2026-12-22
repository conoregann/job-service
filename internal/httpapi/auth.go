package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Key links the SHA-256 hash of an API key to a client. A client can have
// several, so that a key can be replaced without downtime.
type Key struct {
	Client string
	Hash   [sha256.Size]byte
}

// ParseKeys reads "client:hash" pairs separated by commas.
func ParseKeys(s string) ([]Key, error) {
	if s == "" {
		return nil, errors.New("no API keys")
	}
	var keys []Key
	for i, pair := range strings.Split(s, ",") {
		client, encoded, _ := strings.Cut(strings.TrimSpace(pair), ":")
		hash, err := hex.DecodeString(encoded)
		if client == "" || err != nil || len(hash) != sha256.Size {
			// The value isn't repeated here, in case it is a key and not a hash.
			return nil, fmt.Errorf("API key %d must be client:sha256-hash", i+1)
		}
		keys = append(keys, Key{client, [sha256.Size]byte(hash)})
	}
	return keys, nil
}

// client returns the client that owns the request's API key.
func client(r *http.Request, keys []Key) (string, bool) {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", false
	}
	hash := sha256.Sum256([]byte(key))
	for _, k := range keys {
		if subtle.ConstantTimeCompare(hash[:], k.Hash[:]) == 1 {
			return k.Client, true
		}
	}
	return "", false
}
