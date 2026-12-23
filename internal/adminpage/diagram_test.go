package adminpage

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

func TestTimeline(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	at := func(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }
	end := func(s float64) *time.Time { v := at(s); return &v }
	quick := job.Detail{Job: job.Job{Status: job.Succeeded, CreatedAt: start, FinishedAt: end(1)},
		History: []job.Attempt{{StartedAt: at(0), FinishedAt: end(1), Outcome: "succeeded"}}}
	dead := job.Detail{Job: job.Job{Status: job.Dead, CreatedAt: start, FinishedAt: end(24)}, History: []job.Attempt{
		{StartedAt: at(0), FinishedAt: end(0), Outcome: "failed"},
		{StartedAt: at(12), FinishedAt: end(15), Outcome: "expired"},
		{StartedAt: at(24), FinishedAt: end(24), Outcome: "failed"},
	}}

	got := newTimeline([]job.Detail{quick, dead}, time.Now())
	if want := []string{"0 s", "10 s", "20 s", "30 s"}; !slices.Equal(got.Ticks, want) {
		t.Errorf("ticks = %v, want %v", got.Ticks, want)
	}
	if want := []job.Status{"failed", job.Succeeded, job.Dead}; !slices.Equal(got.Key, want) {
		t.Errorf("key = %v, want %v", got.Key, want)
	}
	marks := got.Tracks[1].Marks
	if marks[0].Class != "failed" || marks[1].Class != "failed" || marks[2].Class != "dead" {
		t.Errorf("marks = %+v, want only the last one dead", marks)
	}
	if marks[1].X != 40 || marks[1].Width != 10 {
		t.Errorf("second mark = %+v, want it at 40%% and 10%% wide", marks[1])
	}

	// An unfinished job lasts until now, however long ago it began.
	waiting := job.Detail{Job: job.Job{Status: job.Queued, CreatedAt: start.Add(-500 * time.Hour)}}
	if got := newTimeline([]job.Detail{waiting}, time.Now()); got.Tracks[0].Line > 100 || got.Ticks[3] != "24 days" {
		t.Errorf("long wait = %+v", got)
	}
	if got := newTimeline(nil, time.Now()); len(got.Tracks) != 0 {
		t.Errorf("no jobs = %+v", got)
	}
}

// Orange means that a person is needed, so nothing else may use it.
func TestOnlyTroubleIsMarkedBad(t *testing.T) {
	bad := func(o job.Overview) (found []string) {
		for _, b := range diagrams(o)[0].Boxes {
			if b.Mood == "bad" {
				found = append(found, string(b.Status))
			}
		}
		for _, m := range diagrams(o)[0].Moves {
			if m.Mood == "bad" {
				found = append(found, m.Label)
			}
		}
		return found
	}
	for want, o := range map[string]job.Overview{
		"":             {Counts: job.Counts{Queued: 3, Running: 2, Succeeded: 9}, Started: 20, Moves: job.Moves{Succeeded: 9, Retried: 4, Lost: 1, GaveUp: 1, ByHand: 1}},
		"queued":       {Counts: job.Counts{Queued: 3, Overdue: 2 * time.Minute}},
		"dead,Gave up": {Counts: job.Counts{Dead: 1}, Moves: job.Moves{GaveUp: 1}},
	} {
		if got := strings.Join(bad(o), ","); got != want {
			t.Errorf("bad = %q, want %q", got, want)
		}
	}
}

func TestStory(t *testing.T) {
	now := time.Now()
	finished := now.Add(19 * time.Second)
	for want, j := range map[string]job.Job{
		"Waiting for its first attempt. It is due now.":           {Status: job.Queued, RunAt: now},
		"Waiting after 1 attempt. The next is in 20 s.":           {Status: job.Queued, Attempts: 1, RunAt: now.Add(20 * time.Second)},
		"Waiting after 2 attempts. It is due now.":                {Status: job.Queued, Attempts: 2, RunAt: now},
		"Attempt 2 is running now.":                               {Status: job.Running, Attempts: 2},
		"Succeeded first time, 19 s after it was submitted.":      {Status: job.Succeeded, Attempts: 1, CreatedAt: now, FinishedAt: &finished},
		"Succeeded on attempt 3, 19 s after it was submitted.":    {Status: job.Succeeded, Attempts: 3, CreatedAt: now, FinishedAt: &finished},
		"Gave up after 1 attempt. It won't run again by itself.":  {Status: job.Dead, Attempts: 1},
		"Gave up after 8 attempts. It won't run again by itself.": {Status: job.Dead, Attempts: 8},
	} {
		if got := story(job.Detail{Job: j}, now); got != want {
			t.Errorf("story = %q, want %q", got, want)
		}
	}
}
