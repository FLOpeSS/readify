package ui

import (
	"testing"
	"time"

	"github.com/sneto/reader/internal/library"
)

// TestHighlightsNewestFirst: editing an old highlight's note bumps its
// Updated time; the Highlights view ("newest first") must keep it in place.
func TestHighlightsNewestFirst(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 10, 0, 0, 0, time.UTC) }
	rows := []*hlRow{
		{ann: library.Annotation{ID: 1, Created: day(1), Updated: day(9)}}, // old, note edited today
		{ann: library.Annotation{ID: 2, Created: day(3), Updated: day(3)}},
		{ann: library.Annotation{ID: 3, Created: day(2), Updated: day(2)}},
	}
	sortNewestFirst(rows)
	var got []int64
	for _, r := range rows {
		got = append(got, r.ann.ID)
	}
	if got[0] != 2 || got[1] != 3 || got[2] != 1 {
		t.Errorf("order = %v, want [2 3 1] (by creation, newest first)", got)
	}
}
