package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"sync/atomic"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/reflow"
)

// reflowUI is the reflow reading mode of a book: the text re-laid out as
// one column in the reader's font, size and spacing.
type reflowUI struct {
	on       bool
	blocks   []reflow.Block
	building bool
	done     atomic.Int32 // pages analyzed so far (progress)
	buildCh  chan []reflow.Block
	cancel   context.CancelFunc
	target   int // page to show once the build finishes
	list     widget.List
	lastTop  int // first visible block last frame
	lastOff  int
	restore  *layout.Position // exact place to show once built (reopening a book)

	btnSmaller, btnBigger, btnFont, btnSpacing, btnWidth widget.Clickable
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
	if p.ReflowWidth == 0 {
		p.ReflowWidth = 680
	}
}

// toggleReflow switches between the page view and reflow mode, keeping the
// reading position.
func (a *App) toggleReflow() {
	b := a.book
	u := &b.reflow
	v := b.viewer
	if u.on {
		u.on = false
		if u.building {
			// Not needed any more: stop analyzing pages.
			u.cancel()
			u.building = false
			u.blocks = nil
		}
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
	if u.blocks == nil && !u.building {
		a.buildReflow()
	} else {
		a.reflowScrollTo(u.target)
	}
}

func (a *App) reflowTopBlock() (reflow.Block, bool) {
	u := &a.book.reflow
	i := u.list.Position.First
	if i < 0 || i >= len(u.blocks) {
		return reflow.Block{}, false
	}
	return u.blocks[i], true
}

// reflowScrollTo shows the first block that starts on or after page.
func (a *App) reflowScrollTo(page int) {
	u := &a.book.reflow
	for i, blk := range u.blocks {
		if len(blk.Spans) == 0 {
			continue
		}
		last := blk.Spans[len(blk.Spans)-1].Page
		if last >= page {
			u.list.Position = layout.Position{First: i}
			return
		}
	}
	// No text on or after that page (e.g. trailing image pages): show the end.
	if len(u.blocks) > 0 {
		u.list.Position = layout.Position{First: len(u.blocks) - 1}
	}
}

// buildReflow analyzes every page in the background.
func (a *App) buildReflow() {
	b := a.book
	u := &b.reflow
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.building = cancel, true
	u.done.Store(0)
	u.buildCh = make(chan []reflow.Block, 1)
	ch, doc, v, inv := u.buildCh, b.doc, b.viewer, a.invalidate
	b.bgWG.Add(1)
	go func() {
		defer b.bgWG.Done()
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
		ch <- reflow.Build(pages)
		inv()
	}()
}

func (a *App) pollReflow() {
	u := &a.book.reflow
	if !u.building {
		return
	}
	select {
	case blocks := <-u.buildCh:
		u.blocks, u.building = blocks, false
		if len(blocks) == 0 {
			a.flash("This book has no text to reflow (is it a scan?).")
			u.on = false
			return
		}
		if r := u.restore; r != nil && r.First < len(blocks) {
			u.list.Position = *r // the exact place saved last time
		} else {
			a.reflowScrollTo(u.target)
		}
		u.restore = nil
	default:
	}
}

func (a *App) handleReflowClicks(gtx layout.Context) {
	u := &a.book.reflow
	p := &a.prefs
	changed := true
	switch {
	case u.btnSmaller.Clicked(gtx):
		p.ReflowSize = max(12, p.ReflowSize-1)
	case u.btnBigger.Clicked(gtx):
		p.ReflowSize = min(40, p.ReflowSize+1)
	case u.btnFont.Clicked(gtx):
		p.ReflowSans = !p.ReflowSans
	case u.btnSpacing.Clicked(gtx):
		// 1.3 → 1.5 → 1.8 → 1.3
		switch {
		case p.ReflowLine < 1.4:
			p.ReflowLine = 1.5
		case p.ReflowLine < 1.7:
			p.ReflowLine = 1.8
		default:
			p.ReflowLine = 1.3
		}
	case u.btnWidth.Clicked(gtx):
		// narrow → medium → wide
		switch {
		case p.ReflowWidth < 600:
			p.ReflowWidth = 680
		case p.ReflowWidth < 800:
			p.ReflowWidth = 900
		default:
			p.ReflowWidth = 540
		}
	default:
		changed = false
	}
	if changed {
		a.markDirty()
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
	colW := min(gtx.Dp(unit.Dp(p.ReflowWidth)), size.X-gtx.Dp(48))
	side := (size.X - colW) / 2

	lst := material.List(a.th, &u.list)
	lst.AnchorStrategy = material.Overlay
	lst.Layout(gtx, len(u.blocks), func(gtx layout.Context, i int) layout.Dimensions {
		blk := u.blocks[i]
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		in := layout.Inset{Left: unit.Dp(float32(side) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(side) / gtx.Metric.PxPerDp)}
		if i == 0 {
			in.Top = unit.Dp(p.ReflowSize * 2)
		}
		return in.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			sz := unit.Sp(p.ReflowSize)
			var l material.LabelStyle
			bottom := unit.Dp(p.ReflowSize * 0.9)
			if blk.Kind == reflow.Heading {
				l = material.Label(a.th, sz*1.45, blk.Text)
				l.Font.Weight = font.SemiBold
				return layout.Inset{Top: unit.Dp(p.ReflowSize * 1.6), Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l.Font.Typeface = face
					l.Color = ink
					l.LineHeightScale = 1.25
					return l.Layout(gtx)
				})
			}
			l = material.Label(a.th, sz, blk.Text)
			l.Font.Typeface = face
			l.Color = ink
			l.LineHeightScale = float32(p.ReflowLine)
			return layout.Inset{Bottom: bottom}.Layout(gtx, l.Layout)
		})
	})

	// Keep the page view's position in step, so saving, switching back and
	// the page counter follow the reflowed text.
	if pos := u.list.Position; (pos.First != u.lastTop || pos.Offset != u.lastOff) && pos.First < len(u.blocks) {
		if pos.First != u.lastTop {
			if spans := u.blocks[pos.First].Spans; len(spans) > 0 {
				b.viewer.SetPosition(spans[0].Page, 0)
			}
		}
		u.lastTop, u.lastOff = pos.First, pos.Offset
		a.markDirty() // the exact reflow place is saved too
	}

	a.layoutReflowSettings(gtx, pal)
	return layout.Dimensions{Size: size}
}

// layoutReflowSettings is the small floating text-settings bar.
func (a *App) layoutReflowSettings(gtx layout.Context, pal palette) {
	u := &a.book.reflow
	p := a.prefs
	fontLabel := "Serif"
	if p.ReflowSans {
		fontLabel = "Sans"
	}
	m := op.Record(gtx.Ops)
	pg := gtx
	pg.Constraints.Min = image.Point{}
	dims := layout.UniformInset(4).Layout(pg, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(a.flatButton(&u.btnSmaller, "A−", false, pal)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, fmt.Sprint(int(p.ReflowSize)))
				l.Color = pal.barMuted
				return l.Layout(gtx)
			}),
			layout.Rigid(a.flatButton(&u.btnBigger, "A+", false, pal)),
			layout.Rigid(a.flatButton(&u.btnFont, fontLabel, false, pal)),
			layout.Rigid(a.flatButton(&u.btnSpacing, fmt.Sprintf("Spacing %.1f", p.ReflowLine), false, pal)),
			layout.Rigid(a.flatButton(&u.btnWidth, "Width", false, pal)),
		)
	})
	call := m.Stop()
	at := image.Pt(gtx.Constraints.Max.X-dims.Size.X-gtx.Dp(20), gtx.Dp(12))
	defer op.Offset(at).Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
	call.Add(gtx.Ops)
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
	case key.NamePageDown:
		a.reflowScroll(page)
	case key.NamePageUp:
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
	case key.NameLeftArrow, key.NameRightArrow, key.NameDeleteBackward, "R":
		return true // page turns, link history, ruler: page view only
	case "C":
		return !ctrl // crop margins: page view only (Ctrl+C copy is harmless)
	default:
		return false
	}
	return true
}
