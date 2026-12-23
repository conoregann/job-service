package adminpage

import (
	"testing"
	"time"
)

func TestTimesReadWell(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second: "0 ms", 12 * time.Millisecond: "12 ms", 1500 * time.Millisecond: "1.5 s", 42 * time.Second: "42 s",
		112 * time.Second: "112 s", 5*time.Minute + 50*time.Second: "5 min", 3 * time.Hour: "3 hours", 72 * time.Hour: "3 days",
	} {
		if got := duration(d); got != want {
			t.Errorf("duration(%v) = %q, want %q", d, got, want)
		}
	}
	now := time.Now()
	for d, want := range map[time.Duration]string{
		0: "just now", 5 * time.Second: "5 s ago", 112 * time.Second: "1 min ago", 8 * time.Minute: "8 min ago", -20 * time.Second: "in 20 s",
	} {
		if got := ago(now.Add(-d), now); got != want {
			t.Errorf("ago(%v) = %q, want %q", d, got, want)
		}
	}
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := number(n); got != want {
			t.Errorf("number(%d) = %q, want %q", n, got, want)
		}
	}
	if got := percent(9999, 10000); got != "99.9%" {
		t.Errorf("percent = %q, want it rounded down", got)
	}
}
