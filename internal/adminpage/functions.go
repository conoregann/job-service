package adminpage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"strconv"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

var functions = template.FuncMap{
	"ago": ago, "duration": duration, "utc": utc, "iso": func(t time.Time) string { return t.UTC().Format(time.RFC3339) },
	"clock": clock, "day": day, "verdict": verdict, "onTime": onTime, "story": story, "marks": marks, "indent": indent, "number": number,
	"diagrams": diagrams, "styleURL": func() string { return styleURL }, "moods": moods, "timeline": func(d job.Detail, now time.Time) timeline { return newTimeline([]job.Detail{d}, now) },
	"jobsURL":    jobsURL,
	"statusWord": statusWord, "since": func(from time.Time, to *time.Time, now time.Time) time.Duration {
		if to != nil {
			now = *to
		}
		return now.Sub(from)
	},
	"late": func(a job.Attempt) time.Duration { return a.StartedAt.Sub(a.DueAt) },
}

func utc(t time.Time) string { return t.UTC().Format("2 Jan 2006, 15:04:05") + " UTC" }

func day(t time.Time) string { return t.UTC().Format("2 January 2006") }

// clock is the time of day, with the date if that isn't today.
func clock(t, now time.Time) string {
	if day(t) != day(now) {
		return t.UTC().Format("2 Jan, 15:04:05")
	}
	return t.UTC().Format("15:04:05")
}

// duration keeps only what a person needs: "3 min", not "3m4.52s".
func duration(d time.Duration) string {
	switch {
	case d < 100*time.Millisecond:
		return fmt.Sprintf("%d ms", max(d, 0).Milliseconds())
	case d < 10*time.Second:
		return fmt.Sprintf("%.1f s", d.Seconds())
	case d < 2*time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < 2*time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

func ago(t, now time.Time) string {
	switch d := now.Sub(t); {
	case d < -time.Second:
		return "in " + duration(-d)
	case d < time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%d s ago", int(d.Seconds()))
	case d < 2*time.Minute:
		return "1 min ago"
	default:
		return duration(d) + " ago"
	}
}

// number separates thousands: 100,001.
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func statusWord(s job.Status) string {
	return map[job.Status]string{
		job.Queued: "Waiting", job.Running: "Running", job.Succeeded: "Succeeded", job.Dead: "Needs a person",
		"failed": "Failed", // an attempt
	}[s]
}

type answer struct{ Mood, Heading, Text string }

const late = time.Minute // the same limit as the alert

// verdict says in one sentence whether anything is wrong.
func verdict(o job.Overview) answer {
	switch {
	case o.Dead == 1:
		return answer{"bad", "1 job needs a person", "It used all its attempts, or can't succeed as it is."}
	case o.Dead > 1:
		return answer{"bad", fmt.Sprintf("%d jobs need a person", o.Dead), "They used all their attempts, or can't succeed as they are."}
	case o.Overdue > late:
		return answer{"slow", "Jobs are running late", "The oldest has waited " + duration(o.Overdue) + " to start."}
	case o.Queued+o.Running+o.Succeeded == 0:
		return answer{"good", "No jobs yet", "The first one will show up here."}
	}
	return answer{"good", "Everything is running", "No job is stuck, and none has been given up on."}
}

func onTime(o job.Overview) string {
	if o.StartedOnTime == o.Started {
		return fmt.Sprintf("All %s attempts in the last day started on time.", number(o.Started))
	}
	return fmt.Sprintf("%s of %s attempts in the last day started on time.", percent(o.StartedOnTime, o.Started), number(o.Started))
}

// story says in one sentence where a job has got to.
func story(d job.Detail, now time.Time) string {
	attempts := fmt.Sprintf("%d attempts", d.Attempts)
	if d.Attempts == 1 {
		attempts = "1 attempt"
	}
	switch {
	case d.Status == job.Succeeded && d.Attempts == 1:
		return "Succeeded first time, " + duration(d.FinishedAt.Sub(d.CreatedAt)) + " after it was submitted."
	case d.Status == job.Succeeded:
		return fmt.Sprintf("Succeeded on attempt %d, %s after it was submitted.", d.Attempts, duration(d.FinishedAt.Sub(d.CreatedAt)))
	case d.Status == job.Dead:
		return "Gave up after " + attempts + ". It won't run again by itself."
	case d.Status == job.Running:
		return fmt.Sprintf("Attempt %d is running now.", d.Attempts)
	}
	due := "It is due now."
	if d.RunAt.After(now) {
		due = "The next is " + ago(d.RunAt, now) + "."
	}
	if d.Attempts == 0 {
		return "Waiting for its first attempt. It is due now."
	}
	return "Waiting after " + attempts + ". " + due
}

func percent(part, whole int) string {
	if whole == 0 {
		return "–"
	}
	if part == whole {
		return "100%"
	}
	// Rounded down, so that 99.96% never looks like 100%.
	return fmt.Sprintf("%.1f%%", float64(part*1000/whole)/10)
}

const maxMarks = 24

// marks gives one mark for each attempt a job may use.
func marks(j job.Job) []string {
	found := make([]string, min(max(j.MaxAttempts, j.Attempts), maxMarks))
	for i := range found {
		switch {
		case i >= j.Attempts:
			found[i] = "unused"
		case i == j.Attempts-1 && j.Status == job.Succeeded:
			found[i] = "succeeded"
		case i == j.Attempts-1 && j.Status == job.Running:
			found[i] = "running"
		case i == j.Attempts-1 && j.Status == job.Dead:
			found[i] = "dead"
		default:
			found[i] = "failed"
		}
	}
	return found
}

func indent(raw json.RawMessage) string {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return string(raw)
	}
	return out.String()
}
