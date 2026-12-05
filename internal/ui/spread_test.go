package ui

import (
	"os"
	"reflect"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

func TestPairPages(t *testing.T) {
	none := func(int) bool { return false }
	// cover alone, then 1|2, 3|4; the last page alone when it has no facing page
	if got, want := pairPages(6, none), []bool{false, true, false, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("6 pages: %v, want %v", got, want)
	}
	// a wide page (a scanned double page) stands alone and the pages
	// after it keep their sides: 4 alone, 5|6; with 3 wide, 4 has no
	// left page and is alone too
	wide := func(w ...int) func(int) bool {
		return func(i int) bool {
			for _, k := range w {
				if i == k {
					return true
				}
			}
			return false
		}
	}
	if got, want := pairPages(8, wide(4)), []bool{false, true, false, false, false, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("page 4 wide: %v, want %v", got, want)
	}
	if got, want := pairPages(8, wide(3)), []bool{false, true, false, false, false, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("page 3 wide: %v, want %v", got, want)
	}
	if got := pairPages(1, none); !reflect.DeepEqual(got, []bool{false}) {
		t.Errorf("1 page: %v", got)
	}
}

// TestSpreadLayout lays a real book out as spreads: the cover alone,
// facing pages in one row fitted to the window, page turns by spread,
// and selection on the right-hand page.
//
//	READER_TEST_PDF=/path/book.pdf go test ./internal/ui -run SpreadLayout -v
func TestSpreadLayout(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.PageCount() < 12 {
		t.Skip("needs a book of 12 pages or more")
	}
	r := render.New(doc, render.Style{}, func() {})
	h := &harness{t: t, v: NewViewer(doc, r), now: time.Unix(1000, 0)}
	defer func() { r.Close(); h.v.Close(); doc.Close() }()
	v := h.v
	v.SetSpread(true)
	v.GoToPage(9)
	h.frame()
	h.frame()

	if v.tops[0] == v.tops[1] {
		t.Error("the cover shares a row")
	}
	wide := func(i int) bool { s := doc.PageSize(i); return s.W > s.H }
	if !wide(9) && !wide(10) {
		if v.tops[9] != v.tops[10] {
			t.Fatalf("pages 10 and 11 are not side by side: tops %.0f, %.0f", v.tops[9], v.tops[10])
		}
		l, rr := v.pageRect(9), v.pageRect(10)
		if l.Max.X > rr.Min.X || rr.Min.X-l.Max.X > 2*spreadGutter {
			t.Errorf("facing pages at %v and %v", l, rr)
		}
		if l.Min.X < 0 || rr.Max.X > v.viewSize.X {
			t.Errorf("the spread %v–%v does not fit the window width %d", l, rr, v.viewSize.X)
		}
		if l.Dy() > v.viewSize.Y {
			t.Errorf("the spread is %d px tall in a %d px window", l.Dy(), v.viewSize.Y)
		}
		if got := v.CurrentPage(); got != 9 {
			t.Errorf("current page %d, want the left page 10", got+1)
		}
		// → turns the spread, ← comes back
		v.StepPage(1)
		h.frame()
		if got := v.CurrentPage(); got != 11 {
			t.Errorf("after →: page %d, want 12", got+1)
		}
		v.StepPage(-1)
		h.frame()
		if got := v.CurrentPage(); got != 9 {
			t.Errorf("after ←: page %d, want 10", got+1)
		}
		// a double-click on the right page selects a word there
		if l := v.TextLayout(10); l != nil && len(l.Chars) > 40 {
			k := -1
			for i := 20; i < len(l.Chars); i++ {
				if l.Chars[i].R >= 'a' && l.Chars[i].R <= 'z' && !l.Chars[i].Box.Empty() {
					k = i
					break
				}
			}
			if k >= 0 {
				p := h.screenPos(10, k)
				h.now = h.now.Add(time.Second)
				for range 2 {
					h.pointer(pointer.Press, p)
					h.pointer(pointer.Release, p)
				}
				if page, s, e, ok := v.Selection(); !ok || page != 10 || s > k || e <= k {
					t.Errorf("double-click on page 11 selected page %d [%d,%d) ok=%v, want the word at %d", page+1, s, e, ok, k)
				}
				if got := v.pageUnder(p.Add(f32.Pt(float32(-v.pageRect(10).Dx()), 0))); got != 9 {
					t.Errorf("a point on the left page maps to page %d", got+1)
				}
			}
		}
	}
	// off again: one column, fitted to the width
	v.SetSpread(false)
	h.frame()
	if v.tops[9] == v.tops[10] {
		t.Error("pages still side by side after turning the spread off")
	}
}
