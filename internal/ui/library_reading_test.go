package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/state"
)

func TestSinceText(t *testing.T) {
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-20 * time.Second), "just now"},
		{now.Add(-25 * time.Minute), "25 min ago"},
		{now.Add(-5 * time.Hour), "today"},
		{time.Date(2026, 12, 4, 23, 50, 0, 0, time.Local), "yesterday"},
		{time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local), "2 days ago"},
		{now.AddDate(0, 0, -16), "2 weeks ago"},
		{time.Date(2026, 9, 1, 9, 0, 0, 0, time.Local), "Sep 1"},
		{time.Date(2025, 9, 1, 9, 0, 0, 0, time.Local), "Sep 1, 2025"},
	} {
		if got := sinceText(c.at, now); got != c.want {
			t.Errorf("sinceText(%v) = %q, want %q", c.at, got, c.want)
		}
	}
}

// TestReadingParts: the page is the printed one, and the time left shows
// only once the pace was learned.
func TestReadingParts(t *testing.T) {
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.Local)
	st := state.BookState{Shown: 195, PageCount: 334, LastOpened: now.AddDate(0, 0, -2)}
	got := strings.Join(readingParts(st, nil, now), " · ")
	if got != "2 days ago · p. 195 of 334" {
		t.Errorf("no pace: %q", got)
	}
	st.PaceSPP, st.PaceN = 60, 5
	labels := make(pdf.PageLabels, 334)
	labels[194] = "181"
	got = strings.Join(readingParts(st, labels, now), " · ")
	if got != "2 days ago · p. 181 of 334 · 2 h 19 min left" {
		t.Errorf("with pace and labels: %q", got)
	}
}
