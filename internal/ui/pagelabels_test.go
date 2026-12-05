package ui

import (
	"bytes"
	"fmt"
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
	"gioui.org/widget"

	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/state"
)

// writeLabeledPDF writes 8 blank pages printed i, ii, iii, 1, 2, 3, A-1, A-2.
func writeLabeledPDF(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), s)
	}
	const n = 8
	b.WriteString("%PDF-1.4\n")
	kids := ""
	for i := range n {
		kids += fmt.Sprintf("%d 0 R ", 3+i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R /PageLabels << /Nums [0 << /S /r >> 3 << /S /D >> 6 << /S /D /P (A-) >>] >> >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, n))
	for range n {
		obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] >>")
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	path := filepath.Join(t.TempDir(), "labeled.pdf")
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// newBareApp is newTestApp without a test book.
func newBareApp(t *testing.T) *App {
	t.Helper()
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
	a.pageEd = widget.Editor{SingleLine: true, Submit: true} // as Run sets it
	a.lib = librarian.New(db, func() {})
	a.libView = newLibraryView(a)
	t.Cleanup(func() { a.closeBookWait(); a.lib.Close(); db.Close() })
	return a
}

// TestPrintedPageNumbers: a book with page labels shows and exports the
// numbers it prints, and Go to page takes them.
func TestPrintedPageNumbers(t *testing.T) {
	a := newBareApp(t)
	path := writeLabeledPDF(t)
	a.openAt(path, 4)
	if a.book == nil {
		t.Fatal("the book did not open")
	}
	if got := a.pageName(4); got != "2" {
		t.Errorf("page 5 is named %q, want its printed 2", got)
	}
	if got := pageBoxSuffix(a.book.doc.PageLabels(), 4, 8); got != "(5 of 8)" {
		t.Errorf("page box suffix = %q", got)
	}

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
	if got := a.pageEd.Text(); got != "2" {
		t.Errorf("page box shows %q, want the printed 2", got)
	}
	goTo := func(s string) {
		router.Queue(key.Event{Name: "G", Modifiers: key.ModShortcut, State: key.Press})
		frame()
		frame()
		router.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 0}, Text: s})
		frame()
		router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
		frame()
		frame()
	}
	for _, c := range []struct {
		typed string
		page  int
	}{{"ii", 1}, {"A-1", 6}, {"3", 5}, {"8", 7}} {
		goTo(c.typed)
		if got := a.book.viewer.CurrentPage(); got != c.page {
			t.Errorf("Go to %q went to page %d, want %d", c.typed, got+1, c.page+1)
		}
	}

	// Notes export cites the printed page.
	if _, err := a.db.AddAnnotation(library.Annotation{Path: a.book.doc.Path, Kind: library.AnnotBookmark, Page: 1, Start: -1, End: -1}); err != nil {
		t.Fatal(err)
	}
	a.loadAnnots()
	out := filepath.Join(t.TempDir(), "notes.md")
	a.export(out)
	md, _ := os.ReadFile(out)
	if !strings.Contains(string(md), "- p. ii") {
		t.Errorf("export cites pages by place, want printed numbers:\n%s", md)
	}
	// The Highlights view, with no book open, knows them too.
	if got := loadLabels(a.book.doc.Path).Name(6); got != "A-1" {
		t.Errorf("saved label of page 7 = %q, want A-1", got)
	}
}

// TestNoLabelsUnchanged: a book without labels shows plain page numbers.
func TestNoLabelsUnchanged(t *testing.T) {
	a := newBareApp(t)
	path := writeTestPDF(t, [][2]float64{{300, 400}, {300, 400}, {300, 400}})
	a.openAt(path, 1)
	if got := a.pageName(1); got != "2" {
		t.Errorf("page 2 is named %q", got)
	}
	if got := pageBoxSuffix(a.book.doc.PageLabels(), 1, 3); got != "of 3" {
		t.Errorf("page box suffix = %q, want of 3", got)
	}
	if loadLabels(a.book.doc.Path) != nil {
		t.Error("labels saved for a book without them")
	}
}
