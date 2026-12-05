package ui

import (
	"image"
	"testing"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/library"
)

func keyGtx() layout.Context {
	var ops op.Ops
	return layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(900, 700)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
}

func press(name key.Name, mods key.Modifiers) key.Event {
	return key.Event{Name: name, Modifiers: mods, State: key.Press}
}

// TestHighlightKeys: with a selection, 1–5 highlight in that color and H
// uses the last color; on a highlight, a number recolors it and Del
// deletes it; Ctrl+Z puts it back as it was.
func TestHighlightKeys(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	path := a.book.doc.Path
	p := a.book.viewer.CurrentPage()
	for {
		if p >= a.book.doc.PageCount() {
			t.Skip("no page with enough text")
		}
		if l := a.book.viewer.TextLayout(p); l != nil && len(l.Chars) >= 80 && len(l.Rects(40, 50)) > 0 && len(l.Rects(60, 70)) > 0 {
			break
		}
		p++
	}
	hl := addHighlight(t, a, p) // yellow, chars 10–30
	gtx := keyGtx()
	v, u := a.book.viewer, &a.book.ann

	// 3 on a new selection: blue, and blue becomes the last color.
	v.selPage, v.selA, v.selF, v.hasSel = hl.Page, 40, 50, true
	if !a.highlightKey(gtx, press("3", 0)) {
		t.Fatal("3 with a selection not handled")
	}
	if v.hasSel {
		t.Error("the selection stayed after highlighting")
	}
	// H on another selection uses blue.
	v.selPage, v.selA, v.selF, v.hasSel = hl.Page, 60, 70, true
	a.highlightKey(gtx, press("H", 0))
	var blue int
	for _, an := range u.annots {
		if an.Kind == library.AnnotHighlight && an.Color == library.ColorBlue {
			blue++
		}
	}
	if blue != 2 {
		t.Errorf("%d blue highlights after 3 and H, want 2", blue)
	}

	// 2 on the first highlight's popup: green.
	u.popup, u.popupID = popupMark, hl.ID
	a.highlightKey(gtx, press("2", 0))
	if c := u.byID[hl.ID].Color; c != library.ColorGreen {
		t.Errorf("color after 2 = %v, want green", c)
	}
	created := u.byID[hl.ID].Created

	// Del, then Ctrl+Z.
	u.popup, u.popupID = popupMark, hl.ID
	a.highlightKey(gtx, press(key.NameDeleteForward, 0))
	if _, ok := u.byID[hl.ID]; ok {
		t.Fatal("Del did not delete the highlight")
	}
	if a.undo == nil {
		t.Fatal("no undo offered after deleting")
	}
	a.highlightKey(gtx, press("Z", ctrlMod))
	got, ok := u.byID[hl.ID]
	if !ok || got.Color != library.ColorGreen || !got.Created.Equal(created) {
		t.Errorf("after Ctrl+Z: %+v (found %v), want the green highlight back with its time", got, ok)
	}
	if n := savedNote(t, a, path, hl.ID); n != hl.Note {
		t.Errorf("note after undo = %q", n)
	}
	if a.highlightKey(gtx, press("H", 0)) {
		t.Error("H without a selection or popup was taken")
	}
}

// TestHighlightOverlapMerges: picking a color on words inside a highlight
// recolors it, and a selection reaching past it grows it into one
// highlight that keeps the note; nothing piles up.
func TestHighlightOverlapMerges(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	hl := addHighlight(t, a, a.book.viewer.CurrentPage()) // chars 10–30
	if err := a.db.UpdateAnnotation(hl.ID, "keep me", hl.Color); err != nil {
		t.Fatal(err)
	}
	a.loadAnnots()
	count := func() (n int, only library.Annotation) {
		for _, an := range a.book.ann.annots {
			if an.Kind == library.AnnotHighlight {
				n++
				only = an
			}
		}
		return
	}
	v := a.book.viewer

	v.selPage, v.selA, v.selF, v.hasSel = hl.Page, 14, 20, true
	id, _ := a.highlightSelection(library.ColorPink)
	if n, an := count(); n != 1 || id != hl.ID || an.Color != library.ColorPink {
		t.Errorf("inside: %d highlights, id %d (want %d), color %v; want one pink", n, id, hl.ID, an.Color)
	}

	v.selPage, v.selA, v.selF, v.hasSel = hl.Page, 25, 45, true
	a.highlightSelection(library.ColorGreen)
	n, an := count()
	if n != 1 || an.Start != 10 || an.End != 45 || an.Note != "keep me" || an.Color != library.ColorGreen {
		t.Errorf("overlap: %d highlights, last %d–%d %v note %q; want one green 10–45 with the note", n, an.Start, an.End, an.Color, an.Note)
	}
}

// TestEscSavesNote: Esc keeps what was typed; Cancel throws it away.
func TestEscSavesNote(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	path := a.book.doc.Path
	hl := addHighlight(t, a, a.book.viewer.CurrentPage())
	u := &a.book.ann
	u.noteFor = hl.ID
	u.noteEd.SetText("written, then Esc")
	a.dismissNote()
	if u.noteFor != 0 {
		t.Error("Esc left the editor open")
	}
	if got := savedNote(t, a, path, hl.ID); got != "written, then Esc" {
		t.Errorf("note after Esc = %q", got)
	}
}
