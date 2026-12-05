package ui

import (
	"image"
	"image/color"
	"strings"
	"unicode"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/reflow"
)

// Reflow selection and marks. Each paragraph is selectable text; every
// rune of it is traced back to the page char it came from, so a
// selection becomes ordinary page highlights (shown in both views), and
// highlights, the sentence read aloud and Define work in Reflow too.

// srcPos is the page char a reflowed rune came from; k < 0 for a space
// the reflow added.
type srcPos struct{ page, k int32 }

// pageRange is chars [Start, End) of a page.
type pageRange struct{ Page, Start, End int }

type reflowSel struct {
	sels     map[int]*widget.Selectable // per block laid out
	src      map[int][]srcPos           // per block, built on first use
	origin   map[int]image.Point        // text's top-left inside its block
	shown    map[int]*shownText         // each block as shown: indent, line ends, hyphens
	selBlock int                        // block holding the selection, -1 none
	ptrTag   tag
	release  *f32.Point // a release to act on after the text is laid out

	// drawn this frame, in the reflow area's coordinates
	pending    []blockRect // mark rects relative to their block's text
	markScreen map[int64]image.Rectangle
	selScreen  image.Rectangle
}

type blockRect struct {
	block int
	id    int64
	r     image.Rectangle
}

func (s *reflowSel) reset() {
	*s = reflowSel{selBlock: -1}
}

// alignBlock traces each rune of a block's text to its page char. The
// text was built from those chars in order, minus spaces, line-break
// hyphens and dropped page furniture, so a greedy forward match finds
// them; a rune with no match nearby takes its neighbour's place.
func alignBlock(blk reflow.Block, chars func(page int) []pdf.Char) []srcPos {
	type src struct {
		pos srcPos
		r   rune
	}
	var from []src
	for _, sp := range blk.Spans {
		cs := chars(sp.Page)
		for k := sp.Start; k < sp.End && k < len(cs); k++ {
			if r := cs[k].R; !unicode.IsSpace(r) {
				from = append(from, src{srcPos{int32(sp.Page), int32(k)}, r})
			}
		}
	}
	runes := []rune(blk.Text)
	out := make([]srcPos, len(runes))
	j := 0
	last := srcPos{-1, -1}
	for i, r := range runes {
		if unicode.IsSpace(r) {
			out[i] = srcPos{-1, -1}
			continue
		}
		found := -1
		for t := j; t < len(from) && t < j+48; t++ {
			if from[t].r == r {
				found = t
				break
			}
		}
		switch {
		case found >= 0:
			last, j = from[found].pos, found+1
		case j < len(from):
			last = from[j].pos // unmatched (e.g. a changed glyph): stay in step
		}
		out[i] = last
	}
	return out
}

// rangesOf turns runes [lo, hi) of a block into page char ranges, one per
// page, in page order.
func rangesOf(src []srcPos, lo, hi int) []pageRange {
	var out []pageRange
	for i := max(lo, 0); i < hi && i < len(src); i++ {
		p := src[i]
		if p.k < 0 {
			continue
		}
		n := len(out)
		if n == 0 || out[n-1].Page != int(p.page) {
			out = append(out, pageRange{int(p.page), int(p.k), int(p.k) + 1})
			continue
		}
		out[n-1].Start = min(out[n-1].Start, int(p.k))
		out[n-1].End = max(out[n-1].End, int(p.k)+1)
	}
	return out
}

// runsOf returns the rune runs of a block that show chars [s, e) of a
// page. A space belongs to a run when the runes on both sides do.
func runsOf(src []srcPos, page, s, e int) [][2]int {
	in := func(i int) bool {
		p := src[i]
		return p.k >= 0 && int(p.page) == page && int(p.k) >= s && int(p.k) < e
	}
	var runs [][2]int
	start := -1
	for i := range src {
		ok := in(i)
		if !ok && src[i].k < 0 && start >= 0 && i+1 < len(src) && in(i+1) {
			ok = true // a space inside the range
		}
		switch {
		case ok && start < 0:
			start = i
		case !ok && start >= 0:
			runs = append(runs, [2]int{start, i})
			start = -1
		}
	}
	if start >= 0 {
		runs = append(runs, [2]int{start, len(src)})
	}
	return runs
}

// blockOverlaps reports whether a block shows any of chars [s, e) of page.
func blockOverlaps(blk reflow.Block, page, s, e int) bool {
	for _, sp := range blk.Spans {
		if sp.Page == page && sp.Start < e && s < sp.End {
			return true
		}
	}
	return false
}

func (a *App) reflowSrc(i int) []srcPos {
	u := &a.book.reflow
	if u.sel.src == nil {
		u.sel.src = map[int][]srcPos{}
	}
	if s, ok := u.sel.src[i]; ok {
		return s
	}
	v := a.book.viewer
	s := alignBlock(u.blocks[i], func(page int) []pdf.Char {
		if l := v.TextLayout(page); l != nil {
			return l.Chars
		}
		return nil
	})
	u.sel.src[i] = s
	return s
}

func (a *App) reflowSelectable(i int) *widget.Selectable {
	u := &a.book.reflow.sel
	if u.sels == nil {
		u.sels = map[int]*widget.Selectable{}
	}
	s := u.sels[i]
	if s == nil {
		s = &widget.Selectable{PaintSelectionWhenUnfocused: true}
		u.sels[i] = s
	}
	return s
}

// reflowMarkColor is a highlight under reflowed text. The ink is drawn on
// top, so the fill can be stronger than on a page image.
func reflowMarkColor(c library.Color) color.NRGBA {
	col := swatch(c)
	col.A = 95
	return col
}

// drawReflowMarks paints the highlights and the sentence read aloud that
// fall in block i, behind its text. sel has been laid out, so its
// regions are current; positions are relative to the text.
func (a *App) drawReflowMarks(gtx layout.Context, i int, sel *widget.Selectable, accent color.NRGBA) {
	b := a.book
	u := &b.reflow
	blk := u.blocks[i]
	var src []srcPos
	srcFor := func() []srcPos {
		if src == nil {
			src = a.reflowSrc(i)
		}
		return src
	}
	var regs []widget.Region
	shown := &u.sel.shown[i].t
	fill := func(runs [][2]int, col color.NRGBA, id int64) {
		for _, run := range runs {
			regs = sel.Regions(shown.ShownAt(run[0]), shown.ShownAt(run[1]), regs[:0])
			for _, rg := range regs {
				r := rg.Bounds
				// a little less than the line box, so marked lines don't merge
				r.Min.Y += r.Dy() / 7
				r.Max.Y -= r.Dy() / 14
				paint.FillShape(gtx.Ops, col, clip.UniformRRect(r, gtx.Dp(2)).Op(gtx.Ops))
				if id != 0 {
					u.sel.pending = append(u.sel.pending, blockRect{i, id, r})
				}
			}
		}
	}
	for _, an := range b.ann.annots {
		if an.Kind != library.AnnotHighlight || !blockOverlaps(blk, an.Page, an.Start, an.End) {
			continue
		}
		fill(runsOf(srcFor(), an.Page, an.Start, an.End), reflowMarkColor(an.Color), an.ID)
	}
	if v := b.viewer; v.speakOn && blockOverlaps(blk, v.speakPage, v.speakS, v.speakE) {
		tint := accent
		tint.A = 45
		fill(runsOf(srcFor(), v.speakPage, v.speakS, v.speakE), tint, 0)
	}
}

// reflowBlockTop is the y of block i's top in the reflow area, from the
// heights laid out this frame; ok is false when it was not laid out.
func reflowBlockTop(pos layout.Position, heights map[int]int, i int) (int, bool) {
	if i < pos.First {
		return 0, false
	}
	y := -pos.Offset
	for k := pos.First; k < i; k++ {
		h, ok := heights[k]
		if !ok {
			return 0, false
		}
		y += h
	}
	_, ok := heights[i]
	return y, ok
}

// reflowPointerStart reads the pointer before the text is laid out: a
// press clears any old selection and popup (the pressed paragraph then
// starts its own), and a release is kept for reflowPointerEnd.
func (a *App) reflowPointerStart(gtx layout.Context) {
	b := a.book
	u := &b.reflow.sel
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.ptrTag, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok || (e.Source == pointer.Mouse && !e.Buttons.Contain(pointer.ButtonPrimary) && e.Kind == pointer.Press) {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			if b.ann.popup != popupNone {
				b.ann.popup = popupNone
			}
			for _, s := range u.sels {
				s.ClearSelection()
			}
			u.selBlock = -1
		case pointer.Release:
			p := e.Position
			u.release = &p
		}
	}
}

// reflowPointerEnd runs after the text is laid out: it places this
// frame's marks and selection on screen, and turns a release into the
// selection popup, or the popup of the highlight clicked.
func (a *App) reflowPointerEnd(gtx layout.Context, size image.Point) {
	b := a.book
	r := &b.reflow
	u := &r.sel
	pos := r.list.Position

	clear(u.markScreen)
	if u.markScreen == nil {
		u.markScreen = map[int64]image.Rectangle{}
	}
	type hit struct {
		id int64
		r  image.Rectangle
	}
	var hits []hit
	for _, m := range u.pending {
		top, ok := reflowBlockTop(pos, r.heights, m.block)
		if !ok {
			continue
		}
		sr := m.r.Add(u.origin[m.block]).Add(image.Pt(0, top))
		u.markScreen[m.id] = u.markScreen[m.id].Union(sr)
		hits = append(hits, hit{m.id, sr})
	}
	u.pending = u.pending[:0]

	if rel := u.release; rel != nil {
		u.release = nil
		u.selBlock = -1
		for i, s := range u.sels {
			if s.SelectionLen() > 0 {
				u.selBlock = i
				break
			}
		}
		switch {
		case u.selBlock >= 0:
			b.ann.popup = popupSelection
			gtx.Execute(key.FocusCmd{}) // the reading keys go back to the book
		default:
			pt := rel.Round()
			for _, h := range hits {
				if pt.In(h.r.Inset(-2)) {
					b.ann.popup, b.ann.popupID = popupMark, h.id
					break
				}
			}
		}
	}

	u.selScreen = image.Rectangle{}
	if s, ok := u.sels[u.selBlock]; ok && s.SelectionLen() > 0 {
		if top, ok := reflowBlockTop(pos, r.heights, u.selBlock); ok {
			lo, hi := s.Selection()
			for _, rg := range s.Regions(min(lo, hi), max(lo, hi), nil) {
				u.selScreen = u.selScreen.Union(rg.Bounds.Add(u.origin[u.selBlock]).Add(image.Pt(0, top)))
			}
		}
	}

	// Forget the paragraphs that scrolled away (keeping the selected one).
	for i := range u.sels {
		if _, shown := r.heights[i]; !shown && i != u.selBlock {
			delete(u.sels, i)
		}
	}
	for i := range u.shown {
		if _, shown := r.heights[i]; !shown && i != u.selBlock {
			delete(u.shown, i)
		}
	}

	// Watch the pointer over the text without taking it from the text.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.ptrTag)
	pass.Pop()
	area.Pop()
}

// reflowSelection returns the reflow selection as page ranges.
func (a *App) reflowSelection() ([]pageRange, bool) {
	u := &a.book.reflow.sel
	s, ok := u.sels[u.selBlock]
	if !ok || s.SelectionLen() == 0 {
		return nil, false
	}
	lo, hi := a.reflowSelSrc()
	rs := rangesOf(a.reflowSrc(u.selBlock), lo, hi)
	return rs, len(rs) > 0
}

// reflowSelSrc is the reflow selection as runes [lo, hi) of its block's
// own text: without the indent, line ends and hyphens shown with it.
func (a *App) reflowSelSrc() (lo, hi int) {
	u := &a.book.reflow.sel
	s, ok := u.sels[u.selBlock]
	sh, ok2 := u.shown[u.selBlock]
	if !ok || !ok2 {
		return 0, 0
	}
	l, h := s.Selection()
	return sh.t.SrcAt(min(l, h)), sh.t.SrcAt(max(l, h))
}

// reflowSelectedText is the text of the reflow selection, as the book has
// it.
func (a *App) reflowSelectedText() string {
	lo, hi := a.reflowSelSrc()
	u := &a.book.reflow
	if u.sel.selBlock < 0 || u.sel.selBlock >= len(u.blocks) || hi <= lo {
		return ""
	}
	rs := []rune(u.blocks[u.sel.selBlock].Text)
	return strings.TrimSpace(string(rs[min(lo, len(rs)):min(hi, len(rs))]))
}

// ---- the selection in either view

func (a *App) selectionRanges() []pageRange {
	b := a.book
	if b.reflow.on {
		rs, _ := a.reflowSelection()
		return rs
	}
	return b.viewer.SelectionRanges()
}

func (a *App) hasSelection() bool { return len(a.selectionRanges()) > 0 }

func (a *App) selectionBounds() image.Rectangle {
	if a.book.reflow.on {
		return a.book.reflow.sel.selScreen
	}
	return a.book.viewer.SelectionBounds()
}

func (a *App) markBounds(id int64) image.Rectangle {
	if a.book.reflow.on {
		return a.book.reflow.sel.markScreen[id]
	}
	return a.book.viewer.MarkBounds(id)
}

func (a *App) clearSelection() {
	b := a.book
	b.viewer.ClearSelection()
	u := &b.reflow.sel
	for _, s := range u.sels {
		s.ClearSelection()
	}
	u.selBlock = -1
}
