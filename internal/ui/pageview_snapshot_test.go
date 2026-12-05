package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sneto/reader/internal/imgproc"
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
