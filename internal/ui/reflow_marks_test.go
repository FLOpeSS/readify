package ui

import (
	"image"
	"strings"
	"testing"
	"time"
	"unicode"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/reflow"
)

func chars(s string) []pdf.Char {
	var out []pdf.Char
	for _, r := range s {
		out = append(out, pdf.Char{R: r})
	}
	return out
}

// TestAlignBlock: the reflowed text drops line-break hyphens, newlines and
// page furniture and adds spaces; every letter still finds its page char.
func TestAlignBlock(t *testing.T) {
	pages := map[int][]pdf.Char{
		4: chars("xx\r\nO Brás galgá\x02\r\n"),
		5: chars("12\r\nlo depois.\r\n"),
	}
	blk := reflow.Block{Text: "O Brás galgálo depois.", Spans: []reflow.Span{{Page: 4, Start: 4, End: 18}, {Page: 5, Start: 4, End: 15}}}
	src := alignBlock(blk, func(p int) []pdf.Char { return pages[p] })
	runes := []rune(blk.Text)
	for i, p := range src {
		if p.k < 0 {
			if runes[i] != ' ' {
				t.Errorf("rune %d %q has no source", i, runes[i])
			}
			continue
		}
		if got := pages[int(p.page)][p.k].R; got != runes[i] {
			t.Errorf("rune %d %q traced to %q (page %d char %d)", i, runes[i], got, p.page+1, p.k)
		}
	}
	// "galgálo" runs over the page break: two ranges.
	lo := strings.Index(blk.Text, "galgálo")
	lo = len([]rune(blk.Text[:lo]))
	rs := rangesOf(src, lo, lo+7)
	want := []pageRange{{4, 11, 16}, {5, 4, 6}}
	if len(rs) != 2 || rs[0] != want[0] || rs[1] != want[1] {
		t.Errorf("rangesOf(galgálo) = %v, want %v", rs, want)
	}
	// A highlight of "Brás galgá" on page 5 (index 4) is one run with its space.
	runs := runsOf(src, 4, 6, 16)
	if len(runs) != 1 || string(runes[runs[0][0]:runs[0][1]]) != "Brás galgá" {
		t.Errorf("runsOf = %v (%q)", runs, func() []string {
			var s []string
			for _, r := range runs {
				s = append(s, string(runes[r[0]:r[1]]))
			}
			return s
		}())
	}
}

// reflowHarness opens the test book in Reflow with the analysis done.
func reflowHarness(t *testing.T) *appHarness {
	t.Helper()
	h := newAppHarness(t)
	h.a.noMotion = true
	h.a.toggleReflow()
	for deadline := time.Now().Add(60 * time.Second); h.a.book.reflow.building && time.Now().Before(deadline); {
		h.a.pollReflow()
		time.Sleep(20 * time.Millisecond)
	}
	if !h.a.book.reflow.on {
		t.Skip("no text to reflow")
	}
	for range 3 {
		h.frame()
	}
	return h
}

// reflowWord finds a word of 6+ letters in a paragraph on screen and
// returns its centre on screen, its block and its rune range.
func reflowWord(t *testing.T, h *appHarness) (f32.Point, int, int, int) {
	t.Helper()
	u := &h.a.book.reflow
	for i := u.list.Position.First; i < len(u.blocks); i++ {
		top, ok := reflowBlockTop(u.list.Position, u.heights, i)
		sel := u.sel.sels[i]
		if !ok || sel == nil || u.blocks[i].Kind != reflow.Paragraph {
			continue
		}
		runes := []rune(u.blocks[i].Text)
		start := -1
		for k := 0; k <= len(runes); k++ {
			letter := k < len(runes) && unicode.IsLetter(runes[k])
			if letter && start < 0 {
				start = k
			}
			if !letter && start >= 0 {
				if k-start >= 6 {
					sh := &u.sel.shown[i].t
					regs := sel.Regions(sh.ShownAt(start), sh.ShownAt(k), nil)
					if len(regs) == 1 {
						r := regs[0].Bounds.Add(u.sel.origin[i]).Add(image.Pt(0, top))
						if r.Min.Y > 100 && r.Max.Y < h.size.Y-100 {
							c := r.Min.Add(r.Max).Div(2)
							return f32.Pt(float32(c.X), float32(c.Y)), i, start, k
						}
					}
				}
				start = -1
			}
		}
	}
	t.Skip("no word on screen")
	return f32.Point{}, 0, 0, 0
}

// TestReflowHighlight: a double-click on a word in Reflow selects it and
// shows the popup; a color makes an ordinary page highlight of that word,
// drawn in Reflow, and clicking it opens its popup.
func TestReflowHighlight(t *testing.T) {
	t.Run("spaced", func(t *testing.T) { testReflowHighlight(t, false, false) })
	t.Run("indented", func(t *testing.T) { testReflowHighlight(t, true, false) })
	t.Run("justified", func(t *testing.T) { testReflowHighlight(t, true, true) })
}

func testReflowHighlight(t *testing.T, indent, justify bool) {
	h := reflowHarness(t)
	a := h.a
	if indent || justify {
		a.prefs.ReflowIndent = indent
		a.prefs.ReflowJustify, a.prefs.ReflowHyphens = justify, justify
		for range 3 {
			h.frame()
		}
	}
	p, blk, lo, hi := reflowWord(t, h)
	word := string([]rune(a.book.reflow.blocks[blk].Text)[lo:hi])

	for range 2 {
		h.pointer(pointer.Press, p)
		h.pointer(pointer.Release, p)
	}
	if a.book.ann.popup != popupSelection {
		t.Fatalf("popup = %d after a double-click in Reflow, want the selection popup", a.book.ann.popup)
	}
	if got := a.selectionText(); got != word {
		t.Errorf("selection %q, want %q", got, word)
	}
	if a.selectionWord() == "" {
		t.Error("Define not offered for a word in Reflow")
	}
	if a.selectionBounds().Empty() {
		t.Error("no popup anchor for the Reflow selection")
	}

	id, ok := a.highlightSelection(library.ColorGreen)
	if !ok {
		t.Fatal("no highlight from the Reflow selection")
	}
	an := a.book.ann.byID[id]
	if strings.TrimSpace(an.Text) != word || an.Color != library.ColorGreen {
		t.Errorf("highlight text %q color %v, want %q green", an.Text, an.Color, word)
	}
	if a.hasSelection() {
		t.Error("the selection stayed after highlighting")
	}
	h.frame()
	r := a.markBounds(id)
	if r.Empty() {
		t.Fatal("the new highlight is not drawn in Reflow")
	}
	c := r.Min.Add(r.Max).Div(2)
	h.now = h.now.Add(time.Second) // a new click, not a third one
	h.pointer(pointer.Press, f32.Pt(float32(c.X), float32(c.Y)))
	h.pointer(pointer.Release, f32.Pt(float32(c.X), float32(c.Y)))
	if a.book.ann.popup != popupMark || a.book.ann.popupID != id {
		t.Errorf("click on the Reflow highlight: popup %d id %d, want its popup (%d)", a.book.ann.popup, a.book.ann.popupID, id)
	}
}
