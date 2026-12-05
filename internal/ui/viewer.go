package ui

import (
	"image"
	"image/color"
	"math"
	"sort"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

const (
	minZoom = 0.1
	maxZoom = 8.0
)

// Viewer shows the pages of a document as one continuous vertical strip.
//
// The scroll position is stored as (anchorPage, anchorFrac): the viewport
// top sits at anchorFrac of anchorPage's height. That survives zoom and
// window resizes without drifting to another place in the book.
type Viewer struct {
	doc *pdf.Document
	r   *render.Renderer

	FitWidth bool
	Spread   bool    // facing pages side by side (see spread.go)
	Zoom     float64 // 1.0 = 100% (1pt = 96/72 px at 1x display scale)

	anchorPage int
	anchorFrac float64
	scrollX    float64

	// per-frame layout, in pixels
	viewSize image.Point
	pxPerPt  float64
	tops     []float64
	heights  []float64
	widths   []float64
	lefts    []float64 // x of each page in the strip (pages share a row in a spread)
	pagePx   []float64 // px per pt of each page (below pxPerPt for pages shrunk to fit)
	sortBuf  []float64 // reused when finding the typical page width
	total    float64
	contentW float64
	gap      float64

	// Shadow is the color of the shadow under pages (none when zero).
	Shadow color.NRGBA

	cursor     f32.Point
	dragging   bool
	dragLast   f32.Point
	barDrag    bool
	barGrabOff float64
	bar        tag // tag for scrollbar events

	pendingZoom *zoomReq

	// PadTop/PadBottom (px) keep the first and last page clear of the
	// reader's top and bottom bars, which are drawn over the pages.
	PadTop, PadBottom int

	pendingPage int
	hasPending  bool
	panning     bool // the current drag pans (otherwise it selects text)
	primary     bool // the current press is the primary (left) button

	textSel
	extras
	finder
	tints
	moved bool // position changed since last check (for saving state)
}

type zoomReq struct {
	factor float64
	at     f32.Point
}

func NewViewer(doc *pdf.Document, r *render.Renderer) *Viewer {
	return &Viewer{doc: doc, r: r, FitWidth: true, Zoom: 1}
}

// Position returns the reading position (page, fraction of page).
func (v *Viewer) Position() (int, float64) { return v.anchorPage, v.anchorFrac }

// SetPosition jumps to a page and fraction within it.
func (v *Viewer) SetPosition(page int, frac float64) {
	v.anchorPage = clampInt(page, 0, v.doc.PageCount()-1)
	v.anchorFrac = frac
	v.moved = true
}

// GoToPage scrolls so page i starts just below the top bar. Before the
// first layout the page sizes are unknown, so the jump is applied then.
func (v *Viewer) GoToPage(i int) {
	if len(v.heights) == 0 {
		v.pendingPage = i
		v.hasPending = true
		v.SetPosition(i, 0)
		return
	}
	v.SetPosition(i, -v.gapFrac(i))
}

// gapFrac is the space kept above a page when jumping to it (a small gap
// plus the top bar drawn over the pages), as a fraction of its height.
func (v *Viewer) gapFrac(i int) float64 {
	if len(v.heights) <= i || v.heights[i] == 0 {
		return 0
	}
	return (v.gap/2 + float64(v.PadTop)) / v.heights[i]
}

// visibleBand is the part of the window not covered by the bars.
func (v *Viewer) visibleBand() (top, bottom int) {
	top, bottom = v.PadTop, v.viewSize.Y-v.PadBottom
	if bottom-top < v.viewSize.Y/3 { // tiny window: ignore the bars
		return 0, v.viewSize.Y
	}
	return top, bottom
}

// TakeMoved reports whether the position changed since the last call.
func (v *Viewer) TakeMoved() bool { m := v.moved; v.moved = false; return m }

// CurrentPage is the page considered "being read": the one under a line
// one third down the window.
func (v *Viewer) CurrentPage() int {
	if len(v.tops) == 0 {
		return v.anchorPage
	}
	top, bottom := v.visibleBand()
	return v.pageAt(v.scrollY() + float64(top+(bottom-top)/3))
}

// ZoomBy multiplies the zoom, keeping the window center fixed.
func (v *Viewer) ZoomBy(f float64) {
	v.pendingZoom = &zoomReq{factor: f, at: f32.Pt(float32(v.viewSize.X)/2, float32(v.viewSize.Y)/2)}
}

// SetFitWidth switches back to fit-width mode.
func (v *Viewer) SetFitWidth() { v.FitWidth = true; v.moved = true }

// EffectiveZoom is the zoom used in the last frame (for display).
func (v *Viewer) EffectiveZoom() float64 { return v.Zoom }

// ScrollBy moves the view by dy pixels (positive = down).
func (v *Viewer) ScrollBy(dx, dy float64) {
	if len(v.tops) == 0 {
		return
	}
	v.setScrollY(v.scrollY() + dy)
	v.scrollX += dx
	v.clampX()
	v.moved = true
}

// PageStep scrolls one window height (minus a little overlap).
// It moves by the part not covered by the bars, so no line is skipped.
func (v *Viewer) PageStep(dir float64) {
	top, bottom := v.visibleBand()
	v.ScrollBy(0, dir*float64(bottom-top)*0.9)
}

func (v *Viewer) effSize(i int, st render.Style) pdf.Size {
	s := v.doc.PageSize(i)
	if c := st.PageCrop(i); c != (pdf.Crop{}) {
		s.W *= c.X1 - c.X0
		s.H *= c.Y1 - c.Y0
	}
	return s
}

// computeLayout fills tops/heights/widths/lefts for the current zoom and
// window. In spread mode facing pages share a row (see spreadPairs).
func (v *Viewer) computeLayout(gtx layout.Context, st render.Style) {
	n := v.doc.PageCount()
	if cap(v.tops) < n {
		v.tops = make([]float64, n)
		v.heights = make([]float64, n)
		v.widths = make([]float64, n)
		v.lefts = make([]float64, n)
		v.pagePx = make([]float64, n)
	}
	v.tops, v.heights, v.widths, v.lefts, v.pagePx = v.tops[:n], v.heights[:n], v.widths[:n], v.lefts[:n], v.pagePx[:n]
	v.gap = float64(gtx.Dp(16))
	gutter := 0.0
	var pairs []bool
	if v.Spread {
		gutter = float64(gtx.Dp(spreadGutter))
		pairs = v.spreadPairs()
	}
	pxPerPtAt1 := float64(gtx.Metric.PxPerDp) * 96 / 72

	// Fit width fits the book's typical page, not its widest: one scanned
	// spread or fold-out at the back would otherwise shrink every page.
	// Pages wider than the window are shrunk to fit on their own. A
	// spread fits two typical pages into the window, height included.
	fitMax := math.Inf(1)
	if v.FitWidth {
		avail := float64(v.viewSize.X) - 2*v.gap
		if v.Spread {
			tw, th := v.typicalSize(st)
			availH := float64(v.viewSize.Y-v.PadTop-v.PadBottom) - 2*v.gap
			z := (avail - gutter) / (2 * tw * pxPerPtAt1)
			if availH > 0 {
				z = math.Min(z, availH/(th*pxPerPtAt1))
			}
			v.Zoom = clampF(z, minZoom, maxZoom)
		} else {
			tw, _ := v.typicalSize(st)
			v.Zoom = clampF(avail/(tw*pxPerPtAt1), minZoom, maxZoom)
		}
		if avail > 0 {
			fitMax = avail
		}
	}
	v.pxPerPt = v.Zoom * pxPerPtAt1

	size := func(i int, max float64) {
		s := v.effSize(i, st)
		px := v.pxPerPt
		if s.W*px > max {
			px = max / s.W
		}
		v.pagePx[i] = px
		// At least 1px so tiny pages never cause divisions by zero.
		v.widths[i] = math.Max(1, math.Round(s.W*px))
		v.heights[i] = math.Max(1, math.Round(s.H*px))
	}
	y := v.gap + float64(v.PadTop)
	widest := 0.0
	for i := 0; i < n; i++ {
		if i+1 < n && pairs != nil && pairs[i] {
			half := (fitMax - gutter) / 2
			size(i, half)
			size(i+1, half)
			v.tops[i], v.tops[i+1] = y, y
			v.lefts[i], v.lefts[i+1] = 0, v.widths[i]+gutter // relative to the row for now
			widest = math.Max(widest, v.widths[i]+gutter+v.widths[i+1])
			y += math.Max(v.heights[i], v.heights[i+1]) + v.gap
			i++
			continue
		}
		size(i, fitMax)
		v.tops[i], v.lefts[i] = y, 0
		widest = math.Max(widest, v.widths[i])
		y += v.heights[i] + v.gap
	}
	// center each row in the widest one
	for i := 0; i < n; i++ {
		row := v.widths[i]
		if e := v.rowEnd(i); e > i {
			row = v.lefts[e] + v.widths[e]
		}
		off := (widest - row) / 2
		for k := i; k <= v.rowEnd(i); k++ {
			v.lefts[k] += off
		}
		i = v.rowEnd(i)
	}
	v.total = y + float64(v.PadBottom)
	v.contentW = widest + 2*v.gap
	v.clampX()
}

// typicalSize is the median page width and height in points: what most
// pages of the book measure, ignoring a few oversized ones.
func (v *Viewer) typicalSize(st render.Style) (w, h float64) {
	n := v.doc.PageCount()
	if n == 0 {
		return 1, 1
	}
	median := func(f func(pdf.Size) float64) float64 {
		v.sortBuf = v.sortBuf[:0]
		for i := 0; i < n; i++ {
			v.sortBuf = append(v.sortBuf, f(v.effSize(i, st)))
		}
		sort.Float64s(v.sortBuf)
		return math.Max(1, v.sortBuf[n/2])
	}
	return median(func(s pdf.Size) float64 { return s.W }), median(func(s pdf.Size) float64 { return s.H })
}

// pageDPI is the resolution page i is drawn at.
func (v *Viewer) pageDPI(i int) int {
	if i < len(v.pagePx) && v.pagePx[i] > 0 {
		return int(math.Round(v.pagePx[i] * 72))
	}
	return int(math.Round(v.pxPerPt * 72))
}

func (v *Viewer) scrollY() float64 {
	if len(v.tops) == 0 {
		return 0
	}
	p := clampInt(v.anchorPage, 0, len(v.tops)-1)
	return v.tops[p] + v.anchorFrac*v.heights[p]
}

func (v *Viewer) maxScrollY() float64 { return math.Max(0, v.total-float64(v.viewSize.Y)) }

func (v *Viewer) setScrollY(y float64) {
	y = clampF(y, 0, v.maxScrollY())
	p := v.pageAt(y)
	v.anchorPage = p
	v.anchorFrac = 0
	if v.heights[p] > 0 {
		v.anchorFrac = (y - v.tops[p]) / v.heights[p]
	}
}

// pageAt returns the last page whose top is at or above y (the left
// page of a spread).
func (v *Viewer) pageAt(y float64) int {
	i := sort.Search(len(v.tops), func(i int) bool { return v.tops[i] > y })
	i = clampInt(i-1, 0, len(v.tops)-1)
	for i > 0 && v.tops[i-1] == v.tops[i] {
		i--
	}
	return i
}

func (v *Viewer) clampX() {
	v.scrollX = clampF(v.scrollX, 0, math.Max(0, v.contentW-float64(v.viewSize.X)))
}

// applyZoom changes the zoom so the document point under `at` stays put.
func (v *Viewer) applyZoom(gtx layout.Context, st render.Style, z zoomReq) {
	oldPx := v.pxPerPt
	docY := v.scrollY() + float64(z.at.Y)
	page := v.pageAt(docY)
	frac := 0.0
	if h := v.heights[page]; h > 0 {
		frac = (docY - v.tops[page]) / h
	}
	docX := (v.scrollX + float64(z.at.X)) / oldPx

	v.FitWidth = false
	v.Zoom = clampF(v.Zoom*z.factor, minZoom, maxZoom)
	v.computeLayout(gtx, st)

	newDocY := v.tops[page] + frac*v.heights[page]
	v.setScrollY(newDocY - float64(z.at.Y))
	v.scrollX = docX*v.pxPerPt - float64(z.at.X)
	v.clampX()
	v.moved = true
}

func (v *Viewer) handleInput(gtx layout.Context, st render.Style) {
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  v,
			Kinds:   pointer.Scroll | pointer.Move | pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
			ScrollX: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
		})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Move:
			v.cursor = e.Position
			v.updateHover(e.Position, e.Time, st)
			v.rulerByKeys = false // the mouse moves the ruler again
		case pointer.Scroll:
			v.cursor = e.Position
			if e.Modifiers.Contain(ctrlMod) {
				f := math.Pow(1.0025, -float64(e.Scroll.Y))
				v.applyZoom(gtx, st, zoomReq{factor: clampF(f, 0.75, 1.33), at: e.Position})
			} else {
				dx, dy := float64(e.Scroll.X), float64(e.Scroll.Y)
				if e.Modifiers.Contain(shiftMod) && dx == 0 {
					dx, dy = dy, 0
				}
				v.ScrollBy(dx, dy)
			}
		case pointer.Press:
			// Clicking the page takes keyboard focus away from text boxes.
			gtx.Execute(key.FocusCmd{})
			v.dragging = true
			v.dragLast = e.Position
			// Left button on text selects; elsewhere, or with the middle
			// button, the drag pans the page.
			v.primary = e.Buttons.Contain(pointer.ButtonPrimary)
			v.panning = !v.primary || !v.pressText(e.Position, e.Time, st)
			if v.panning {
				v.pressPos, v.dragged = e.Position, false
			}
		case pointer.Drag:
			if !v.dragging {
				break
			}
			if v.panning {
				d := e.Position.Sub(v.dragLast)
				v.dragLast = e.Position
				if d := e.Position.Sub(v.pressPos); d.X*d.X+d.Y*d.Y > 16 {
					v.dragged = true
				}
				v.ScrollBy(-float64(d.X), -float64(d.Y))
			} else {
				v.dragText(e.Position, st)
			}
		case pointer.Release:
			if v.dragging && !v.panning {
				v.releaseText(e.Position, st)
			} else if v.dragging && !v.dragged {
				v.hasSel = false
				if l, ok := v.linkAt(e.Position, st); ok && v.primary {
					v.events = append(v.events, ViewerEvent{Kind: EventLinkClicked, Link: l, At: e.Position.Round()})
				} else {
					v.events = append(v.events, ViewerEvent{Kind: EventClicked, At: e.Position.Round()})
				}
			}
			v.dragging = false
		case pointer.Cancel:
			v.dragging, v.selecting = false, false
		}
	}
}

func (v *Viewer) handleScrollbar(gtx layout.Context, track image.Rectangle, thumbTop, thumbH float64) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &v.bar, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		y := float64(e.Position.Y)
		switch e.Kind {
		case pointer.Press:
			v.barDrag = true
			if y >= thumbTop && y <= thumbTop+thumbH {
				v.barGrabOff = y - thumbTop
			} else {
				v.barGrabOff = thumbH / 2
			}
			fallthrough
		case pointer.Drag:
			if v.barDrag {
				free := float64(track.Dy()) - thumbH
				if free > 0 {
					v.setScrollY((y - v.barGrabOff) / free * v.maxScrollY())
					v.moved = true
					gtx.Execute(op.InvalidateCmd{})
				}
			}
		case pointer.Release, pointer.Cancel:
			v.barDrag = false
		}
	}
}

// Layout draws the pages and requests renders for what is visible.
func (v *Viewer) Layout(gtx layout.Context, bg, paper, accent color.NRGBA) layout.Dimensions {
	v.selScreen = image.Rectangle{}
	clear(v.markScreen)
	v.viewSize = gtx.Constraints.Max
	st := v.r.Style()
	v.computeLayout(gtx, st)
	if v.hasPending { // a page jump requested before sizes were known
		v.hasPending = false
		v.SetPosition(v.pendingPage, -v.gapFrac(v.pendingPage))
	}
	v.handleInput(gtx, st)
	if z := v.pendingZoom; z != nil {
		v.pendingZoom = nil
		v.applyZoom(gtx, st, *z)
	}
	// Re-clamp: the window or document size may have changed.
	v.setScrollY(v.scrollY())

	area := clip.Rect{Max: v.viewSize}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, bg)
	event.Op(gtx.Ops, v)

	sy := v.scrollY()
	offX := -v.scrollX
	if v.contentW < float64(v.viewSize.X) {
		offX = (float64(v.viewSize.X) - v.contentW) / 2
	}
	first := v.pageAt(sy)
	last := v.rowEnd(v.pageAt(sy + float64(v.viewSize.Y)))
	v.r.Want(v.wantKeys(first, last, v.r.Cached))
	v.prefetchLayouts(first, last)

	for i := first; i <= last; i++ {
		x := offX + v.gap + v.lefts[i]
		y := v.tops[i] - sy
		v.drawPage(gtx, i, v.pageDPI(i), image.Pt(int(math.Round(x)), int(math.Round(y))), paper, accent, st)
	}

	// Hand cursor over links.
	for i := first; i <= last; i++ {
		for _, l := range v.pageLinks(i) {
			a := clip.Rect(v.normToView(i, l.Rect, st)).Push(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			a.Pop()
		}
	}
	v.sweepTints()
	v.drawSpeaking(gtx, st, accent)
	v.drawRuler(gtx, st, accent)
	v.drawScrollbar(gtx, sy)
	area.Pop()
	return layout.Dimensions{Size: v.viewSize}
}

// wantKeys lists the renders pages first..last need, most urgent first.
// A visible page with no image yet gets a quick low-resolution pass
// before any sharp render, so it never shows as blank paper for long;
// the sharp image replaces the scaled-up preview when it lands.
func (v *Viewer) wantKeys(first, last int, cached func(int) bool) []render.Key {
	want := make([]render.Key, 0, 2*(last-first+1)+3)
	for i := first; i <= last; i++ {
		if !cached(i) {
			want = append(want, render.Key{Page: i, DPI: previewDPI(v.pageDPI(i))})
		}
	}
	for i := first; i <= last; i++ {
		want = append(want, render.Key{Page: i, DPI: v.pageDPI(i)})
	}
	// Prefetch: two pages ahead, one behind.
	for _, i := range []int{last + 1, last + 2, first - 1} {
		if i >= 0 && i < len(v.tops) {
			want = append(want, render.Key{Page: i, DPI: v.pageDPI(i)})
		}
	}
	return want
}

// previewDPI is the resolution of the quick first pass: a quarter of the
// sharp one (a sixteenth of the pixels), enough to show the page's shape.
func previewDPI(dpi int) int { return max(18, dpi/4) }

func (v *Viewer) drawPage(gtx layout.Context, i, dpi int, at image.Point, paper, accent color.NRGBA, st render.Style) {
	w, h := int(v.widths[i]), int(v.heights[i])
	defer op.Offset(at).Push(gtx.Ops).Pop()

	// paper resting on the desk: a close contact shadow and a wide soft one
	if v.Shadow.A > 0 {
		sp := palette{shadow: v.Shadow}
		rect := image.Rect(0, 0, w, h)
		softShadow(gtx, sp, rect, 0, 1, 2, 0.12)
		softShadow(gtx, sp, rect, 0, 6, 20, 0.08)
	}

	defer clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
	pointer.CursorText.Add(gtx.Ops)
	if e, _ := v.r.Best(i, dpi); e == nil {
		paint.Fill(gtx.Ops, paper)
	} else {
		sx := float32(w) / float32(e.Size.X)
		sy := float32(h) / float32(e.Size.Y)
		t := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(sx, sy))).Push(gtx.Ops)
		c := clip.Rect{Max: e.Size}.Push(gtx.Ops)
		e.Op.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		c.Pop()
		v.drawTints(gtx, i, e, st)
		t.Pop()
	}
	v.drawOverlays(gtx, i, w, h, st, accent, at)
}

func (v *Viewer) drawScrollbar(gtx layout.Context, sy float64) {
	viewH := float64(v.viewSize.Y)
	if v.total <= viewH {
		return
	}
	width := gtx.Dp(unit.Dp(10))
	track := image.Rect(v.viewSize.X-width, 0, v.viewSize.X, v.viewSize.Y)
	thumbH := math.Max(float64(gtx.Dp(32)), viewH*viewH/v.total)
	thumbTop := 0.0
	if m := v.maxScrollY(); m > 0 {
		thumbTop = sy / m * (viewH - thumbH)
	}

	st := op.Offset(track.Min).Push(gtx.Ops)
	local := image.Rectangle{Max: track.Size()}
	a := clip.Rect(local).Push(gtx.Ops)
	event.Op(gtx.Ops, &v.bar)
	pointer.CursorDefault.Add(gtx.Ops)
	a.Pop()
	v.handleScrollbar(gtx, local, thumbTop, thumbH)

	alpha := uint8(90)
	if v.barDrag {
		alpha = 160
	}
	pad := gtx.Dp(2)
	thumb := image.Rect(pad, int(thumbTop), width-pad, int(thumbTop+thumbH))
	paint.FillShape(gtx.Ops, color.NRGBA{R: 128, G: 128, B: 128, A: alpha},
		clip.UniformRRect(thumb, gtx.Dp(4)).Op(gtx.Ops))
	st.Pop()
}

func clampF(x, lo, hi float64) float64 {
	if hi < lo {
		return lo
	}
	return math.Min(math.Max(x, lo), hi)
}

func clampInt(x, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return min(max(x, lo), hi)
}
