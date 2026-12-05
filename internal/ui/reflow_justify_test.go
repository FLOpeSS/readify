package ui

import (
	"strings"
	"testing"

	"gioui.org/layout"

	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/reflow"
)

// TestReflowJustified sets the book justified and hyphenated and checks,
// in Gio's own shaper, that every line is the one the line breaker chose
// (the shaper wrapped none again), that justified lines reach the column's
// edge, and that a word broken across two lines is still one word to
// select, copy and highlight.
func TestReflowJustified(t *testing.T) {
	h := reflowHarness(t)
	a := h.a
	a.prefs.ReflowJustify, a.prefs.ReflowHyphens, a.prefs.ReflowIndent = true, true, true
	u := &a.book.reflow
	if a.bookLang() == "" {
		t.Skip("book language unknown: no hyphenation patterns")
	}

	type split struct{ block, lo, hi int } // a word broken over a line end
	var found *split
	var foundAt layout.Position // where the list was when it was found
	lines, justified := 0, 0
	for screen := 0; screen < 12 && (found == nil || lines < 40); screen++ {
		for range 2 {
			h.frame()
		}
		for i, sel := range u.sel.sels {
			sh, ok := u.sel.shown[i]
			if !ok || u.blocks[i].Kind != reflow.Paragraph {
				continue
			}
			shown := []rune(sh.t.Shown)
			want := strings.Split(sh.t.Shown, "\n")
			regs := sel.Regions(0, len(shown), nil)
			if len(regs) != len(want) {
				t.Fatalf("block %d: the shaper made %d lines of the %d set: %q", i, len(regs), len(want), sh.t.Shown)
			}
			lines += len(want)
			for k, rg := range regs[:len(regs)-1] {
				if gap := sh.key.width - rg.Bounds.Max.X; gap < 0 || gap > 6 {
					t.Errorf("block %d line %d ends %d px from the column's edge: %q", i, k, gap, want[k])
				}
				justified++
			}
			// a hyphen the breaker added: it maps to no rune of the book
			off := 0
			for _, l := range want[:len(want)-1] {
				off += len([]rune(l))
				if strings.HasSuffix(l, "-") && found == nil {
					at := sh.t.SrcAt(off - 1)
					if sh.t.SrcAt(off) == at { // the hyphen and the line end are both added
						src := []rune(u.blocks[i].Text)
						lo, hi := at, at
						for lo > 0 && isWordRune(src[lo-1]) {
							lo--
						}
						for hi < len(src) && isWordRune(src[hi]) {
							hi++
						}
						found = &split{i, lo, hi}
						foundAt = u.list.Position
					}
				}
				off++ // the line end
			}
		}
		a.reflowScroll(h.size.Y * 8 / 10)
	}
	if justified == 0 {
		t.Fatal("no justified line was laid out")
	}
	if found == nil {
		t.Fatalf("no word was hyphenated in %d lines", lines)
	}

	u.list.Position = foundAt
	for range 2 {
		h.frame()
	}
	// Select the broken word as a drag over both its halves would.
	blk := u.blocks[found.block]
	word := string([]rune(blk.Text)[found.lo:found.hi])
	sh := &u.sel.shown[found.block].t
	sel := u.sel.sels[found.block]
	sel.SetCaret(sh.ShownAt(found.lo), sh.ShownAt(found.hi))
	u.sel.selBlock = found.block
	if got := a.selectionText(); got != word {
		t.Errorf("copying the broken word gives %q, want %q", got, word)
	}
	id, ok := a.highlightSelection(library.ColorBlue)
	if !ok {
		t.Fatal("no highlight of the broken word")
	}
	if got := a.book.ann.byID[id].Text; strings.TrimSpace(got) != word {
		t.Errorf("highlight text %q, want %q", got, word)
	}
	h.frame()
	if r := a.markBounds(id); r.Empty() || r.Dy() < int(a.prefs.ReflowSize*a.prefs.ReflowLine) {
		t.Errorf("the highlight of %q should cover both lines, got %v", word, r)
	}
}

func isWordRune(r rune) bool { return r != ' ' && r != '\n' && !strings.ContainsRune(".,;:!?()«»\"'—–", r) }
