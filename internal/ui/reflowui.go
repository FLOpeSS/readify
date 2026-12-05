package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"log"
	"strings"
	"sync/atomic"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/reflow"
)

// reflowUI is the reflow reading mode of a book: the text re-laid out as
// one column in the reader's font, size and spacing.
type reflowUI struct {
	on       bool
	blocks   []reflow.Block
	building bool
	done     atomic.Int32 // pages analyzed so far (progress)
	buildCh  chan reflow.Analysis
	cancel   context.CancelFunc
	target   int // page to show once the build finishes
	list     widget.List
	lastTop  int // first visible block last frame
	lastOff  int
	restore  *layout.Position // exact place to show once built (reopening a book)
	padNext  bool             // a jump is pending: leave the top bar's height above its block
	top      int              // first block visible below the top bar (last frame); -1 = unknown
	heights  map[int]int      // px height of the blocks laid out last frame
	chapter  bool             // the pending target is a chapter: show its heading
	sel      reflowSel        // selection, highlights and read-aloud marks
	// The scan notice sits above the paragraph where reading starts and
	// scrolls away with it, instead of covering the text.
	noteAt    int  // block the notice sits above
	noteFresh bool // a jump just put it there (not laid out yet)
}

const (
	reflowSerif = "Noto Serif, Liberation Serif, DejaVu Serif, serif"
	reflowSans  = "Go, Noto Sans, sans-serif"
)

func (a *App) reflowDefaults() {
	p := &a.prefs
	if p.ReflowSize == 0 {
		p.ReflowSize = 19
	}
	if p.ReflowLine == 0 {
		p.ReflowLine = 1.5
	}
	if p.ReflowMeasure == 0 {
		p.ReflowMeasure = measureFromWidth(p.ReflowWidth)
	}
}

// toggleReflow switches between the page view and reflow mode, keeping the
// reading position.
func (a *App) toggleReflow() {
	b := a.book
	u := &b.reflow
	v := b.viewer
	// The page view's selection, popups and note editor don't exist in the
	// other mode; left set they would pin the bars or copy hidden text.
	if b.ann.noteFor != 0 {
		a.saveNote()
	}
	b.ann.popup = popupNone
	a.clearSelection()
	if u.on {
		u.on = false
		if blk, ok := a.reflowTopBlock(); ok && len(blk.Spans) > 0 {
			s := blk.Spans[0]
			v.GoToPage(s.Page)
			v.ShowRange(s.Page, s.Start, s.End)
		}
		a.markDirty()
		return
	}
	a.reflowDefaults()
	u.on = true
	u.target = v.CurrentPage()
	u.list.Axis = layout.Vertical
	switch {
	case u.blocks == nil && !u.building:
		a.buildReflow()
	case !u.building:
		a.reflowScrollTo(u.target)
	}
}

// reflowTopBlock is the first block the reader sees: the first one
// reaching below the top bar.
func (a *App) reflowTopBlock() (reflow.Block, bool) {
	u := &a.book.reflow
	i := u.list.Position.First
	if u.top >= 0 && u.heights != nil {
		i = u.top
	}
	if i < 0 || i >= len(u.blocks) {
		return reflow.Block{}, false
	}
	return u.blocks[i], true
}

// firstBelow returns the first block whose bottom is below y px, given
// the list position and the heights of the blocks laid out from First.
func firstBelow(pos layout.Position, heights map[int]int, y int) int {
	bottom := -pos.Offset
	for k := pos.First; ; k++ {
		h, ok := heights[k]
		if !ok {
			return pos.First
		}
		bottom += h
		if bottom > y {
			return k
		}
	}
}

// reflowScrollTo shows the first block that reaches page.
func (a *App) reflowScrollTo(page int) {
	a.reflowShow(reflowBlockFor(a.book.reflow.blocks, page))
}

// reflowShow scrolls so block i starts just below the top bar, like a page
// jump in the page view.
func (a *App) reflowShow(i int) {
	u := &a.book.reflow
	if i < 0 || i >= len(u.blocks) {
		return
	}
	u.list.Position = layout.Position{First: i}
	u.padNext = true // applied in pixels by the next layoutReflow
	u.top = -1       // unknown until then
	u.noteAt, u.noteFresh = i, true
}

// reflowBlockFor returns the first block that reaches page (a paragraph
// continuing from the page before counts), or the last block when no text
// is on or after that page (e.g. trailing image pages).
func reflowBlockFor(blocks []reflow.Block, page int) int {
	for i, blk := range blocks {
		if len(blk.Spans) > 0 && blk.Spans[len(blk.Spans)-1].Page >= page {
			return i
		}
	}
	return len(blocks) - 1
}

// reflowChapterBlock returns the first heading that starts on page: where
// a chapter that begins mid-page opens. Without one it is reflowBlockFor.
func reflowChapterBlock(blocks []reflow.Block, page int) int {
	for i, blk := range blocks {
		if len(blk.Spans) == 0 {
			continue
		}
		if p := blk.Spans[0].Page; p > page {
			break
		} else if p == page && blk.Kind == reflow.Heading {
			return i
		}
	}
	return reflowBlockFor(blocks, page)
}

// reflowBlockOf returns the block holding char k of page, or -1.
func reflowBlockOf(blocks []reflow.Block, page, k int) int {
	for i, blk := range blocks {
		for _, s := range blk.Spans {
			if s.Page == page && k >= s.Start && k < s.End {
				return i
			}
			if s.Page > page {
				return -1
			}
		}
	}
	return -1
}

// buildReflow analyzes every page in the background.
func (a *App) buildReflow() {
	b := a.book
	u := &b.reflow
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.building = cancel, true
	u.done.Store(0)
	u.buildCh = make(chan reflow.Analysis, 1)
	ch, doc, v, inv, file := u.buildCh, b.doc, b.viewer, a.invalidate, b.file
	b.bgWG.Add(1)
	go func() {
		defer b.bgWG.Done()
		if an, ok := reflow.LoadCache(file); file != "" && ok {
			u.done.Store(int32(doc.PageCount()))
			ch <- an
			inv()
			return
		}
		pages := make([]reflow.Page, 0, doc.PageCount())
		for i := 0; i < doc.PageCount(); i++ {
			if ctx.Err() != nil {
				return
			}
			if l := v.TextLayout(i); l != nil {
				pages = append(pages, reflow.Page{Index: i, Chars: l.Chars})
			}
			if n := u.done.Add(1); n%20 == 0 {
				inv()
			}
		}
		an := reflow.Analyze(pages)
		if file == "" {
			// a document with no file behind it (tests): nothing to key on
		} else if err := reflow.SaveCache(file, an); err != nil {
			log.Printf("text analysis cache: %v", err)
		}
		ch <- an
		inv()
	}()
}

func (a *App) pollReflow() {
	u := &a.book.reflow
	if !u.building {
		return
	}
	select {
	case an := <-u.buildCh:
		blocks := an.Blocks
		u.blocks, u.building = blocks, false
		u.sel.reset()
		b := a.book
		// The same analysis gives a table of contents to PDFs without one.
		if len(b.doc.Outline()) == 0 {
			b.generatedTOC = nil
			for _, ch := range an.Chapters {
				b.generatedTOC = append(b.generatedTOC, pdf.OutlineItem{Title: ch.Title, Page: ch.Page, Depth: ch.Depth, Num: ch.Num, Name: ch.Name})
			}
			b.tocClicks = make([]widget.Clickable, len(b.generatedTOC))
		}
		if !u.on {
			return
		}
		if len(blocks) == 0 {
			a.flash("This book has no text to reflow (is it a scan?).")
			u.on = false
			return
		}
		if r := u.restore; r != nil && r.First < len(blocks) {
			u.list.Position = *r              // the exact place saved last time
			u.noteAt, u.noteFresh = -2, false // placed once laid out
		} else if u.chapter {
			a.reflowShow(reflowChapterBlock(blocks, u.target))
		} else {
			a.reflowScrollTo(u.target)
		}
		u.restore, u.chapter = nil, false
	default:
	}
}

// reflowScroll moves the reflow text by px (keyboard scrolling).
func (a *App) reflowScroll(px int) {
	a.book.reflow.list.Position.Offset += px
}

func inkColor(t imgproc.Theme) color.NRGBA {
	switch t {
	case imgproc.ThemeDark:
		return rgb(0xd8d8d8)
	case imgproc.ThemeNight:
		return t.Ink()
	case imgproc.ThemeSepia:
		return rgb(0x3b2e1e)
	default:
		return rgb(0x1c1c1c)
	}
}

// layoutReflow draws the reflowed text.
func (a *App) layoutReflow(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	u := &b.reflow
	t := a.theme()
	size := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, t.Paper(), clip.Rect{Max: size}.Op())

	if u.building {
		layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Body1(a.th, fmt.Sprintf("Preparing the text… %d / %d pages", u.done.Load(), b.doc.PageCount()))
			l.Color = pal.barMuted
			return l.Layout(gtx)
		})
		return layout.Dimensions{Size: size}
	}

	p := a.prefs
	face := font.Typeface(reflowSerif)
	if p.ReflowSans {
		face = reflowSans
	}
	ink := inkColor(t)
	pad := a.reflowTopPad(gtx)
	if u.padNext {
		u.padNext = false
		u.list.Position.Offset -= pad
	}
	// Whole words wrap, so full lines hold about 10% fewer characters
	// than the column fits: widen it by that to keep the chosen measure.
	colW := min(int(1.1*p.ReflowMeasure*a.charWidth(gtx, face, unit.Sp(p.ReflowSize))), size.X-gtx.Dp(48))
	side := (size.X - colW) / 2

	lst := material.List(a.th, &u.list)
	lst.AnchorStrategy = material.Overlay
	if u.heights == nil {
		u.heights = map[int]int{}
	}
	clear(u.heights)
	a.reflowPointerStart(gtx)
	lst.Layout(gtx, len(u.blocks), func(gtx layout.Context, i int) layout.Dimensions {
		d := a.reflowBlock(gtx, i, side, face, ink, pal)
		u.heights[i] = d.Size.Y
		return d
	})
	a.reflowPointerEnd(gtx, size)
	u.top = firstBelow(u.list.Position, u.heights, pad)
	if u.noteAt == -2 {
		// reopened mid-text: the notice goes above the first paragraph it
		// fits above, so it covers no line
		u.noteAt = u.top
		for k := u.list.Position.First; ; k++ {
			y, ok := reflowBlockTop(u.list.Position, u.heights, k)
			if !ok {
				break
			}
			if y >= gtx.Dp(topBarH)+b.ocr.bannerH {
				u.noteAt = k
				break
			}
		}
	}

	// Keep the page view's position in step, so saving, switching back and
	// the page counter follow the reflowed text.
	if pos := u.list.Position; (pos.First != u.lastTop || pos.Offset != u.lastOff) && u.top < len(u.blocks) {
		if spans := u.blocks[u.top].Spans; len(spans) > 0 {
			b.viewer.SetPosition(spans[0].Page, 0)
		}
		u.lastTop, u.lastOff = pos.First, pos.Offset
		a.markDirty() // the exact reflow place is saved too
	}

	return layout.Dimensions{Size: size}
}

// reflowTopPad is how far down the reflowed text starts being readable:
// below the top bar, and below the scan notice when it shows.
func (a *App) reflowTopPad(gtx layout.Context) int {
	pad := gtx.Dp(topBarH)
	if a.ocrBannerCovers() {
		pad += max(a.book.ocr.bannerH, gtx.Dp(76))
	}
	return pad
}

// reflowBlock lays out block i of the reflowed text: selectable, with its
// highlights and the sentence read aloud drawn behind it.
func (a *App) reflowBlock(gtx layout.Context, i, side int, face font.Typeface, ink color.NRGBA, pal palette) layout.Dimensions {
	u := &a.book.reflow
	p := a.prefs
	blk := u.blocks[i]
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	in := layout.Inset{Left: unit.Dp(float32(side) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(side) / gtx.Metric.PxPerDp)}
	if i == 0 {
		in.Top = unit.Dp(topBarH + p.ReflowSize*2)
	}
	if i == len(u.blocks)-1 {
		in.Bottom = unit.Dp(bottomBarH + 24)
	}
	sz := unit.Sp(p.ReflowSize)
	lead := a.reflowLead(i)
	l := material.Label(a.th, sz, strings.Repeat("\u2003", lead)+blk.Text)
	l.Font.Typeface = face
	l.Color = ink
	l.LineHeightScale = float32(p.ReflowLine)
	l.SelectionColor = pal.accent
	l.SelectionColor.A = 70
	sel := a.reflowSelectable(i)
	l.State = sel
	body := func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		d := l.Layout(gtx)
		call := m.Stop()
		a.drawReflowMarks(gtx, i, sel, pal.accent)
		call.Add(gtx.Ops)
		return d
	}
	bottom := unit.Dp(p.ReflowSize * 0.9)
	if p.ReflowIndent && i+1 < len(u.blocks) && a.reflowLead(i+1) > 0 {
		// The next paragraph is marked by its indent; this small gap keeps
		// the step from line to line even across the break.
		bottom = unit.Dp(p.ReflowSize * 0.08)
	}
	textIn := layout.Inset{Bottom: bottom}
	if blk.Kind == reflow.Heading {
		// A chapter opening: centred, with room above, as a book sets it.
		l.TextSize = sz * 1.45
		l.Font.Weight = font.SemiBold
		l.LineHeightScale = 1.25
		l.Alignment = text.Middle
		textIn.Top = unit.Dp(p.ReflowSize * 2.6)
		textIn.Bottom = unit.Dp(p.ReflowSize * 1.3)
	}
	if u.sel.origin == nil {
		u.sel.origin, u.sel.lead = map[int]image.Point{}, map[int]int{}
	}
	u.sel.lead[i] = lead
	u.sel.origin[i] = image.Pt(gtx.Dp(in.Left), gtx.Dp(in.Top)+gtx.Dp(textIn.Top))
	return in.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return textIn.Layout(gtx, body)
	})
}

// reflowKey handles keys that behave differently in reflow mode. It
// returns false for keys that keep their page-view meaning.
func (a *App) reflowKey(e key.Event, gtx layout.Context) bool {
	p := &a.prefs
	line := gtx.Sp(unit.Sp(p.ReflowSize * p.ReflowLine))
	screen := gtx.Constraints.Max.Y
	if a.book.viewer.viewSize.Y > 0 {
		screen = a.book.viewer.viewSize.Y
	}
	page := screen * 9 / 10
	u := &a.book.reflow
	ctrl := e.Modifiers.Contain(ctrlMod)
	if e.Modifiers.Contain(key.ModAlt) {
		return true // Alt+←/→ follow link history: page view only
	}
	switch e.Name {
	case "J", key.NameDownArrow:
		a.reflowScroll(line * 2)
	case "K", key.NameUpArrow:
		a.reflowScroll(-line * 2)
	case key.NameSpace:
		if e.Modifiers.Contain(shiftMod) {
			a.reflowScroll(-page)
		} else {
			a.reflowScroll(page)
		}
	case key.NamePageDown, key.NameRightArrow:
		a.reflowScroll(page) // → turns the screen, as in every reflowing reader
	case key.NamePageUp, key.NameLeftArrow:
		a.reflowScroll(-page)
	case key.NameHome:
		u.list.Position = layout.Position{}
	case key.NameEnd:
		// Last block, scrolled to its end (the list clamps the offset).
		u.list.Position = layout.Position{First: max(0, len(u.blocks)-1), Offset: 1 << 24}
	case "=", "+":
		if !ctrl {
			return false
		}
		p.ReflowSize = min(40, p.ReflowSize+1)
		a.markDirty()
	case "-":
		if !ctrl {
			return false
		}
		p.ReflowSize = max(12, p.ReflowSize-1)
		a.markDirty()
	case "0":
		return ctrl // fit width: page view only
	case key.NameDeleteBackward, "R":
		return true // link history, ruler: page view only
	case "C":
		return !ctrl // crop margins: page view only (Ctrl+C copy is harmless)
	default:
		return false
	}
	return true
}
