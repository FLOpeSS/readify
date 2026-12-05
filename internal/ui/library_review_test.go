package ui

import "testing"

// TestReviewView: the Review view shows five of the highlights, the same
// on a reload, and a click opens the book at the one clicked.
func TestReviewView(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	for _, p := range []int{3, 8, 12, 20, 30, 40, 50} {
		addHighlight(t, a, p)
	}
	a.closeBook()
	v := a.libView
	frame, _ := framer(a)
	frame()
	if len(v.review.rows) != 0 {
		t.Fatal("picks made before the view was opened")
	}
	v.btnReview.Click()
	frame()
	frame()
	if v.view != viewReview || len(v.review.rows) != reviewPerDay {
		t.Fatalf("view %d with %d picks, want Review with %d", v.view, len(v.review.rows), reviewPerDay)
	}
	first := v.review.rows[0].ann
	v.dirty = true
	frame()
	if got := v.review.rows[0].ann.ID; got != first.ID {
		t.Errorf("picks changed on a reload: %d, then %d", first.ID, got)
	}
	if v.review.rows[0].title == "" || v.review.rows[0].page == "" {
		t.Error("a pick has no book title or page")
	}
	v.review.rows[0].click.Click()
	frame()
	if a.book == nil {
		t.Fatal("clicking a pick did not open its book")
	}
	if got := a.book.viewer.CurrentPage(); got != first.Page {
		t.Errorf("opened at page %d, want the highlight's %d", got+1, first.Page+1)
	}
}
