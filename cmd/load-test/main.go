// Command load-test submits jobs at a steady rate and writes the ID of each one
// that was accepted to standard output. The IDs can then be compared with the
// database, to show that no job was lost.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	requestTimeout = 10 * time.Second
	maxRetryDelay  = 30 * time.Second
)

func main() {
	url := flag.String("url", "http://localhost:8090", "address of the service")
	rate := flag.Float64("rate", 10, "jobs a second")
	duration := flag.Duration("duration", time.Minute, "how long to submit jobs for")
	payload := flag.String("payload", `{"delay_ms": 400}`, "payload of each job")
	flag.Parse()
	key := os.Getenv("API_KEY")
	if key == "" || *rate <= 0 {
		fmt.Fprintln(os.Stderr, "API_KEY must be set, and the rate must be above 0")
		os.Exit(1)
	}

	client := &http.Client{
		Timeout:   requestTimeout,
		Transport: &http.Transport{MaxIdleConnsPerHost: 100},
	}
	body := fmt.Sprintf(`{"kind": "demo.task", "payload": %s}`, *payload)
	run := time.Now().UTC().Format(time.RFC3339Nano)

	var (
		requests sync.WaitGroup
		mu       sync.Mutex
		ids      []string
		times    []time.Duration
		repeats  int
		lastErr  error
	)
	// Jobs are sent when they are due, even if earlier ones have no reply yet.
	// Waiting for replies would lower the rate just when the service is slow.
	started := time.Now()
	total := int(*rate * duration.Seconds())
	for i := range total {
		time.Sleep(time.Until(started.Add(time.Duration(float64(i) / *rate * float64(time.Second)))))
		requests.Go(func() {
			jobKey := fmt.Sprintf("load:%s:%d", run, i)
			for delay := time.Second; ; delay = min(delay*2, maxRetryDelay) {
				sent := time.Now()
				id, err := submit(client, *url, key, jobKey, body)
				mu.Lock()
				if err == nil {
					ids = append(ids, id)
					times = append(times, time.Since(sent))
					mu.Unlock()
					return
				}
				repeats++
				lastErr = err
				mu.Unlock()
				// Like a well-made client, it sends the same job until it is
				// accepted, and waits longer each time. Half is random, so that
				// requests that failed together don't all return together.
				time.Sleep(delay/2 + rand.N(delay/2))
			}
		})
	}
	requests.Wait()

	for _, id := range ids {
		fmt.Println(id)
	}
	slices.Sort(times)
	at := func(share float64) time.Duration {
		return times[int(share*float64(len(times)-1))].Round(time.Millisecond)
	}
	fmt.Fprintf(os.Stderr, "accepted %d jobs in %s, repeated %d requests (last error: %v)\n",
		len(ids), time.Since(started).Round(time.Second), repeats, lastErr)
	fmt.Fprintf(os.Stderr, "reply times: 50%% %s, 95%% %s, 99%% %s, longest %s\n", at(0.5), at(0.95), at(0.99), at(1))
}

func submit(client *http.Client, url, key, jobKey, body string) (string, error) {
	r, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url+"/v1/jobs", strings.NewReader(body))
	if err != nil {
		return "", err
	}
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Idempotency-Key", jobKey)
	resp, err := client.Do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
		fmt.Fprintln(os.Stderr, "the service refused a job for good:", resp.Status)
		os.Exit(1)
	}
	if resp.StatusCode >= 300 {
		return "", errors.New("service answered " + resp.Status)
	}
	var saved struct{ ID string }
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil {
		return "", err
	}
	return saved.ID, nil
}
