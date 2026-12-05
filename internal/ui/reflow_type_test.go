package ui

import (
	"testing"

	"gioui.org/unit"
)

// TestTypographyPerBook: a book reopens with the Reflow settings it was
// read with, even after another book changed them.
func TestTypographyPerBook(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	a.prefs.ReflowSize, a.prefs.ReflowMeasure, a.prefs.ReflowIndent, a.prefs.ReflowSans = 24, 60, true, true
	a.saveNow()
	a.closeBook()

	a.prefs.ReflowSize, a.prefs.ReflowMeasure, a.prefs.ReflowIndent, a.prefs.ReflowSans = 17, 80, false, false
	a.openAt(book, 0)
	p := a.prefs
	if p.ReflowSize != 24 || p.ReflowMeasure != 60 || !p.ReflowIndent || !p.ReflowSans {
		t.Errorf("reopened with size %v, measure %v, indent %v, sans %v; want the book's 24, 60, true, true",
			p.ReflowSize, p.ReflowMeasure, p.ReflowIndent, p.ReflowSans)
	}
}

// TestMeasureInCharacters: the column holds about the chosen number of
// characters at any size, and an old width in dp maps to a preset.
func TestMeasureInCharacters(t *testing.T) {
	a, _ := newTestApp(t)
	gtx := keyGtx()
	small := a.charWidth(gtx, reflowSerif, unit.Sp(15))
	big := a.charWidth(gtx, reflowSerif, unit.Sp(30))
	if small < 5 || small > 10 || big < 2*small-1 || big > 2*small+1 {
		t.Errorf("average character width %.1f px at 15 sp and %.1f at 30 sp; want about 7 and twice that", small, big)
	}
	for dp, want := range map[float64]float64{0: 68, 540: 60, 680: 68, 900: 80} {
		if got := measureFromWidth(dp); got != want {
			t.Errorf("measureFromWidth(%v) = %v, want %v", dp, got, want)
		}
	}
}
