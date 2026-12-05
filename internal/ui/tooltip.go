package ui

import (
	"image"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Tooltips name the icon-only buttons and teach their shortcut. They show
// after the pointer rests on a button; once one has shown, neighbors show
// theirs at once (moving along the toolbar shouldn't wait every time).

const (
	tipDelay = 450 * time.Millisecond
	tipWarm  = 600 * time.Millisecond // how long after one tooltip the next shows at once
)

type tipAlign int

const (
	tipCenter tipAlign = iota
	tipStart           // left edges aligned (first button of a bar)
	tipEnd             // right edges aligned (last buttons of a bar)
)

type tooltipState struct {
	on     *widget.Clickable
	since  time.Time
	shown  time.Time // last frame a tooltip was visible
	warmed bool
}

// tooltip returns the label, shortcut and alignment of an icon button.
func (a *App) tooltip(c *widget.Clickable) (label, keys string, align tipAlign, ok bool) {
	ch := &a.chrome
	switch c {
	case &ch.btnLibrary:
		return "Back to library", "Ctrl+W", tipStart, true
	case &ch.btnContents:
		return "Contents", "T", tipCenter, true
	case &ch.btnSearch:
		return "Search this book", "Ctrl+F", tipCenter, true
	case &ch.btnText:
		return "Theme, layout and text", "", tipCenter, true
	case &ch.btnListen:
		// The voice's engine is told here, not in the reading bar.
		if b := a.book; b != nil && b.comfort.narr != nil {
			return "Read aloud · " + b.comfort.narr.Engine.Name(), "L", tipCenter, true
		}
		return "Read aloud", "L", tipCenter, true
	case &ch.btnBookmark:
		return "Bookmark this page", "Ctrl+B", tipEnd, true
	case &ch.btnMore:
		return "More", "", tipEnd, true
	}
	if b := a.book; b != nil {
		switch c {
		case &b.ann.notes.btnCopyMD:
			return "Copy as Markdown", "", tipEnd, true
		case &b.ann.btnExport:
			return "Export notes…", "", tipEnd, true
		}
	}
	return "", "", 0, false
}

// buttonTip shows the tooltip of c (size: the button) below it while it
// is hovered. Call it while c's coordinates are in effect.
func (a *App) buttonTip(gtx layout.Context, c *widget.Clickable, size image.Point, active bool, pal palette) {
	t := &a.tip
	if !c.Hovered() || c.Pressed() || active {
		if t.on == c {
			t.on = nil
		}
		return
	}
	label, keys, align, ok := a.tooltip(c)
	if !ok {
		return
	}
	if t.on != c {
		t.on, t.since = c, gtx.Now
		t.warmed = !t.shown.IsZero() && gtx.Now.Sub(t.shown) < tipWarm
	}
	if !t.warmed && gtx.Now.Sub(t.since) < tipDelay {
		gtx.Execute(op.InvalidateCmd{At: t.since.Add(tipDelay)})
		return
	}
	t.shown = gtx.Now

	m := op.Record(gtx.Ops)
	lg := gtx
	lg.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(300), gtx.Dp(40))}
	inner := op.Record(gtx.Ops)
	d := layout.Inset{Top: 5, Bottom: 5, Left: 9, Right: 9}.Layout(lg, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, label)
				l.Color = pal.surface
				l.Font.Weight = font.Medium
				l.MaxLines = 1
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if keys == "" {
					return layout.Dimensions{}
				}
				l := material.Caption(a.th, keys)
				l.Color = mix(pal.surface, pal.barFg, 0.4)
				l.MaxLines = 1
				return layout.Inset{Left: 8}.Layout(gtx, l.Layout)
			}),
		)
	})
	body := inner.Stop()
	r := gtx.Dp(6)
	rect := image.Rectangle{Max: d.Size}
	elevate(gtx, pal, rect, r, elevButton)
	paint.FillShape(gtx.Ops, pal.barFg, clip.UniformRRect(rect, r).Op(gtx.Ops))
	body.Add(gtx.Ops)
	tip := m.Stop()

	x := (size.X - d.Size.X) / 2
	switch align {
	case tipStart:
		x = 0
	case tipEnd:
		x = size.X - d.Size.X
	}
	m = op.Record(gtx.Ops)
	st := op.Offset(image.Pt(x, size.Y+gtx.Dp(6))).Push(gtx.Ops)
	tip.Add(gtx.Ops)
	st.Pop()
	op.Defer(gtx.Ops, m.Stop())
}
