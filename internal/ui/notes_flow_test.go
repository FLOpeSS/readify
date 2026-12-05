package ui

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/state"
)

// newTestApp is an App with an empty library and state in a temporary
// directory, for the book in READER_TEST_PDF. No window.
func newTestApp(t *testing.T) (*App, string) {
	t.Helper()
	book := os.Getenv("READER_TEST_PDF")
	if book == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	store, _ := state.Load(filepath.Join(dir, "state.json"))
	db, err := library.Open(filepath.Join(dir, "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{noMotion: true, th: newTheme(), store: store, db: db, prefs: state.Prefs{SpeechRate: 1},
		openCh: make(chan string, 1), msgCh: make(chan string, 4)}
	a.lib = librarian.New(db, func() {})
	a.libView = newLibraryView(a)
	t.Cleanup(func() { a.closeBookWait(); a.lib.Close(); db.Close() })
	return a, book
}

// waitReflow waits for the background text analysis (it also detects
// chapters for books without a table of contents).
func waitReflow(a *App) {
	for deadline := time.Now().Add(60 * time.Second); a.book.reflow.building && time.Now().Before(deadline); {
		a.pollReflow()
		time.Sleep(20 * time.Millisecond)
	}
}

// addHighlight stores a highlight over a few words of the first page from
// p on that has some text.
func addHighlight(t *testing.T, a *App, p int) library.Annotation {
	t.Helper()
	v := a.book.viewer
	l := v.TextLayout(p)
	for ; l == nil || len(l.Chars) < 40; l = v.TextLayout(p) {
		if p++; p >= a.book.doc.PageCount() {
			t.Skip("no page with text")
		}
	}
	v.selPage, v.selA, v.selF, v.hasSel = p, 10, 30, true
	id, ok := a.highlightSelection(library.ColorYellow)
	if !ok {
		t.Fatal("highlight not saved")
	}
	return a.book.ann.byID[id]
}

func savedNote(t *testing.T, a *App, path string, id int64) string {
	t.Helper()
	anns, err := a.db.Annotations(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, an := range anns {
		if an.ID == id {
			return an.Note
		}
	}
	t.Fatalf("annotation %d gone", id)
	return ""
}

// TestNoteKeptWhenBookCloses: closing the book (Ctrl+W, Ctrl+O, the library
// button, the window) while typing a note used to drop the note.
func TestNoteKeptWhenBookCloses(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	path := a.book.doc.Path
	hl := addHighlight(t, a, a.book.viewer.CurrentPage())
	a.book.ann.noteFor = hl.ID
	a.book.ann.noteEd.SetText("typed, never saved by hand")
	a.closeBook()
	if got := savedNote(t, a, path, hl.ID); got != "typed, never saved by hand" {
		t.Errorf("note after closing the book = %q, want the typed text", got)
	}
}

// TestShortcutsWaitWhileNoteOpen: with the note editor open but not
// focused (a toolbar click took focus), letters must not reach the reader:
// D used to change the theme behind the note.
func TestShortcutsWaitWhileNoteOpen(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	hl := addHighlight(t, a, a.book.viewer.CurrentPage())
	a.book.ann.noteFor = hl.ID

	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1000, 700)),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
		a.frame(gtx)
		router.Frame(&ops)
	}
	frame()
	router.Queue(key.FocusEvent{Focus: false}) // nothing focused
	frame()
	theme := a.theme()
	router.Queue(key.Event{Name: "D", State: key.Press})
	frame()
	frame()
	if a.theme() != theme {
		t.Errorf("D changed the theme to %v while the note editor was open", a.theme())
	}
	if a.book.ann.noteFor != hl.ID {
		t.Errorf("the note editor closed")
	}
}

// TestReflowSwitchDropsPageViewState: a selection or popup from the page
// view kept the bars pinned in reflow (where they're not drawn), and
// Ctrl+C there copied the hidden selection.
func TestReflowSwitchDropsPageViewState(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	v := a.book.viewer
	v.selPage, v.selA, v.selF, v.hasSel = v.CurrentPage(), 0, 5, true
	a.book.ann.popup = popupSelection
	a.toggleReflow()
	if a.book.ann.popup != popupNone || v.hasSel {
		t.Errorf("after switching to reflow: popup %v, selection %v; want none", a.book.ann.popup, v.hasSel)
	}
}

// TestOpenAtPageInReflowBook: opening a highlight or search hit in a book
// last read in reflow went to the saved reflow place, not the page asked.
func TestOpenAtPageInReflowBook(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	n := a.book.doc.PageCount()
	if n < 60 {
		t.Skip("needs a longer book")
	}
	a.toggleReflow() // read in reflow, at the start
	a.saveNow()
	a.closeBook()

	want := n / 2
	a.openAt(book, want)
	waitReflow(a)
	blk, ok := a.reflowTopBlock()
	if !ok || len(blk.Spans) == 0 {
		t.Fatal("no reflow position")
	}
	if got := blk.Spans[len(blk.Spans)-1].Page; got < want-1 || got > want+1 {
		t.Errorf("opened at page %d of the reflowed text, want about %d", got+1, want+1)
	}
}

// TestExportUsesDetectedChapters: books without a table of contents get
// chapters from their headings in the Contents tab; the export ignored
// them and put every quote under the title.
func TestExportUsesDetectedChapters(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	if len(a.book.doc.Outline()) > 0 || len(a.book.generatedTOC) < 3 {
		t.Skip("needs a book whose chapters are detected from headings")
	}
	ch := a.book.generatedTOC[len(a.book.generatedTOC)/2]
	a.goToPage(ch.Page)
	addHighlight(t, a, ch.Page)
	out := filepath.Join(t.TempDir(), "notes.md")
	a.export(out)
	md, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(md), "## "+ch.Title) {
		t.Errorf("export has no heading for %q:\n%s", ch.Title, md)
	}
}
