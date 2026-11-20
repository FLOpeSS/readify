package ui

import (
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
	"github.com/sneto/reader/internal/speech"
)

func openViewer(t *testing.T, minPages int) *harness {
	t.Helper()
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.PageCount() < minPages {
		doc.Close()
		t.Skipf("needs a PDF with at least %d pages", minPages)
	}
	r := render.New(doc, render.Style{}, func() {})
	h := &harness{t: t, v: NewViewer(doc, r), now: time.Unix(1000, 0)}
	t.Cleanup(func() { r.Close(); h.v.Close(); doc.Close() })
	return h
}

// TestReadAloudText checks what read-aloud would say on real pages: no
// running header or page number, sentences flowing across pages.
func TestReadAloudText(t *testing.T) {
	h := openViewer(t, 13)
	src := &bookSpeech{v: h.v, pages: h.v.doc.PageCount()}

	first, ok := src.firstFrom(10, 0)
	if !ok {
		t.Fatal("no sentence on page 11")
	}
	text := src.Text(first)
	t.Logf("first sentence on page 11: %q", text)
	if strings.Contains(text, "MEMÓRIAS PÓSTUMAS") || strings.HasPrefix(text, "11") {
		if strings.Contains(text, "superficial") { // the Brás Cubas test book
			t.Errorf("running header or page number would be read aloud: %q", text)
		}
	}

	// Walk to the next page and back.
	r := first
	pages := map[int]bool{}
	for i := 0; i < 40; i++ {
		next, ok := src.Next(r)
		if !ok {
			break
		}
		if next.Page < r.Page || (next.Page == r.Page && next.Start < r.End) {
			t.Fatalf("Next went backwards: %+v -> %+v", r, next)
		}
		r = next
		pages[r.Page] = true
		if strings.Contains(src.Text(r), "MEMÓRIAS PÓSTUMAS DE BRÁS CUBAS") {
			t.Errorf("header read aloud on page %d: %q", r.Page+1, src.Text(r))
		}
		if r.Page > 11 {
			t.Logf("first sentence on page %d: %q", r.Page+1, src.Text(r))
			break
		}
	}
	if !pages[11] {
		t.Error("never reached the next page")
	}
	prev, ok := src.Prev(r)
	if !ok || prev.Page != 11-1 && prev.Page != 11 {
		t.Errorf("Prev from %+v = %+v %v", r, prev, ok)
	}
	var _ speech.Source = src
}

func TestRulerAndHistory(t *testing.T) {
	h := openViewer(t, 13)
	h.v.SetPosition(10, 0)
	h.frame()
	h.v.TextLayout(10)
	h.v.TextLayout(11)

	h.v.Ruler = true
	h.v.MoveRuler(1)
	start := h.v.rulerLine
	h.v.MoveRuler(1)
	h.v.MoveRuler(1)
	if h.v.rulerPage != 10 || h.v.rulerLine != start+2 {
		t.Errorf("ruler at page %d line %d, want page 11 line %d", h.v.rulerPage+1, h.v.rulerLine, start+2)
	}
	for i := 0; i < 200 && h.v.rulerPage == 10; i++ {
		h.v.MoveRuler(1)
	}
	if h.v.rulerPage != 11 || h.v.rulerLine != 0 {
		t.Errorf("ruler should continue on the next page at line 0, got page %d line %d", h.v.rulerPage+1, h.v.rulerLine)
	}
	h.frame() // draws the ruler without panicking

	// Jumps past the end (a broken link) must not crash.
	h.v.JumpTo(h.v.doc.PageCount()+5, 0.5)
	h.v.Back()

	// Back / forward
	far := min(40, h.v.doc.PageCount()-1)
	h.v.SetPosition(3, 0.2)
	h.v.JumpTo(far, 0.5)
	if p, _ := h.v.Position(); p != far {
		t.Fatalf("jump went to page %d", p+1)
	}
	if !h.v.Back() {
		t.Fatal("Back failed")
	}
	if p, f := h.v.Position(); p != 3 || f != 0.2 {
		t.Errorf("Back returned to page %d frac %.2f, want page 4 frac 0.20", p+1, f)
	}
	if !h.v.Forward() {
		t.Fatal("Forward failed")
	}
	if p, _ := h.v.Position(); p != far {
		t.Errorf("Forward went to page %d", p+1)
	}
}

func TestBlankPageNumbers(t *testing.T) {
	cases := []struct {
		in, want string
		page     int
	}{
		{"3 de julho de 1890, cheguei.", "3 de julho de 1890, cheguei.", 7},  // part of the text
		{"Era o ano de\r\n1984", "Era o ano de\r\n1984", 9},                  // a year alone on the last line stays
		{"11 superficial, isso é o que", "   superficial, isso é o que", 11}, // equals the page number
		{"texto do fim.\r\n42\r\n", "texto do fim.\r\n  \r\n", 42},           // page number alone at the end
		{"  7\r\nComeço do capítulo", "   \r\nComeço do capítulo", 99},       // alone on its line
	}
	for _, c := range cases {
		r := []rune(c.in)
		blankPageNumbers(r, c.page)
		if got := string(r); got != c.want {
			t.Errorf("blankPageNumbers(%q, %d) = %q, want %q", c.in, c.page, got, c.want)
		}
	}
}

// TestDefineTwiceQuickly: a second lookup started before the first one
// returns must still deliver its result (the card must not stay on
// "Looking up…").
func TestDefineTwiceQuickly(t *testing.T) {
	h := openViewer(t, 1)
	a := &App{msgCh: make(chan string, 4)}
	a.book = &book{doc: h.v.doc, r: h.v.r, viewer: h.v}
	c := &a.book.comfort
	c.langDone, c.lang = true, "pt"
	// No dictionaries at all: lookups return quickly, without the network.
	dictOnce.Do(func() {})
	saved := dicts
	dicts = nil
	defer func() { dicts = saved }()

	for round := 0; round < 50; round++ {
		a.define("primeira", image.Rect(0, 0, 10, 10))
		a.define("segunda", image.Rect(0, 0, 10, 10))
		deadline := time.Now().Add(2 * time.Second)
		for c.defBusy && time.Now().Before(deadline) {
			a.pollDefinition()
			time.Sleep(time.Millisecond)
		}
		if c.defBusy || c.defWord != "segunda" {
			t.Fatalf("round %d: second lookup never finished: busy=%v word=%q", round, c.defBusy, c.defWord)
		}
	}
}

// TestJumpLandsBelowTopBar: a page jump puts the page's top edge below the
// top bar drawn over the pages, also when requested before the first
// layout (opening a book at a search result).
func TestJumpLandsBelowTopBar(t *testing.T) {
	h := openViewer(t, 20)
	h.v.PadTop, h.v.PadBottom = 48, 38
	h.v.GoToPage(12) // before any layout: sizes unknown
	h.frame()
	if top := h.v.pageRect(12).Min.Y; top < 48 {
		t.Errorf("page 13 starts at y=%d, under the 48px top bar", top)
	}
	h.v.GoToPage(5)
	h.frame()
	if top := h.v.pageRect(5).Min.Y; top < 48 || top > 48+20 {
		t.Errorf("page 6 starts at y=%d, want just below the top bar", top)
	}
	// Space moves by the uncovered height only: the line that was at the
	// bottom edge of the visible area stays on screen.
	before := h.v.scrollY()
	h.v.PageStep(1)
	if step := h.v.scrollY() - before; step > float64(1000-48-38) {
		t.Errorf("page step %.0f px is more than the visible height", step)
	}
}
