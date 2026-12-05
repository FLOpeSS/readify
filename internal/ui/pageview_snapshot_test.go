package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/render"
)

// TestPageViewSnapshots renders the page view's search marks:
//
//	SNAPSHOT_DIR=/tmp/shots READER_TEST_PDF=book.pdf go test ./internal/ui -run PageViewSnapshots -v
func TestPageViewSnapshots(t *testing.T) {
	a, shot, waitLibrary, _, book := newSnapRig(t)
	out := os.Getenv("SNAPSHOT_DIR")
	defer os.Remove(filepath.Join(out, "tmp.png"))
	visible := func() { a.chrome.lastMove = time.Now() }

	a.prefs.Theme = int(imgproc.ThemeLight)
	a.openAt(book, 41)
	shot("tmp", 2)
	waitLibrary()
	b := a.book
	v := b.viewer

	// --- search: every match marked, the chosen one centered -------------
	word := frequentWord(v, 30, 60)
	if word != "" {
		a.prefs.TOCOpen, b.tab = true, 1
		b.searchEd.SetText(word)
		b.searchDue = time.Now()
		for deadline := time.Now().Add(30 * time.Second); len(b.hits) == 0 && time.Now().Before(deadline); {
			shot("tmp", 1) // the book may still be indexing
		}
		t.Logf("search %q: %d pages", word, len(b.hits))
		if len(b.hits) > 1 {
			a.showHit(b.hits[1].hit.Page)
			a.stepMatch(1)
			visible()
			shot("p01-search-marks", 10)
		}
		v.ShowFind(false)
		a.prefs.TOCOpen, b.tab = false, 0
	}

	// --- highlights blended into the page, one per color, every theme ----
	a.goToPage(41)
	shot("tmp", 2)
	page := v.CurrentPage()
	if l := v.TextLayout(page); l != nil {
		var words [][2]int
		for k := 0; k < len(l.Chars); {
			s, e := l.WordAt(k)
			if e-s >= 4 {
				words = append(words, [2]int{s, e})
			}
			k = max(e, k+1)
		}
		for i, c := range annotColors {
			if n := 8 + i*9; n+3 < len(words) {
				v.selPage, v.selA, v.selF, v.hasSel = page, words[n][0], words[n+3][1], true
				a.highlightSelection(c)
			}
		}
		v.ClearSelection()
		b.ann.popup = popupNone
		if n := 8 + 2*9; n < len(words) {
			v.showCentered(page, words[n][0], words[n][1])
		}
		for _, th := range []imgproc.Theme{imgproc.ThemeLight, imgproc.ThemeSepia, imgproc.ThemeDark} {
			a.setTheme(th)
			shot("p02-highlights-"+strings.ToLower(th.String()), 12)
		}
		a.setTheme(imgproc.ThemeLight)
	}

	// --- two pages side by side, with the highlights above ---------------
	v.SetSpread(true)
	a.goToPage(page)
	shot("p03-spread", 14)
	a.setTheme(imgproc.ThemeDark)
	a.setStyle(func(s *render.Style) { s.Crop = true })
	a.goToPage(page)
	shot("p03-spread-dark-cropped", 14)
	a.setStyle(func(s *render.Style) { s.Crop = false })
	a.setTheme(imgproc.ThemeLight)
	// the end of the book, where a scan's wide answer-key pages stand alone
	n := b.doc.PageCount()
	a.goToPage(max(0, n-24))
	v.ZoomBy(0.6)
	shot("p04-spread-near-end", 14)
	a.goToPage(0)
	v.SetFitWidth()
	shot("p05-spread-cover", 14)
	v.SetSpread(false)
}

// frequentWord is a word of 6+ letters found on many of pages [from,to).
func frequentWord(v *Viewer, from, to int) string {
	freq := map[string]int{}
	for p := from; p < min(to, v.doc.PageCount()); p++ {
		l := v.TextLayout(p)
		if l == nil {
			continue
		}
		seen := map[string]bool{}
		for _, w := range pageWords(l) {
			if len([]rune(w.text)) >= 6 && !seen[w.text] {
				seen[w.text] = true
				freq[w.text]++
			}
		}
	}
	best := ""
	for w, n := range freq {
		if n > freq[best] || n == freq[best] && w < best {
			best = w
		}
	}
	return best
}
