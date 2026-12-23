package adminpage

import (
	"fmt"
	"time"

	"github.com/conoregann/job-service/internal/job"
)

// diagram is the life of a job as a drawing. It has one layout for wide
// screens and one for narrow, because scaling would make the words tiny.
type diagram struct {
	Class         string
	Width, Height int
	Boxes         []box
	Moves         []move
}

// box is a state, and how many jobs are in it now.
type box struct {
	X, Y, Width, Height int
	Status              job.Status
	Count               int
	Mood                string // "", "used" or "bad"
	Stacked             bool   // the number goes under the name
}

// Long says that the number needs smaller type to fit.
func (b box) Long() bool { return b.Count >= 100_000 }

// Where the words go.
func (b box) TextX() int { return b.X + 18 }
func (b box) Right() int { return b.X + b.Width - 18 }
func (b box) NameY() int {
	if b.Stacked {
		return b.Y + 29
	}
	return b.Y + b.Height/2 + 6
}
func (b box) CountY() int {
	if b.Stacked {
		return b.Y + 63
	}
	return b.Y + b.Height/2 + 11
}

// move is a way between states, and how often it was taken in 24 hours.
type move struct {
	Path   string
	Label  string // empty if the box it leads to says the same
	X, Y   int
	Anchor string
	Count  int
	Mood   string
}

// moods are the ways to draw a box or a move.
func moods() []string { return []string{"", "used", "bad"} }

func diagrams(o job.Overview) []diagram {
	mood := func(n int) string {
		if n > 0 {
			return "used"
		}
		return ""
	}
	bad := func(n int) string {
		if n > 0 {
			return "bad"
		}
		return ""
	}
	waiting := mood(o.Queued)
	if o.Overdue > late {
		waiting = "bad"
	}
	m := o.Moves
	gaveUp := mood(m.GaveUp)
	if o.Dead > 0 {
		gaveUp = bad(m.GaveUp) // otherwise somebody has dealt with it
	}
	return []diagram{{
		Class: "wide", Width: 1196, Height: 304,
		Boxes: []box{
			{X: 150, Y: 114, Width: 220, Height: 72, Status: job.Queued, Count: o.Queued, Mood: waiting},
			{X: 548, Y: 114, Width: 220, Height: 72, Status: job.Running, Count: o.Running, Mood: mood(o.Running)},
			{X: 955, Y: 44, Width: 240, Height: 72, Status: job.Succeeded, Count: o.Succeeded, Mood: mood(o.Succeeded)},
			{X: 955, Y: 184, Width: 240, Height: 72, Status: job.Dead, Count: o.Dead, Mood: bad(o.Dead)},
		},
		Moves: []move{
			{Path: "M0 150H148", Label: "Submitted", X: 0, Y: 137, Count: o.Submitted, Mood: mood(o.Submitted)},
			{Path: "M370 138H546", Label: "Claimed", X: 388, Y: 125, Count: o.Started, Mood: mood(o.Started)},
			{Path: "M548 162H372", Label: "Retry", X: 388, Y: 186, Count: m.Retried, Mood: mood(m.Retried)},
			{Path: "M658 114V44H260V112", Label: "Worker lost", X: 276, Y: 31, Count: m.Lost, Mood: mood(m.Lost)},
			{Path: "M768 138H860V80H953", Count: m.Succeeded, Mood: mood(m.Succeeded)},
			{Path: "M768 162H860V220H953", Label: "Gave up", X: 946, Y: 207, Anchor: "end", Count: m.GaveUp, Mood: gaveUp},
			{Path: "M1075 256V290H260V188", Label: "Retried by hand", X: 276, Y: 277, Count: m.ByHand, Mood: mood(m.ByHand)},
		},
	}, {
		Class: "narrow", Width: 342, Height: 502,
		Boxes: []box{
			{X: 51, Y: 52, Width: 230, Height: 62, Status: job.Queued, Count: o.Queued, Mood: waiting},
			{X: 51, Y: 212, Width: 230, Height: 62, Status: job.Running, Count: o.Running, Mood: mood(o.Running)},
			{X: 24, Y: 368, Width: 150, Height: 80, Status: job.Succeeded, Count: o.Succeeded, Mood: mood(o.Succeeded), Stacked: true},
			{X: 191, Y: 368, Width: 150, Height: 80, Status: job.Dead, Count: o.Dead, Mood: bad(o.Dead), Stacked: true},
		},
		Moves: []move{
			{Path: "M166 0V50", Label: "Submitted", X: 180, Y: 28, Count: o.Submitted, Mood: mood(o.Submitted)},
			{Path: "M126 114V210", Label: "Claimed", X: 114, Y: 158, Anchor: "end", Count: o.Started, Mood: mood(o.Started)},
			{Path: "M166 212V116", Label: "Retry", X: 178, Y: 148, Count: m.Retried, Mood: mood(m.Retried)},
			{Path: "M281 243H322V83H283", Label: "Worker lost", X: 312, Y: 194, Anchor: "end", Count: m.Lost, Mood: mood(m.Lost)},
			{Path: "M99 274V366", Count: m.Succeeded, Mood: mood(m.Succeeded)},
			{Path: "M250 274V366", Label: "Gave up", X: 238, Y: 326, Anchor: "end", Count: m.GaveUp, Mood: gaveUp},
			{Path: "M266 448V494H8V83H49", Label: "Retried by hand", X: 24, Y: 480, Count: m.ByHand, Mood: mood(m.ByHand)},
		},
	}}
}

// timeline draws jobs on one scale, from when each was submitted.
type timeline struct {
	Ticks  []string
	Tracks []track
	Key    []job.Status // what the marks mean, for the marks that are there
}

type track struct {
	job.Detail
	Life  time.Duration
	Line  float64 // percentages of the scale
	Marks []mark
}

type mark struct {
	X, Width float64
	Class    string
}

// Each divides into three round numbers.
var scales = []time.Duration{
	3 * time.Second, 15 * time.Second, 30 * time.Second, 90 * time.Second,
	6 * time.Minute, 30 * time.Minute, 90 * time.Minute,
	6 * time.Hour, 24 * time.Hour, 72 * time.Hour,
}

func newTimeline(jobs []job.Detail, now time.Time) timeline {
	var t timeline
	var longest time.Duration
	for _, d := range jobs {
		end := now
		if d.FinishedAt != nil {
			end = *d.FinishedAt
		}
		life := max(end.Sub(d.CreatedAt), 0)
		longest = max(longest, life)
		t.Tracks = append(t.Tracks, track{Detail: d, Life: life})
	}
	scale := scales[len(scales)-1]
	for _, s := range scales {
		if longest <= s {
			scale = s
			break
		}
	}
	for longest > scale {
		scale *= 2
	}
	for i := range 4 {
		t.Ticks = append(t.Ticks, tick(scale*time.Duration(i)/3, scale))
	}

	const narrowest = 1 // still visible on a phone
	percent := func(d time.Duration) float64 { return float64(d) / float64(scale) * 100 }
	seen := map[string]bool{}
	for i := range t.Tracks {
		tr := &t.Tracks[i]
		tr.Line = percent(tr.Life)
		for n, a := range tr.History {
			end := tr.CreatedAt.Add(tr.Life)
			if a.FinishedAt != nil {
				end = *a.FinishedAt
			}
			width := min(max(percent(end.Sub(a.StartedAt)), narrowest), 100)
			x := min(max(percent(a.StartedAt.Sub(tr.CreatedAt)), 0), 100-width)
			class := "failed"
			switch {
			case a.Outcome == "succeeded" || a.Outcome == "running":
				class = a.Outcome
			case tr.Status == job.Dead && n == len(tr.History)-1:
				class = "dead"
			}
			seen[class] = true
			tr.Marks = append(tr.Marks, mark{x, width, class})
		}
	}
	for _, class := range []job.Status{"failed", job.Running, job.Succeeded, job.Dead} {
		if seen[string(class)] {
			t.Key = append(t.Key, class)
		}
	}
	return t
}

// tick keeps every number on a scale in the same unit.
func tick(d, scale time.Duration) string {
	switch {
	case scale <= 90*time.Second:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case scale <= 90*time.Minute:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case scale <= 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}
