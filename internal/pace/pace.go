// Package pace estimates how fast a person reads a book from the pages they
// are on over time. It is used to show things like "18 min left in chapter"
// and "about 4 h 10 min left".
package pace

import (
	"fmt"
	"math"
	"time"
)

// DefaultSecondsPerPage is the estimate used until enough samples exist.
const DefaultSecondsPerPage = 90.0

const (
	alpha        = 0.15
	minSample    = 4 * time.Second
	maxSample    = 15 * time.Minute
	minSamples   = 3
	secondsPerNs = float64(time.Second)
)

// Tracker learns a reader's pace in one book from which page they are on over
// time. The zero value is ready to use. Not safe for concurrent use (the UI
// goroutine owns it).
type Tracker struct {
	spp     float64
	samples int
	seeded  bool

	started  bool
	lastPage int
	lastAt   time.Time
}

// Observe records that the reader is on page (0-based) at time t. Call it
// whenever the current page changes (and it is fine to call it repeatedly
// with the same page).
func (t *Tracker) Observe(page int, at time.Time) {
	if !t.started {
		t.started = true
		t.lastPage = page
		t.lastAt = at
		return
	}

	if at.Before(t.lastAt) {
		t.lastPage = page
		t.lastAt = at
		return
	}

	if page == t.lastPage {
		return
	}

	if page == t.lastPage+1 {
		t.addSample(at.Sub(t.lastAt))
	}

	t.lastPage = page
	t.lastAt = at
}

func (t *Tracker) addSample(d time.Duration) {
	if d < minSample || d > maxSample {
		return
	}

	spp := d.Seconds()
	if t.seeded {
		t.spp = alpha*spp + (1-alpha)*t.spp
	} else {
		t.spp = spp
		t.seeded = true
	}
	t.samples++
}

// SecondsPerPage returns the current estimate: a weighted average of recent
// page durations, or DefaultSecondsPerPage (90) until there are at least 3
// valid samples.
func (t *Tracker) SecondsPerPage() float64 {
	if !t.seeded || t.samples < minSamples {
		return DefaultSecondsPerPage
	}
	return t.spp
}

// Learned reports whether the estimate comes from this reader's pages
// rather than the default.
func (t *Tracker) Learned() bool { return t.seeded && t.samples >= minSamples }

// Remaining estimates the time to read `pages` more pages.
func (t *Tracker) Remaining(pages float64) time.Duration {
	if pages <= 0 {
		return 0
	}
	ns := t.SecondsPerPage() * pages * secondsPerNs
	return time.Duration(math.Round(ns))
}

// State is the persistent form (to save per book between sessions).
type State struct {
	SecondsPerPage float64 `json:"spp"`
	Samples        int     `json:"n"`
}

// State returns the persistent form of the tracker.
func (t *Tracker) State() State {
	return State{SecondsPerPage: t.spp, Samples: t.samples}
}

// Restore loads a previously saved State. The saved average seeds the
// estimate and the sample count continues from there. The page timer is
// reset, so the next Observe starts a fresh interval.
func (t *Tracker) Restore(s State) {
	t.spp = s.SecondsPerPage
	t.samples = s.Samples
	t.seeded = s.Samples > 0 && s.SecondsPerPage > 0
	t.started = false
	t.lastPage = 0
	t.lastAt = time.Time{}
}

// Format turns a duration into short, friendly English:
//
//	< 1 min -> "less than a minute"; < 60 min -> "18 min";
//	else "4 h 10 min" (minutes omitted when 0: "2 h").
//
// Round to the nearest minute; above 10 h round to the nearest 10 min.
func Format(d time.Duration) string {
	if d < time.Minute {
		return "less than a minute"
	}

	mins := int(math.Round(d.Minutes()))
	if d > 10*time.Hour {
		mins = int(math.Round(float64(mins)/10)) * 10
	}

	if mins < 60 {
		return fmt.Sprintf("%d min", mins)
	}

	h := mins / 60
	m := mins % 60
	if m == 0 {
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d h %d min", h, m)
}
