package ui

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// wordOnScreen returns the centre of a word of 5+ letters near the middle
// of the current page, in window coordinates (the viewer starts at 0,0
// when the contents are closed).
func wordOnScreen(t *testing.T, h *appHarness) (f32.Point, int, int) {
	t.Helper()
	v := h.a.book.viewer
	page := v.CurrentPage()
	l := v.TextLayout(page)
	if l == nil {
		t.Skip("no text layout on the current page")
	}
	for k := len(l.Chars) / 3; k < len(l.Chars); {
		s, e := l.WordAt(k)
		if e-s >= 5 {
			r := v.normToView(page, l.Rects(s, e)[0], v.r.Style())
			if r.Min.Y > 80 && r.Max.Y < h.size.Y-80 {
				c := r.Min.Add(r.Max).Div(2)
				return f32.Pt(float32(c.X), float32(c.Y)), s, e
			}
		}
		k = max(e, k+1)
	}
	t.Skip("no word on screen")
	return f32.Point{}, 0, 0
}

func (h *appHarness) pointer(k pointer.Kind, p f32.Point) {
	h.router.Queue(pointer.Event{Kind: k, Position: p, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Time: time.Duration(h.now.UnixNano())})
	h.frame()
}

// TestSelectionPopupShowsAtOnce: the popup (colors, Note, Copy, Define)
// must show in the frame that handles the release. It used to wait for
// the next frame, which only came when the mouse moved again, so with a
// still hand it did not show at all.
func TestSelectionPopupShowsAtOnce(t *testing.T) {
	t.Run("double-click", func(t *testing.T) {
		h := newAppHarness(t)
		p, _, _ := wordOnScreen(t, h)
		for range 2 {
			h.pointer(pointer.Press, p)
			h.pointer(pointer.Release, p)
		}
		if h.a.book.ann.popup != popupSelection {
			t.Fatalf("popup = %d after a double-click, want the selection popup", h.a.book.ann.popup)
		}
		if h.a.selectionWord() == "" {
			t.Error("a double-clicked word should offer Define")
		}
	})
	t.Run("drag", func(t *testing.T) {
		h := newAppHarness(t)
		p, _, _ := wordOnScreen(t, h)
		h.pointer(pointer.Press, p.Sub(f32.Pt(20, 0)))
		h.pointer(pointer.Move, p)
		h.pointer(pointer.Move, p.Add(f32.Pt(40, 0)))
		h.pointer(pointer.Release, p.Add(f32.Pt(40, 0)))
		if h.a.book.ann.popup != popupSelection {
			t.Fatalf("popup = %d after a drag, want the selection popup", h.a.book.ann.popup)
		}
	})
}
