package ui

import (
	"testing"

	"gioui.org/io/key"
)

// TestStepChapter: ] and [ move through the chapters in both views.
func TestStepChapter(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	chs := a.chapters()
	if len(chs) < 4 {
		t.Skip("needs a book with chapters")
	}
	mid := chs[len(chs)/2]
	a.goToChapter(mid.Page)
	a.stepChapter(1)
	if got := a.book.viewer.CurrentPage(); got <= mid.Page {
		t.Errorf("] from chapter at page %d went to page %d", mid.Page+1, got+1)
	}
	a.goToChapter(mid.Page)
	a.stepChapter(-1)
	if got := a.book.viewer.CurrentPage(); got >= mid.Page {
		t.Errorf("[ from chapter at page %d went to page %d", mid.Page+1, got+1)
	}

	h := reflowHarness(t)
	u := &h.a.book.reflow
	h.a.goToChapter(mid.Page)
	h.frame()
	h.frame()
	from := u.top
	h.router.Queue(key.Event{Name: "]", State: key.Press})
	h.frame()
	h.frame()
	if u.top <= from || u.blocks[u.top].Kind != 1 {
		t.Errorf("] in Reflow: top block %d (from %d), want a later heading", u.top, from)
	}
}
