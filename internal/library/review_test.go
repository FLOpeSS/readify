package library

import (
	"testing"
	"time"
)

func reviewSet(n int) []Annotation {
	var anns []Annotation
	for i := 1; i <= n; i++ {
		anns = append(anns, Annotation{ID: int64(i), Kind: AnnotHighlight})
	}
	return anns
}

func ids(anns []Annotation) []int64 {
	var out []int64
	for _, a := range anns {
		out = append(out, a.ID)
	}
	return out
}

// TestDailyPicks: five a day, the same all day whatever the order they
// come in, others on another day; bookmarks are never picked.
func TestDailyPicks(t *testing.T) {
	anns := reviewSet(40)
	anns = append(anns, Annotation{ID: 99, Kind: AnnotBookmark})
	morning := time.Date(2026, 12, 5, 7, 0, 0, 0, time.Local)
	night := time.Date(2026, 12, 5, 23, 59, 0, 0, time.Local)
	a := ids(DailyPicks(anns, morning, 5))
	if len(a) != 5 {
		t.Fatalf("picks = %v, want 5", a)
	}
	reversed := make([]Annotation, len(anns))
	for i := range anns {
		reversed[len(anns)-1-i] = anns[i]
	}
	b := ids(DailyPicks(reversed, night, 5))
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("picks changed within the day: %v then %v", a, b)
		}
	}
	for _, id := range a {
		if id == 99 {
			t.Error("a bookmark was picked")
		}
	}
	// Another day picks others (not certain for any one day, so over a week).
	same := 0
	for d := 1; d <= 7; d++ {
		c := ids(DailyPicks(anns, morning.AddDate(0, 0, d), 5))
		if len(c) == 5 && c[0] == a[0] && c[1] == a[1] && c[2] == a[2] {
			same++
		}
	}
	if same > 0 {
		t.Errorf("%d of the next 7 days repeat today's picks", same)
	}
}

// TestDailyPicksStable: a highlight added during the day displaces at
// most one of the day's picks; fewer highlights than asked gives them all.
func TestDailyPicksStable(t *testing.T) {
	day := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	before := ids(DailyPicks(reviewSet(30), day, 5))
	after := ids(DailyPicks(reviewSet(31), day, 5))
	kept := 0
	for _, x := range before {
		for _, y := range after {
			if x == y {
				kept++
			}
		}
	}
	if kept < 4 {
		t.Errorf("after one more highlight, %d of %v stayed in %v", kept, before, after)
	}
	if got := DailyPicks(reviewSet(3), day, 5); len(got) != 3 {
		t.Errorf("3 highlights gave %d picks", len(got))
	}
	if got := DailyPicks(nil, day, 5); len(got) != 0 {
		t.Errorf("no highlights gave %d picks", len(got))
	}
}
