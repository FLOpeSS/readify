package ui

import (
	"os"

	"gioui.org/layout"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sneto/reader/internal/dict"
	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/library"
)

// TestAuditSnapshots renders the reading flows that TestSnapshots does not:
// highlighting and notes, the Notes tab, search in the book and across the
// library, read aloud, Define, the ruler, bookmarks, the Highlights view,
// a contents jump in reflow, and OCR progress. Used for the reading
// experience audit (docs/audit):
//
//	SNAPSHOT_DIR=/tmp/shots READER_TEST_PDF=book.pdf go test ./internal/ui -run AuditSnapshots -v
func TestAuditSnapshots(t *testing.T) {
	a, shot, waitLibrary, _, book := newSnapRig(t)
	out := os.Getenv("SNAPSHOT_DIR")
	defer os.Remove(filepath.Join(out, "tmp.png"))

	start := time.Now()
	a.prefs.Theme = int(imgproc.ThemeLight)
	a.openAt(book, 41)
	shot("tmp", 1)
	t.Logf("open and first frame: %v (%d pages)", time.Since(start).Round(time.Millisecond), a.book.doc.PageCount())
	for deadline := time.Now().Add(120 * time.Second); a.book.reflow.building && time.Now().Before(deadline); {
		a.pollReflow()
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("reflow analysis of every page: %v, %d blocks, %d chapters", time.Since(start).Round(time.Millisecond), len(a.book.reflow.blocks), len(a.chapters()))
	waitLibrary()
	t.Logf("library indexed: %v", time.Since(start).Round(time.Millisecond))

	b := a.book
	v := b.viewer
	page := v.CurrentPage()
	l := v.TextLayout(page)
	var words [][2]int
	if l != nil {
		for k := 0; k < len(l.Chars); {
			s, e := l.WordAt(k)
			if e-s >= 5 {
				words = append(words, [2]int{s, e})
			}
			k = max(e, k+1)
		}
	}
	t.Logf("page %d: %d words of 5+ letters", page+1, len(words))
	visible := func() { a.chrome.lastMove = time.Now() }

	// --- highlight, recolor popup, note --------------------------------
	var hlID int64
	if len(words) >= 12 {
		// a phrase of a few words, as a reader would drag over
		v.selPage, v.selA, v.selF, v.hasSel = page, words[4][0], words[8][1], true
		b.ann.popup = popupSelection
		visible()
		shot("a01-selection-popup", 8)

		id, ok := a.highlightSelection(library.ColorYellow)
		if ok {
			hlID = id
			b.ann.popup, b.ann.popupID = popupMark, id
			shot("a02-highlight-popup", 8)
			b.ann.popup = popupNone
			b.ann.noteFor = id
			b.ann.noteEd.SetText("Brás conta o próprio delírio: a ironia de narrar o que ninguém relatou.")
			shot("a03-note-editor", 8)
			a.saveNote()
		}
		v.selPage, v.selA, v.selF, v.hasSel = page, words[10][0], words[11][1], true
		a.highlightSelection(library.ColorGreen)
		a.toggleBookmark()
		visible()
		shot("a04-page-highlights-bookmark", 8)

		a.setTheme(imgproc.ThemeDark)
		shot("a05-page-highlights-dark", 8)
		a.setTheme(imgproc.ThemeSepia)
		shot("a05b-page-highlights-sepia", 8)
		a.setTheme(imgproc.ThemeLight)

		a.prefs.TOCOpen, b.tab = true, 2
		visible()
		shot("a06-notes-tab", 8)
		a.prefs.TOCOpen, b.tab = false, 0
	}

	// --- Define ---------------------------------------------------------
	if len(words) > 6 {
		w := l.Text(words[6][0], words[6][1])
		v.selPage, v.selA, v.selF, v.hasSel = page, words[6][0], words[6][1], true
		shot("tmp", 2)
		b.comfort.defWord, b.comfort.defAnchor = w, v.SelectionBounds()
		b.comfort.defSource = "Wiktionary"
		b.comfort.defList.Axis = layout.Vertical // as define() sets it
		b.comfort.defEntries = []dict.Entry{{Word: w, Source: "Wiktionary", PartOfSpeech: "noun", Language: "Portuguese", LangCode: "pt",
			Definitions: []string{"(sample entry for the snapshot) first sense of the word", "a second, longer sense that wraps onto a second line to show the popup's measure"}}}
		visible()
		shot("a07-define", 8)
		a.closeDefinition()
		v.ClearSelection()
	}

	// --- ruler ------------------------------------------------------------
	if l != nil && len(l.Chars) > 0 {
		v.Ruler = true
		v.MoveRuler(6)
		a.chrome.lastMove = time.Now().Add(-time.Minute)
		shot("a08-ruler", 8)
		v.Ruler = false
	}

	// --- read aloud: page view, then reflow ------------------------------
	if l != nil && len(l.Chars) > 0 {
		c := &b.comfort
		c.src = &bookSpeech{v: v, pages: b.doc.PageCount()}
		if r, ok := c.src.firstFrom(page, 0); ok {
			if r2, ok := c.src.Next(r); ok {
				r = r2
			}
			c.active, c.paused, c.cur = true, true, r
			v.SetSpeaking(true, r.Page, r.Start, r.End)
			visible()
			shot("a09-read-aloud", 8)
			a.toggleReflow()
			a.reflowFollow(r.Page, r.Start)
			visible()
			shot("a10-read-aloud-reflow", 10)
			a.toggleReflow()
			a.closeReading()
		}
	}

	// --- search in this book ---------------------------------------------
	if len(words) > 15 {
		q := strings.ToLower(l.Text(words[15][0], words[15][1]))
		a.prefs.TOCOpen, b.tab = true, 1
		b.searchEd.SetText(q)
		b.searchDue = time.Now()
		visible()
		shot("a11-search-book", 12)
		if len(b.hits) > 1 {
			a.showHit(b.hits[1].hit.Page)
			visible()
			shot("a12-search-hit-page", 10)
		}
		a.prefs.TOCOpen, b.tab = false, 0
	}

	// --- contents jump in reflow, bars showing ---------------------------
	if chs := a.chapters(); len(chs) > 3 {
		a.toggleReflow()
		ch := chs[len(chs)/2]
		a.goToChapter(ch.Page)
		visible()
		shot("a13-reflow-chapter-jump", 10)
		t.Logf("reflow jump to %q (page %d)", ch.Title, ch.Page+1)
		a.prefs.ReflowIndent = true
		shot("a13b-reflow-indented", 6)
		a.prefs.ReflowJustify, a.prefs.ReflowHyphens = true, true
		shot("a13c-reflow-justified", 6)
		a.prefs.ReflowMeasure = reflowMeasures[0]
		shot("a13d-reflow-justified-narrow", 6)
		a.prefs.ReflowJustify, a.prefs.ReflowMeasure = false, reflowMeasures[1]
		shot("a13e-reflow-hyphenated-ragged", 6)
		a.prefs.ReflowIndent, a.prefs.ReflowHyphens = false, false
		a.toggleReflow()
	}

	// --- OCR in progress --------------------------------------------------
	a.ocrJob = &ocrJob{path: b.doc.Path, title: b.title, started: time.Now().Add(-95 * time.Second), cancel: func() {}, done: make(chan error), pages: b.doc.PageCount()}
	a.ocrJob.pagesOK.Store(int32(b.doc.PageCount() / 5))
	visible()
	shot("a14-ocr-running", 6)
	a.ocrJob = nil

	// --- library: search across books, Highlights view -------------------
	a.closeBook()
	waitLibrary()
	if len(words) > 15 {
		q := strings.ToLower(l.Text(words[15][0], words[15][1]))
		a.libView.searchEd.SetText(q)
		a.libView.searchText = q
		a.libView.runSearch()
		a.libView.dirty = true
		shot("a15-library-search", 10)
		a.libView.searchEd.SetText("")
		a.libView.searchText = ""
		a.libView.runSearch()
	}
	if hlID != 0 {
		a.libView.view = viewHighlights
		a.libView.dirty = true
		shot("a16-highlights-view", 10)
		a.libView.view = viewAll
	}
	a.libView.view = viewReading
	a.libView.dirty = true
	shot("a17-reading-now", 10)
}
