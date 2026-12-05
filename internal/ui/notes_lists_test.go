package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/library"
)

// framer runs frames of the app through a router, as the window would;
// a frame can first execute commands such as a focus change.
func framer(a *App) (frame func(cmds ...input.Command), router *input.Router) {
	router = new(input.Router)
	var ops op.Ops
	frame = func(cmds ...input.Command) {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1100, 760)),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
		for _, c := range cmds {
			gtx.Execute(c)
		}
		a.frame(gtx)
		router.Frame(&ops)
	}
	return frame, router
}

func annColor(t *testing.T, a *App, path string, id int64) (library.Color, bool) {
	t.Helper()
	anns, err := a.db.Annotations(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, an := range anns {
		if an.ID == id {
			return an.Color, true
		}
	}
	return 0, false
}

// TestNotesTabGroupsFiltersAndActs: the Notes tab groups notes under
// their chapters, filters by color and words, and recolors and deletes
// in place (delete asks once more).
func TestNotesTabGroupsFiltersAndActs(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	b := a.book
	path := b.doc.Path
	chs := a.chapters()
	if len(chs) < 4 {
		t.Skip("needs a book with chapters")
	}
	h1 := addHighlight(t, a, chs[1].Page)
	h2 := addHighlight(t, a, chs[3].Page)
	a.prefs.TOCOpen, b.tab = true, 2
	frame, router := framer(a)
	frame()

	var heads []string
	for _, it := range a.notesItems() {
		if it.head != "" {
			heads = append(heads, it.head)
		}
	}
	if len(heads) != 2 {
		t.Fatalf("headings = %q, want the two chapters' names", heads)
	}

	// recolor the first green, then show only green
	actsFor(b.ann.notes.acts, h1.ID).colors[1].Click()
	frame()
	if c, _ := annColor(t, a, path, h1.ID); c != library.ColorGreen {
		t.Fatalf("color after recolor = %v, want green", c)
	}
	b.ann.notes.bar.colors[1].Click()
	frame()
	ids := func() (out []int64) {
		for _, it := range a.notesItems() {
			if it.head == "" {
				out = append(out, it.id)
			}
		}
		return out
	}
	if got := ids(); len(got) != 1 || got[0] != h1.ID {
		t.Errorf("green filter shows %v, want [%d]", got, h1.ID)
	}
	b.ann.notes.bar.colors[1].Click()
	frame()

	// words typed in the search box narrow the list
	b.ann.notes.bar.search.SetText("no such words here")
	frame()
	if got := ids(); len(got) != 0 {
		t.Errorf("search for absent words shows %v", got)
	}
	b.ann.notes.bar.search.SetText("")
	frame()

	// typing in the search box must not reach the reader's letter keys
	router.Queue(key.FocusEvent{Focus: false})
	frame()
	frame(key.FocusCmd{Tag: &b.ann.notes.bar.search})
	frame()
	if !router.Source().Focused(&b.ann.notes.bar.search) {
		t.Fatal("could not focus the notes search")
	}
	theme := a.theme()
	router.Queue(key.Event{Name: "D", State: key.Press})
	frame()
	if a.theme() != theme {
		t.Error("D typed in the notes search changed the theme")
	}

	n := actsFor(b.ann.notes.acts, h2.ID)
	n.del.Click()
	frame()
	if _, ok := annColor(t, a, path, h2.ID); !ok || !n.confirming {
		t.Fatal("delete should ask before deleting")
	}
	n.confirm.Click()
	frame()
	if _, ok := annColor(t, a, path, h2.ID); ok {
		t.Error("highlight still there after confirming delete")
	}
}

// TestHighlightsViewByBookAndEdit: the library's Highlights view groups by
// book and the chapters remembered when the book closed, filters by book,
// and edits a note in place.
func TestHighlightsViewByBookAndEdit(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	chs := a.chapters()
	if len(chs) < 3 {
		t.Skip("needs a book with chapters")
	}
	h := addHighlight(t, a, chs[2].Page)
	path := a.book.doc.Path
	a.closeBook() // remembers the chapters
	if saved, _ := a.db.Chapters(path); len(saved) == 0 {
		t.Fatal("closing the book did not remember its chapters")
	}
	// another book's highlight, never opened (no chapters known)
	other := "/nowhere/other.pdf"
	if _, err := a.db.AddAnnotation(library.Annotation{Path: other, Kind: library.AnnotHighlight, Page: 4, Start: 0, End: 3,
		Rects: []library.Rect{{X0: 0, Y0: 0, X1: 1, Y1: 1}}, Text: "outra", Color: library.ColorPink}); err != nil {
		t.Fatal(err)
	}

	v := a.libView
	v.view, v.dirty = viewHighlights, true
	frame, _ := framer(a)
	frame()
	if len(v.hl.rows) != 2 || len(v.hl.books) != 2 {
		t.Fatalf("rows %d, books %d; want 2 and 2", len(v.hl.rows), len(v.hl.books))
	}
	v.hl.btnMode[hlByBook].Click()
	frame()
	var books, heads int
	for _, it := range v.hl.items {
		switch {
		case it.book != nil:
			books++
		case it.head != "":
			heads++
			if it.head != chs[2].Title && it.head != "" {
				t.Errorf("chapter heading %q, want %q", it.head, chs[2].Title)
			}
		}
	}
	if books != 2 || heads != 1 {
		t.Errorf("by book: %d book headings and %d chapter headings, want 2 and 1", books, heads)
	}

	var pill *hlBook
	for _, bk := range v.hl.books {
		if bk.path == other {
			pill = bk
		}
	}
	pill.pill.Click()
	frame()
	for _, it := range v.hl.items {
		if it.row != nil && it.row.ann.Path != other {
			t.Errorf("book filter shows a highlight of %s", it.row.ann.Path)
		}
	}
	pill.pill.Click() // again: every book
	frame()

	actsFor(v.hl.acts, h.ID).edit.Click()
	frame()
	if v.hl.editID != h.ID {
		t.Fatal("edit did not open the note editor")
	}
	v.hl.noteEd.SetText("  written in the library  ")
	v.hl.btnSave.Click()
	frame()
	frame()
	if got := savedNote(t, a, path, h.ID); got != "written in the library" {
		t.Errorf("note = %q", got)
	}
	if v.hl.editID != 0 {
		t.Error("the editor stayed open after saving")
	}
}
