package ui

// The reader's chrome: a quiet top bar with icons, a bottom bar with the
// page, progress and time left, the "Aa" display panel, the "more" menu,
// the keyboard-shortcut help, and the immersive behavior that fades the
// bars away while reading.

import (
	"fmt"
	"image"
	"math"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/pace"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

const (
	topBarH    = 48 // dp
	bottomBarH = 38 // dp
	hideAfter  = 3 * time.Second
)

const (
	panelNone = iota
	panelText
	panelMore
)

type chromeUI struct {
	lastMove  time.Time
	pointerY  int
	alpha     float32 // current opacity of the bars (animated)
	lastFrame time.Time
	tracker   tag

	panel    int
	help     bool
	scrimTag tag
	panelTag tag
	helpTag  tag
	trackTag tag
	trackW   int
	trackHov bool // pointer over the progress track
	trackX   int  // its x on the track

	btnLibrary, btnContents, btnSearch, btnText, btnListen, btnBookmark, btnMore, btnHistory widget.Clickable

	// "Aa" panel
	themeClicks   [4]widget.Clickable
	layoutClicks  [2]widget.Clickable
	zoomOut       widget.Clickable
	zoomIn        widget.Clickable
	zoomFit       widget.Clickable
	cropToggle    widget.Clickable
	spreadToggle  widget.Clickable
	rulerToggle   widget.Clickable
	indentToggle  widget.Clickable
	justifyToggle widget.Clickable
	hyphenToggle  widget.Clickable
	sizeDown      widget.Clickable
	sizeUp        widget.Clickable
	fontClicks    [2]widget.Clickable
	spacingClicks [3]widget.Clickable
	widthClicks   [3]widget.Clickable

	// "more" menu
	mOpen, mExport, mOCR, mFull, mHelp, mClose widget.Clickable
}

var (
	reflowSpacings = []float64{1.3, 1.5, 1.8}
)

// ---------------------------------------------------------------- visibility

// chromeVisible decides whether the bars should show: always while
// something needs them, otherwise only shortly after the mouse moved.
func (a *App) chromeVisible(gtx layout.Context, height int) bool {
	b := a.book
	c := &a.chrome
	if a.prefs.TOCOpen || c.panel != panelNone || c.help || b.ann.noteFor != 0 ||
		gtx.Focused(&a.pageEd) || b.ann.popup != popupNone {
		return true
	}
	if c.pointerY >= 0 && (c.pointerY < gtx.Dp(topBarH) || c.pointerY > height-gtx.Dp(bottomBarH)) {
		return true // the mouse is over a bar (pointerY < 0: unknown or outside the window)
	}
	return gtx.Now.Sub(c.lastMove) < hideAfter
}

// trackPointer notices mouse movement anywhere in the reader (without
// taking events away from the page).
func (a *App) trackPointer(gtx layout.Context) {
	c := &a.chrome
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.tracker, Kinds: pointer.Move | pointer.Press | pointer.Drag | pointer.Leave})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			switch e.Kind {
			case pointer.Leave:
				c.pointerY = -1 // left the window: not hovering a bar any more
				continue
			case pointer.Move:
				c.lastMove = gtx.Now
			}
			c.pointerY = e.Position.Round().Y
		}
	}
	pass := pointer.PassOp{}.Push(gtx.Ops)
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.tracker)
	area.Pop()
	pass.Pop()
}

// animateChrome moves the bars' opacity toward visible/hidden.
func (a *App) animateChrome(gtx layout.Context, visible bool) float32 {
	c := &a.chrome
	dt := float32(gtx.Now.Sub(c.lastFrame).Seconds())
	if c.lastFrame.IsZero() || dt > 0.2 {
		dt = 0.016
	}
	c.lastFrame = gtx.Now
	target := float32(0)
	if visible {
		target = 1
	}
	const speed = 1 / 0.18 // full fade in 180 ms
	if c.alpha < target {
		c.alpha = min(target, c.alpha+dt*speed)
	} else if c.alpha > target {
		c.alpha = max(target, c.alpha-dt*speed*0.6) // fade out a little slower
	}
	if c.alpha != target {
		gtx.Execute(op.InvalidateCmd{})
	} else if due := c.lastMove.Add(hideAfter + 10*time.Millisecond); visible && !a.chromePinned() && due.After(gtx.Now) {
		// wake up when it is time to hide (only if that is still ahead:
		// a past time would redraw every frame while the mouse rests on a bar)
		gtx.Execute(op.InvalidateCmd{At: due})
	}
	return c.alpha
}

func (a *App) chromePinned() bool {
	c := &a.chrome
	return a.prefs.TOCOpen || c.panel != panelNone || c.help
}

// ---------------------------------------------------------------- layout

// layoutReader lays out the whole reading screen.
func (a *App) layoutReader(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	size := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, pal.bg, clip.Rect{Max: size}.Op())
	b.viewer.PadTop, b.viewer.PadBottom = gtx.Dp(topBarH), gtx.Dp(bottomBarH)
	b.viewer.Shadow = pal.shadow

	layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !a.prefs.TOCOpen {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: topBarH, Bottom: bottomBarH}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.layoutSidebar(gtx, pal)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if b.reflow.on {
				dims := a.layoutReflow(gtx, pal)
				a.layoutOCRBanner(gtx, pal)
				a.layoutAnnotOverlays(gtx, pal)
				a.layoutReadingBar(gtx, pal)
				a.layoutDefinition(gtx, pal)
				return dims
			}
			dims := b.viewer.Layout(gtx, pal.bg, a.theme().Paper(), pal.accent)
			// The viewer reports releases and clicks while laying out; turn
			// them into popups now, not on a next frame that may never come
			// while the mouse is still.
			a.handleViewerEvents()
			a.layoutOCRBanner(gtx, pal)
			a.layoutAnnotOverlays(gtx, pal)
			a.layoutLinkPreview(gtx, pal)
			a.layoutReadingBar(gtx, pal)
			a.layoutDefinition(gtx, pal)
			return dims
		}),
	)

	alpha := a.animateChrome(gtx, a.chromeVisible(gtx, size.Y))
	if alpha < 1 {
		a.layoutThinProgress(gtx, pal, 1-alpha)
	}
	if alpha > 0 {
		o := paint.PushOpacity(gtx.Ops, alpha)
		a.layoutTopBar(gtx, pal, alpha == 1)
		st := op.Offset(image.Pt(0, size.Y-gtx.Dp(bottomBarH))).Push(gtx.Ops)
		bg := gtx
		bg.Constraints = layout.Exact(image.Pt(size.X, gtx.Dp(bottomBarH)))
		a.layoutBottomBar(bg, pal, alpha == 1)
		st.Pop()
		o.Pop()
	}
	a.layoutPanels(gtx, pal)
	a.layoutHelp(gtx, pal)
	a.trackPointer(gtx)
	return layout.Dimensions{Size: size}
}

func (a *App) layoutTopBar(gtx layout.Context, pal palette, interactive bool) {
	b := a.book
	c := &a.chrome
	h := gtx.Dp(topBarH)
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, pal.bar, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, pal.line, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())
	if interactive {
		// the bar swallows clicks so they don't reach the page underneath
		area := clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops)
		event.Op(gtx.Ops, &c.panelTag)
		area.Pop()
	}
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(a.iconButton(&c.btnLibrary, icBack, false, pal)),
			layout.Rigid(a.iconButton(&c.btnContents, icContents, a.prefs.TOCOpen && b.tab != 1, pal)),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(a.th, b.title)
						l.Font.Typeface = bookFace
						l.Font.Weight = font.SemiBold
						l.Color = pal.barFg
						l.MaxLines = 1
						if b.author == "" {
							return l.Layout(gtx)
						}
						// "Title · Author" as one centered line; the title
						// shortens first, the author keeps its room.
						mac := op.Record(gtx.Ops)
						m := material.Body2(a.th, "  ·  "+b.author)
						m.Color = pal.barMuted
						m.MaxLines = 1
						ag := gtx
						ag.Constraints.Min = image.Point{}
						ag.Constraints.Max.X = gtx.Constraints.Max.X / 2
						ad := m.Layout(ag)
						authorCall := mac.Stop()
						tg := gtx
						tg.Constraints.Min = image.Point{}
						tg.Constraints.Max.X = max(0, gtx.Constraints.Max.X-ad.Size.X)
						tc := op.Record(gtx.Ops)
						td := l.Layout(tg)
						titleCall := tc.Stop()
						h := max(td.Size.Y, ad.Size.Y)
						titleCall.Add(gtx.Ops)
						off := op.Offset(image.Pt(td.Size.X, td.Baseline-ad.Baseline)).Push(gtx.Ops)
						authorCall.Add(gtx.Ops)
						off.Pop()
						return layout.Dimensions{Size: image.Pt(td.Size.X+ad.Size.X, h), Baseline: td.Baseline}
					})
				})
			}),
			layout.Rigid(a.iconButton(&c.btnSearch, icSearch, a.prefs.TOCOpen && b.tab == 1, pal)),
			layout.Rigid(a.iconButton(&c.btnText, icText, c.panel == panelText, pal)),
			layout.Rigid(a.iconButton(&c.btnListen, icListen, b.comfort.narr != nil && b.comfort.narr.Playing(), pal)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				on := a.pageBookmarked()
				ic := icBookmarkO
				if on {
					ic = icBookmark
				}
				return a.iconButton(&c.btnBookmark, ic, on, pal)(gtx)
			}),
			layout.Rigid(a.iconButton(&c.btnMore, icMore, c.panel == panelMore, pal)),
		)
	})
}

func (a *App) layoutBottomBar(gtx layout.Context, pal palette, interactive bool) {
	b := a.book
	c := &a.chrome
	v := b.viewer
	w, h := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	paint.FillShape(gtx.Ops, pal.bar, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, pal.line, clip.Rect{Max: image.Pt(w, 1)}.Op())
	if interactive {
		area := clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops)
		event.Op(gtx.Ops, &c.panelTag)
		area.Pop()
	}
	n := b.doc.PageCount()
	cur := v.CurrentPage()
	if !gtx.Focused(&a.pageEd) {
		if s := a.pageName(cur); a.pageEd.Text() != s {
			a.pageEd.SetText(s)
		}
	}
	muted := func(s string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(a.th, s)
			l.Color = pal.barMuted
			l.MaxLines = 1
			return l.Layout(gtx)
		}
	}
	layout.Inset{Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// Lay the row out at its natural height and center it vertically
		// (a stretched minimum height would pin each label to the top).
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return a.bottomRow(gtx, pal, cur, n, muted)
		})
	})
}

func (a *App) bottomRow(gtx layout.Context, pal palette, cur, n int, muted func(string) layout.Widget) layout.Dimensions {
	c := &a.chrome
	v := a.book.viewer
	{
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(v.back) == 0 {
					return layout.Dimensions{}
				}
				p := v.back[len(v.back)-1].page
				return layout.Inset{Right: 6}.Layout(gtx, a.flatButton(&c.btnHistory, "← p. "+a.pageName(p), false, pal))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// the current page, in a small field you can type a page into
				gtx.Constraints.Min.Y = 0
				return inputBox(gtx, pal, gtx.Focused(&a.pageEd), 6, func(gtx layout.Context) layout.Dimensions {
					w := gtx.Dp(44)
					if len(a.pageEd.Text()) > 4 { // a long printed number ("xxviii")
						w = gtx.Dp(64)
					}
					gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
					return layout.Inset{Top: 3, Bottom: 3, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						e := material.Editor(a.th, &a.pageEd, "")
						e.TextSize = tsCaption
						e.Color = pal.barFg
						e.Font.Weight = font.Medium
						a.pageEd.Alignment = text.Middle
						return e.Layout(gtx)
					})
				})
			}),
			layout.Rigid(muted("  "+pageBoxSuffix(a.book.doc.PageLabels(), cur, n))),
			layout.Rigid(layout.Spacer{Width: 14}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.layoutTrack(gtx, pal, cur, n) }),
			layout.Rigid(layout.Spacer{Width: 14}.Layout),
			layout.Rigid(muted(a.progressText(cur, n))),
		)
	}
}

// layoutTrack is the progress bar, split into segments at chapters.
// Hovering shows the page and chapter under the pointer; clicking jumps.
func (a *App) layoutTrack(gtx layout.Context, pal palette, cur, n int) layout.Dimensions {
	c := &a.chrome
	w := gtx.Constraints.Max.X
	hit := gtx.Dp(20)
	c.trackW = w
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.trackTag, Kinds: pointer.Press | pointer.Drag | pointer.Move | pointer.Enter | pointer.Leave | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Leave, pointer.Cancel:
			c.trackHov = false
		default:
			c.trackHov = true
			c.trackX = int(e.Position.X)
		}
		if (e.Kind == pointer.Press || e.Kind == pointer.Drag) && w > 0 && n > 0 {
			f := clampF(float64(e.Position.X)/float64(w), 0, 1)
			a.goToPage(int(f * float64(n-1)))
		}
	}
	th := gtx.Dp(4)
	if c.trackHov {
		th = gtx.Dp(6)
	}
	y := (hit - th) / 2
	paint.FillShape(gtx.Ops, pal.track, clip.UniformRRect(image.Rect(0, y, w, y+th), th/2).Op(gtx.Ops))
	chs := a.chapters()
	if n > 1 {
		done := int(float64(w) * float64(cur) / float64(n-1))
		paint.FillShape(gtx.Ops, pal.accent, clip.UniformRRect(image.Rect(0, y, max(th, done), y+th), th/2).Op(gtx.Ops))
		marks := chs
		if len(marks) > 0 && w/len(marks) < gtx.Dp(12) {
			marks = nil // too many chapters to mark (e.g. a novel of 160 short ones)
		}
		// chapters split the bar with small gaps, like a segmented track
		gap := max(1, gtx.Dp(2))
		for _, ch := range marks {
			x := int(float64(w) * float64(ch.Page) / float64(n-1))
			if x > th && x < w-th {
				paint.FillShape(gtx.Ops, pal.bar, clip.Rect(image.Rect(x-gap/2, y-1, x-gap/2+gap, y+th+1)).Op())
			}
		}
	}
	if c.trackHov && n > 0 && w > 0 {
		a.trackLabel(gtx, pal, chs, n, w, y)
	}
	area := clip.Rect{Max: image.Pt(w, hit)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.trackTag)
	pointer.CursorPointer.Add(gtx.Ops)
	area.Pop()
	return layout.Dimensions{Size: image.Pt(w, hit)}
}

// trackLabel floats "p. 41 · Chapter" above the track at the pointer.
func (a *App) trackLabel(gtx layout.Context, pal palette, chs []pdf.OutlineItem, n, w, y int) {
	c := &a.chrome
	x := clampInt(c.trackX, 0, w)
	page := int(math.Round(float64(x) / float64(w) * float64(n-1)))
	label := "Page " + a.pageName(page)
	for _, ch := range chs {
		if ch.Page >= 0 && ch.Page <= page {
			label = "Page " + a.pageName(page) + " · " + ch.Title
		}
	}
	// marker on the track
	r := gtx.Dp(6)
	cy := y + (gtx.Dp(6))/2
	paint.FillShape(gtx.Ops, pal.surface, clip.Ellipse(image.Rect(x-r, cy-r, x+r, cy+r)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.accent, clip.Stroke{Path: clip.Ellipse(image.Rect(x-r, cy-r, x+r, cy+r)).Path(gtx.Ops), Width: float32(gtx.Dp(2))}.Op())

	m := op.Record(gtx.Ops)
	lg := gtx
	lg.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(320), gtx.Dp(60))}
	d := surfaceCard(lg, pal, 8, elevPopover, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(a.th, label)
			l.Color = pal.barFg
			l.MaxLines = 1
			return l.Layout(gtx)
		})
	})
	call := m.Stop()
	lx := clampInt(x-d.Size.X/2, 0, max(0, w-d.Size.X))
	m = op.Record(gtx.Ops)
	st := op.Offset(image.Pt(lx, y-d.Size.Y-gtx.Dp(12))).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// layoutThinProgress is the hairline progress shown while the bars hide.
func (a *App) layoutThinProgress(gtx layout.Context, pal palette, alpha float32) {
	b := a.book
	n := b.doc.PageCount()
	if n < 2 {
		return
	}
	o := paint.PushOpacity(gtx.Ops, alpha)
	defer o.Pop()
	w, h := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	th := gtx.Dp(2)
	done := int(float64(w) * float64(b.viewer.CurrentPage()) / float64(n-1))
	paint.FillShape(gtx.Ops, pal.track, clip.Rect(image.Rect(0, h-th, w, h)).Op())
	paint.FillShape(gtx.Ops, pal.accent, clip.Rect(image.Rect(0, h-th, done, h)).Op())
}

// chapters returns the book's chapters: its own table of contents, or the
// one detected from headings.
func (a *App) chapters() []pdf.OutlineItem {
	b := a.book
	var out []pdf.OutlineItem
	for _, it := range b.contents() {
		if it.Depth == 0 && it.Page >= 0 {
			out = append(out, it)
		}
	}
	return out
}

// progressText is "12% · 18 min left in chapter".
func (a *App) progressText(cur, n int) string {
	if n == 0 {
		return ""
	}
	pct := 100 * (cur + 1) / n
	b := a.book
	chs := a.chapters()
	end := n // first page after the current chapter
	for _, ch := range chs {
		if ch.Page > cur {
			end = ch.Page
			break
		}
	}
	if len(chs) > 1 && end < n {
		return fmt.Sprintf("%d%% · %s left in chapter", pct, pace.Format(b.pace.Remaining(float64(end-cur))))
	}
	return fmt.Sprintf("%d%% · %s left in book", pct, pace.Format(b.pace.Remaining(float64(n-cur-1))))
}

// ---------------------------------------------------------------- panels

func (a *App) layoutPanels(gtx layout.Context, pal palette) {
	c := &a.chrome
	if c.panel == panelNone {
		return
	}
	// a click outside closes the panel
	scrim := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.scrimTag)
	scrim.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.scrimTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			c.panel = panelNone
			return
		}
	}

	width := gtx.Dp(290)
	if c.panel == panelMore {
		width = gtx.Dp(250)
	}
	pg := gtx
	pg.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, gtx.Constraints.Max.Y-gtx.Dp(topBarH+bottomBarH))}
	m := op.Record(gtx.Ops)
	dims := surfaceCard(pg, pal, 14, elevPopover, func(gtx layout.Context) layout.Dimensions {
		pad := unit.Dp(14)
		if c.panel == panelMore {
			pad = 6
		}
		return layout.UniformInset(pad).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if c.panel == panelMore {
				return a.layoutMoreMenu(gtx, pal)
			}
			return a.layoutTextPanel(gtx, pal)
		})
	})
	call := m.Stop()
	x := gtx.Constraints.Max.X - dims.Size.X - gtx.Dp(10)
	if c.panel == panelText {
		x -= gtx.Dp(34 * 3) // under the Aa button
		x = max(gtx.Dp(10), x)
	}
	defer op.Offset(image.Pt(x, gtx.Dp(topBarH+4))).Push(gtx.Ops).Pop()
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.panelTag) // clicks inside don't close it
	area.Pop()
	// grow out of the button that opened it
	origin := image.Pt(dims.Size.X-gtx.Dp(20), 0)
	if c.panel == panelText {
		origin.X = dims.Size.X - gtx.Dp(34*3) + gtx.Dp(20)
	}
	defer a.appear(gtx, [2]int{1, c.panel}, origin)()
	call.Add(gtx.Ops)
}

func (a *App) layoutTextPanel(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	c := &a.chrome
	p := a.prefs
	gap := layout.Rigid(layout.Spacer{Height: 14}.Layout)
	label := func(s string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 7}.Layout(gtx, a.sectionLabel(s, pal))
		})
	}
	stepper := func(minus, mid, plus *widget.Clickable, value string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			box := func(cl *widget.Clickable, s string) layout.Widget {
				return func(gtx layout.Context) layout.Dimensions {
					return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := image.Pt(gtx.Dp(34), gtx.Dp(30))
						bg := pal.track
						if cl.Hovered() {
							bg = mix(bg, pal.barFg, 0.08)
						}
						paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: sz}, gtx.Dp(8)).Op(gtx.Ops))
						l := material.Body1(a.th, s)
						l.Color = pal.barFg
						lg := gtx
						lg.Constraints = layout.Exact(sz)
						layout.Center.Layout(lg, l.Layout)
						pointer.CursorPointer.Add(gtx.Ops)
						return layout.Dimensions{Size: sz}
					})
				}
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(box(minus, "−")),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					label := func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						l := material.Body2(a.th, value)
						l.Color = pal.barFg
						l.Alignment = text.Middle
						return l.Layout(gtx)
					}
					if mid == nil { // a plain value, not clickable (e.g. text size)
						return label(gtx)
					}
					return mid.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						return label(gtx)
					})
				}),
				layout.Rigid(box(plus, "+")),
			)
		})
	}

	children := []layout.FlexChild{
		label("Theme"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var kids []layout.FlexChild
			for i, t := range allThemes {
				i, t := i, t
				if i > 0 {
					kids = append(kids, layout.Rigid(layout.Spacer{Width: 8}.Layout))
				}
				kids = append(kids, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return a.swatchChoice(gtx, &c.themeClicks[i], t, a.theme() == t, pal)
				}))
			}
			return layout.Flex{}.Layout(gtx, kids...)
		}),
		gap,
		label("Layout"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sel := 0
			if b.reflow.on {
				sel = 1
			}
			return a.segmented(gtx, c.layoutClicks[:], []string{"Pages", "Reflow text"}, sel, true, pal)
		}),
		gap,
	}
	if !b.reflow.on {
		zoom := fmt.Sprintf("%d%%", int(b.viewer.EffectiveZoom()*100+0.5))
		switch {
		case b.viewer.FitWidth && b.viewer.Spread:
			zoom = "Fit pages · " + zoom
		case b.viewer.FitWidth:
			zoom = "Fit width · " + zoom
		}
		st := b.r.Style()
		children = append(children,
			label("Zoom"),
			stepper(&c.zoomOut, &c.zoomFit, &c.zoomIn, zoom),
			gap,
			label("Page"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.toggleRow(gtx, &c.spreadToggle, "Two pages side by side", b.viewer.Spread, pal)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.toggleRow(gtx, &c.cropToggle, "Crop margins", st.Crop, pal)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.toggleRow(gtx, &c.rulerToggle, "Reading ruler", b.viewer.Ruler, pal)
			}),
		)
	} else {
		fontSel := 0
		if p.ReflowSans {
			fontSel = 1
		}
		children = append(children,
			label("Text"),
			stepper(&c.sizeDown, nil, &c.sizeUp, fmt.Sprintf("Size %d", int(p.ReflowSize))),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.segmented(gtx, c.fontClicks[:], []string{"Serif", "Sans"}, fontSel, true, pal)
			}),
			gap,
			label("Line spacing"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.segmented(gtx, c.spacingClicks[:], []string{"Compact", "Normal", "Relaxed"}, nearest(reflowSpacings, p.ReflowLine), true, pal)
			}),
			gap,
			label("Column"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.segmented(gtx, c.widthClicks[:], []string{"Narrow", "Medium", "Wide"}, nearest(reflowMeasures, p.ReflowMeasure), true, pal)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.toggleRow(gtx, &c.indentToggle, "Indent paragraphs", p.ReflowIndent, pal)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.toggleRow(gtx, &c.justifyToggle, "Justify", p.ReflowJustify, pal)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.toggleRow(gtx, &c.hyphenToggle, "Hyphenate", p.ReflowHyphens, pal)
			}),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func nearest(vals []float64, v float64) int {
	best := 0
	for i := range vals {
		if abs(vals[i]-v) < abs(vals[best]-v) {
			best = i
		}
	}
	return best
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func (a *App) layoutMoreMenu(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	c := &a.chrome
	items := []layout.FlexChild{
		layout.Rigid(a.menuItem(&c.mOpen, icOpen, "Open another PDF…", "Ctrl+O", pal)),
	}
	if len(b.ann.annots) > 0 {
		items = append(items, layout.Rigid(a.menuItem(&c.mExport, icExport, "Export notes…", "", pal)))
	}
	switch {
	case a.ocrJob != nil || !b.ocr.installed:
	case b.ocr.scanned:
		items = append(items, layout.Rigid(a.menuItem(&c.mOCR, icScan, "Make searchable (OCR)", "", pal)))
	case b.ocr.ocrText && !b.ocr.isCopy:
		items = append(items, layout.Rigid(a.menuItem(&c.mOCR, icScan, "Read the text again (OCR)", "", pal)))
	}
	items = append(items,
		layout.Rigid(a.menuItem(&c.mFull, icFull, "Full screen", "F11", pal)),
		layout.Rigid(a.menuItem(&c.mHelp, icHelp, "Keyboard shortcuts", "?", pal)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(gtx.Constraints.Max.X, 1)
			return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, pal.line, clip.Rect{Max: sz}.Op())
				return layout.Dimensions{Size: sz}
			})
		}),
		layout.Rigid(a.menuItem(&c.mClose, icClose, "Close book", "Ctrl+W", pal)),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
}

// ---------------------------------------------------------------- help

var shortcutGroups = []struct {
	title   string
	library bool // shown on the library screen, not in a book
	keys    [][2]string
}{
	{"Library", true, [][2]string{
		{"Ctrl+K", "Search the library"}, {"Esc", "Clear the search"}, {"← → ↑ ↓", "Move between books"},
		{"Enter", "Open the book"}, {"Ctrl+O", "Open a PDF"}, {"F11", "Full screen"}, {"?", "This help"},
	}},
	{"Reading", false, [][2]string{
		{"J / K, ↓ / ↑", "Scroll"}, {"Space / PgDn", "Next screen"}, {"Shift+Space / PgUp", "Previous screen"}, {"→ / ←", "Next / previous page or spread (screen in Reflow)"},
		{"Home / End", "Start / end of the book"}, {"[ / ]", "Previous / next chapter"}, {"Ctrl+G", "Go to page"}, {"V", "Reflow text on / off"}, {"S", "Two pages side by side"},
		{"Ctrl + + / − / 0", "Zoom in / out / fit"}, {"D", "Next theme"}, {"C", "Crop margins"}, {"F11", "Full screen"},
	}},
	{"Tools", false, [][2]string{
		{"Ctrl+F", "Search this book"}, {"Enter / Shift+Enter, F3", "Next / previous match"}, {"T", "Contents"}, {"Ctrl+C", "Copy selection"}, {"Ctrl+B", "Bookmark page"},
		{"H / 1–5", "Highlight (last color / a color)"}, {"N", "Highlight and add a note"}, {"Del · Ctrl+Z", "Delete highlight · undo"},
		{"Ctrl+Enter / Esc", "Save the note"}, {"L", "Read aloud / pause"}, {"R", "Reading ruler (J/K move it)"}, {"Alt+← / →, Backspace", "Back / forward after a link"},
		{"Esc", "Close popup, selection or search marks"}, {"Ctrl+O / Ctrl+W", "Open / close book"}, {"?", "This help"},
	}},
}

func (a *App) layoutHelp(gtx layout.Context, pal palette) {
	c := &a.chrome
	if !c.help {
		return
	}
	size := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, pal.shadow, clip.Rect{Max: size}.Op())
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.helpTag)
	area.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.helpTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			c.help = false
			return
		}
	}
	done := a.appear(gtx, &c.help, gtx.Constraints.Max.Div(2))
	defer done()
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		width := gtx.Dp(640)
		if a.book == nil {
			width = gtx.Dp(380) // one group
		}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(32), width)
		gtx.Constraints.Min = image.Point{}
		return surfaceCard(gtx, pal, 16, elevPopover, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(22).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				var cols []layout.FlexChild
				for _, g := range shortcutGroups {
					g := g
					if g.library != (a.book == nil) {
						continue
					}
					if len(cols) > 0 {
						cols = append(cols, layout.Rigid(layout.Spacer{Width: 28}.Layout))
					}
					cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						rows := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Bottom: 10}.Layout(gtx, a.sectionLabel(g.title, pal))
						})}
						for _, k := range g.keys {
							k := k
							rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{}.Layout(gtx,
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											l := material.Body2(a.th, k[1])
											l.Color = pal.barFg
											return l.Layout(gtx)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											l := material.Caption(a.th, k[0])
											l.Color = pal.barMuted
											l.Font.Weight = font.Medium
											return layout.Inset{Left: 12}.Layout(gtx, l.Layout)
										}),
									)
								})
							}))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.H6(a.th, "Keyboard shortcuts")
						l.Color = pal.barFg
						l.Font.Weight = font.SemiBold
						return layout.Inset{Bottom: 16}.Layout(gtx, l.Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Flex{}.Layout(gtx, cols...) }),
				)
			})
		})
	})
}

// ---------------------------------------------------------------- input

// handleChromeClicks reacts to the bars, panels and menu. It returns true
// when keyboard focus should go back to the page.
func (a *App) handleChromeClicks(gtx layout.Context) bool {
	b := a.book
	c := &a.chrome
	v := b.viewer
	refocus := false
	togglePanel := func(p int) {
		if c.panel == p {
			c.panel = panelNone
		} else {
			c.panel = p
		}
	}
	if c.btnLibrary.Clicked(gtx) {
		a.closeBook()
		return true
	}
	if c.btnContents.Clicked(gtx) {
		if a.prefs.TOCOpen && b.tab != 1 {
			a.prefs.TOCOpen = false
		} else {
			a.prefs.TOCOpen, b.tab = true, 0
		}
		a.markDirty()
		refocus = true
	}
	if c.btnSearch.Clicked(gtx) {
		if a.prefs.TOCOpen && b.tab == 1 {
			a.prefs.TOCOpen = false
		} else {
			a.prefs.TOCOpen, b.tab = true, 1
			gtx.Execute(key.FocusCmd{Tag: &b.searchEd})
		}
		a.markDirty()
	}
	if c.btnText.Clicked(gtx) {
		togglePanel(panelText)
	}
	if c.btnMore.Clicked(gtx) {
		togglePanel(panelMore)
	}
	if c.btnListen.Clicked(gtx) {
		a.toggleReading()
		refocus = true
	}
	if c.btnBookmark.Clicked(gtx) {
		a.toggleBookmark()
		refocus = true
	}
	if c.btnHistory.Clicked(gtx) {
		v.Back()
		refocus = true
	}

	// Aa panel
	for i, t := range allThemes {
		if c.themeClicks[i].Clicked(gtx) && a.theme() != t {
			a.setTheme(t)
		}
	}
	for i := range c.layoutClicks {
		if c.layoutClicks[i].Clicked(gtx) && (i == 1) != b.reflow.on {
			a.toggleReflow()
		}
	}
	if c.zoomOut.Clicked(gtx) {
		v.ZoomBy(1 / 1.15)
	}
	if c.zoomIn.Clicked(gtx) {
		v.ZoomBy(1.15)
	}
	if c.zoomFit.Clicked(gtx) {
		v.SetFitWidth()
	}
	if c.spreadToggle.Clicked(gtx) {
		v.SetSpread(!v.Spread)
	}
	if c.cropToggle.Clicked(gtx) {
		a.setStyle(func(s *render.Style) { s.Crop = !s.Crop })
	}
	if c.indentToggle.Clicked(gtx) {
		a.prefs.ReflowIndent = !a.prefs.ReflowIndent
		a.markDirty()
	}
	if c.justifyToggle.Clicked(gtx) {
		a.prefs.ReflowJustify = !a.prefs.ReflowJustify
		a.markDirty()
	}
	if c.hyphenToggle.Clicked(gtx) {
		a.prefs.ReflowHyphens = !a.prefs.ReflowHyphens
		a.markDirty()
	}
	if c.rulerToggle.Clicked(gtx) {
		v.Ruler = !v.Ruler
	}
	p := &a.prefs
	if c.sizeDown.Clicked(gtx) {
		p.ReflowSize = max(12, p.ReflowSize-1)
		a.markDirty()
	}
	if c.sizeUp.Clicked(gtx) {
		p.ReflowSize = min(40, p.ReflowSize+1)
		a.markDirty()
	}
	for i := range c.fontClicks {
		if c.fontClicks[i].Clicked(gtx) {
			p.ReflowSans = i == 1
			a.markDirty()
		}
	}
	for i := range c.spacingClicks {
		if c.spacingClicks[i].Clicked(gtx) {
			p.ReflowLine = reflowSpacings[i]
			a.markDirty()
		}
	}
	for i := range c.widthClicks {
		if c.widthClicks[i].Clicked(gtx) {
			p.ReflowMeasure = reflowMeasures[i]
			a.markDirty()
		}
	}

	// more menu
	menu := func(cl *widget.Clickable) bool {
		if cl.Clicked(gtx) {
			c.panel = panelNone
			return true
		}
		return false
	}
	if menu(&c.mOpen) {
		a.chooseFile()
	}
	if menu(&c.mExport) {
		b.ann.exportNow = true
	}
	if menu(&c.mOCR) {
		a.startOCR(!b.ocr.scanned)
	}
	if menu(&c.mFull) {
		a.toggleFullscreen()
	}
	if menu(&c.mHelp) {
		c.help = true
	}
	if menu(&c.mClose) {
		a.closeBook()
		return true
	}
	return refocus
}

// setTheme switches to a theme (pages, highlights and chrome follow).
func (a *App) setTheme(t imgproc.Theme) {
	a.prefs.Theme = int(t)
	if a.book != nil {
		a.setStyle(func(s *render.Style) { s.Theme = t })
		a.loadAnnots()
	}
	a.markDirty()
}

// contents returns the table of contents: the PDF's own, or chapters
// detected from headings when it has none.
func (b *book) contents() []pdf.OutlineItem {
	if items := b.doc.Outline(); len(items) > 0 {
		return items
	}
	return b.generatedTOC
}
