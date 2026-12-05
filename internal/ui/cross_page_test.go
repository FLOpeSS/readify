package ui

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pdf"
)

// breakOnScreen scrolls to a page break whose last word above and first
// word below both fit on screen. It returns the page before the break,
// the first char of that last word, the end of that first word, and
// their boxes on screen.
func breakOnScreen(t *testing.T, h *appHarness) (p, ws, we int, from, to image.Rectangle) {
	t.Helper()
	v := h.a.book.viewer
	st := v.r.Style()
	v.ZoomBy(0.5) // margins leave too big a gap at fit width in a short window
	h.frame()
	for p = v.CurrentPage(); p+1 < h.a.book.doc.PageCount() && p < v.CurrentPage()+40; p++ {
		l0, l1 := v.TextLayout(p), v.TextLayout(p+1)
		if l0 == nil || l1 == nil {
			continue
		}
		ws, we = -1, -1
		for k := len(l0.Chars) - 1; k > 0 && ws < 0; k-- {
			if s, e := l0.WordAt(k); e-s >= 3 && len(l0.Rects(s, s+1)) > 0 {
				ws = s
			}
		}
		for k := 0; k < len(l1.Chars) && we < 0; k++ {
			if s, e := l1.WordAt(k); e-s >= 3 && len(l1.Rects(e-1, e)) > 0 && sideBySide(l1.Chars[s:e]) {
				we = e
			}
		}
		if ws < 0 || we < 0 {
			continue
		}
		v.GoToPage(p)
		h.frame()
		from = v.normToView(p, l0.Rects(ws, ws+1)[0], st)
		v.ScrollBy(0, float64(from.Min.Y-200))
		for range 3 {
			h.frame()
		}
		from = v.normToView(p, l0.Rects(ws, ws+1)[0], st)
		to = v.normToView(p+1, l1.Rects(we-1, we)[0], st)
		if from.Min.Y > 80 && to.Max.Y < h.size.Y-80 {
			return
		}
	}
	t.Skip("no page break fits on screen")
	return
}

// sideBySide reports whether a word's letters follow each other left to
// right (a poor OCR layer can stack them at one place, where no pointer
// can pick one).
func sideBySide(cs []pdf.Char) bool {
	for i := 1; i < len(cs); i++ {
		if cs[i].Box.X0 < cs[i-1].Box.X1-0.001 {
			return false
		}
	}
	return true
}

// TestSelectAcrossPageBreak: a drag from the last line of a page to the
// first line of the next selects both parts, offers the popup, and makes a
// highlight on each page.
func TestSelectAcrossPageBreak(t *testing.T) {
	h := newAppHarness(t)
	a := h.a
	v := a.book.viewer
	p, ws, we, from, to := breakOnScreen(t, h)
	mid := func(r image.Rectangle, x int) f32.Point { return f32.Pt(float32(x), float32((r.Min.Y+r.Max.Y)/2)) }
	h.pointer(pointer.Press, mid(from, from.Min.X+1))
	h.pointer(pointer.Move, f32.Pt(float32(from.Max.X+20), float32((from.Max.Y+to.Min.Y)/2))) // across the gap
	// just past the word's last letter (OCR letter boxes are uneven)
	h.pointer(pointer.Move, mid(to, to.Max.X+1))
	h.pointer(pointer.Release, mid(to, to.Max.X+1))

	rs := v.SelectionRanges()
	if len(rs) != 2 || rs[0].Page != p || rs[1].Page != p+1 || rs[0].Start != ws || rs[1].Start != 0 || rs[1].End != we {
		t.Fatalf("selection %v, want page %d from char %d and page %d up to char %d", rs, p, ws, p+1, we)
	}
	if a.book.ann.popup != popupSelection {
		t.Error("no popup after the drag across pages")
	}
	if _, ok := a.highlightSelection(library.ColorBlue); !ok {
		t.Fatal("no highlight")
	}
	pages := map[int]bool{}
	for _, an := range a.book.ann.annots {
		if an.Kind == library.AnnotHighlight {
			pages[an.Page] = true
		}
	}
	if !pages[p] || !pages[p+1] {
		t.Errorf("highlights on pages %v, want %d and %d (0-based)", pages, p, p+1)
	}
}
