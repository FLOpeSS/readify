package ui

import (
	"testing"
	"time"
)

func TestOCRProgress(t *testing.T) {
	for _, c := range []struct {
		elapsed     time.Duration
		done, total int
		want        string
	}{
		{95 * time.Second, 0, 554, "1:35"},                                // no page done yet
		{40 * time.Second, 7, 554, "page 7 of 554 · 0:40"},                // too few for a rate
		{2 * time.Minute, 120, 554, "page 120 of 554 · about 8 min left"}, // 434 pages at 1 s each
		{10 * time.Minute, 300, 554, "page 300 of 554 · about 9 min left"},
		{50 * time.Second, 50, 60, "page 50 of 60 · less than a minute left"},
		{10 * time.Minute, 100, 1000, "page 100 of 1000 · about 1 h 30 min left"},
		{20 * time.Minute, 554, 554, "page 554 of 554 · finishing"},
	} {
		if got := ocrProgress(c.elapsed, c.done, c.total); got != c.want {
			t.Errorf("ocrProgress(%v, %d, %d) = %q, want %q", c.elapsed, c.done, c.total, got, c.want)
		}
	}
	if got := timeLeft(2 * time.Hour); got != "about 2 h left" {
		t.Errorf("timeLeft(2h) = %q", got)
	}
}
