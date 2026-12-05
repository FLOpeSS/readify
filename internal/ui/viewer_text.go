package ui

import (
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

// Mark is a highlight drawn on a page.
type Mark struct {
	ID      int64
	Rects   []pdf.Rect  // normalized full-page coordinates
	Color   color.NRGBA // its RGB is the mark's color (the page blends it in; see multiply.go)
	HasNote bool
}

// ViewerEventKind says what happened in the viewer.
type ViewerEventKind int

const (
	// EventSelected: the user finished selecting text (Page, Start, End).
	EventSelected ViewerEventKind = iota
	// EventMarkClicked: the user clicked a highlight (ID).
	EventMarkClicked
	// EventClicked: a plain click that hit nothing interesting.
	EventClicked
	// EventLinkClicked: the user clicked a link (Link).
	EventLinkClicked
)

// ViewerEvent is reported to the app through Events.
type ViewerEvent struct {
	Kind             ViewerEventKind
	Page, Start, End int
	ID               int64
	Link             pdf.Link
	At               image.Point // window position to anchor a popup
}

// selection state, embedded in Viewer
type textSel struct {
	// Text layouts, shared with background extraction goroutines.
	layoutMu      sync.Mutex
	layouts       map[int]*pdf.TextLayout
	layoutPending map[int]bool
	layoutWG      sync.WaitGroup
	layoutClosed  bool

	// Scanned pages: highlights snap to the printed words (see inkFor).
	Scanned    bool
	Invalidate func() // redraw when an ink map is ready
	ink        map[int]*pdf.InkMask
	inkPending map[int]bool

	selPage     int
	selA, selF  int // caret positions (char index boundaries) of anchor and focus
	selSpan     int // pages from the anchor's page to the focus's (a drag across a page break)
	hasSel      bool
	selecting   bool
	pressPos    f32.Point
	dragged     bool // the pointer moved since the press (a drag, not a click)
	lastClickAt time.Duration
	lastClickP  f32.Point
	clicks      int

	marks      map[int][]Mark
	bookmarks  map[int]bool
	events     []ViewerEvent
	selScreen  image.Rectangle           // selection bounds in viewer coordinates (last frame)
	markScreen map[int64]image.Rectangle // highlight bounds in viewer coordinates (last frame)
}

// MarkBounds is where highlight id was drawn in the last frame (empty when
// off screen), in viewer coordinates.
func (v *Viewer) MarkBounds(id int64) image.Rectangle { return v.markScreen[id] }

// SetMarks replaces the highlights and bookmarks drawn on the pages.
func (v *Viewer) SetMarks(marks map[int][]Mark, bookmarks map[int]bool) {
	v.marks, v.bookmarks = marks, bookmarks
	clear(v.tintCache)
}

// Events returns and clears the events since the last call.
func (v *Viewer) Events() []ViewerEvent {
	e := v.events
	v.events = nil
	return e
}

// Selection returns the current text selection.
func (v *Viewer) Selection() (page, start, end int, ok bool) {
	if !v.hasSel {
		return 0, 0, 0, false
	}
	s, e := min(v.selA, v.selF), max(v.selA, v.selF)
	return v.selPage, s, e, e > s
}

// SelectionRanges returns the selection as one char range per page, in
// page order: a drag across a page break selects the end of one page and
// the start of the next.
func (v *Viewer) SelectionRanges() []pageRange {
	if !v.hasSel {
		return nil
	}
	if v.selSpan == 0 {
		if _, s, e, ok := v.Selection(); ok {
			return []pageRange{{v.selPage, s, e}}
		}
		return nil
	}
	p0, c0, p1, c1 := v.selPage, v.selA, v.selPage+v.selSpan, v.selF
	if v.selSpan < 0 {
		p0, c0, p1, c1 = p1, c1, p0, c0
	}
	var out []pageRange
	for p := p0; p <= p1; p++ {
		l := v.TextLayout(p)
		if l == nil {
			continue
		}
		s, e := 0, len(l.Chars)
		if p == p0 {
			s = c0
		}
		if p == p1 {
			e = c1
		}
		if e > s {
			out = append(out, pageRange{p, s, e})
		}
	}
	return out
}

// SelectionBounds is the selection's bounding box in viewer coordinates
// as drawn in the last frame (empty when off screen).
func (v *Viewer) SelectionBounds() image.Rectangle { return v.selScreen }

// ClearSelection removes the selection.
func (v *Viewer) ClearSelection() { v.hasSel, v.selecting, v.selSpan = false, false, 0 }

// TextLayout returns the text layout of page i. Visible pages are
// extracted ahead of time in the background (prefetchLayouts), so this
// normally returns a cached layout; otherwise it extracts synchronously.
func (v *Viewer) TextLayout(i int) *pdf.TextLayout {
	if l := v.cachedLayout(i); l != nil {
		return l
	}
	l, err := v.doc.TextLayout(i)
	if err != nil {
		return nil
	}
	v.storeLayout(i, l)
	return l
}

func (v *Viewer) cachedLayout(i int) *pdf.TextLayout {
	v.layoutMu.Lock()
	defer v.layoutMu.Unlock()
	return v.layouts[i]
}

func (v *Viewer) storeLayout(i int, l *pdf.TextLayout) {
	v.layoutMu.Lock()
	defer v.layoutMu.Unlock()
	if v.layouts == nil || len(v.layouts) > 40 {
		v.layouts = map[int]*pdf.TextLayout{} // simple bound; layouts are cheap to rebuild
	}
	v.layouts[i] = l
}

// snap fits a highlight rectangle of page i to the printed word under it
// on scanned pages, whose text layer positions are often a little off.
// Until the page's ink map is ready (it is made in the background) the
// rectangle is drawn as the text layer has it.
func (v *Viewer) snap(i int, r pdf.Rect) pdf.Rect {
	if !v.Scanned {
		return r
	}
	return v.inkFor(i).Snap(r) // nil-safe
}

func (v *Viewer) inkFor(i int) *pdf.InkMask {
	v.layoutMu.Lock()
	defer v.layoutMu.Unlock()
	if m := v.ink[i]; m != nil || v.layoutClosed || v.inkPending[i] {
		return m
	}
	if v.inkPending == nil {
		v.inkPending = map[int]bool{}
	}
	v.inkPending[i] = true
	v.layoutWG.Add(1)
	go func() {
		defer v.layoutWG.Done()
		m, err := v.doc.InkMask(i, 120)
		v.layoutMu.Lock()
		delete(v.inkPending, i)
		if err == nil {
			if v.ink == nil || len(v.ink) > 8 {
				v.ink = map[int]*pdf.InkMask{} // a few pages: highlights are near
			}
			v.ink[i] = m
		}
		v.layoutMu.Unlock()
		if err == nil && v.Invalidate != nil {
			v.Invalidate()
		}
	}()
	return nil
}

// prefetchLayouts extracts the text of the given pages in the background,
// so pressing on a page never waits for PDFium.
func (v *Viewer) prefetchLayouts(first, last int) {
	v.layoutMu.Lock()
	defer v.layoutMu.Unlock()
	if v.layoutClosed {
		return
	}
	if v.layoutPending == nil {
		v.layoutPending = map[int]bool{}
	}
	for i := first; i <= last; i++ {
		if v.layouts[i] != nil || v.layoutPending[i] {
			continue
		}
		v.layoutPending[i] = true
		v.layoutWG.Add(1)
		go func(i int) {
			defer v.layoutWG.Done()
			l, err := v.doc.TextLayout(i)
			if err == nil {
				v.storeLayout(i, l)
			}
			if links, err := v.doc.Links(i); err == nil {
				v.storeLinks(i, links)
			}
			v.layoutMu.Lock()
			delete(v.layoutPending, i)
			v.layoutMu.Unlock()
			if err == nil && v.Invalidate != nil {
				v.Invalidate() // search marks and counts wait for the text
			}
		}(i)
	}
}

// Close waits for background text extraction; call before closing the
// document.
func (v *Viewer) Close() {
	v.layoutMu.Lock()
	v.layoutClosed = true
	v.layoutMu.Unlock()
	v.layoutWG.Wait()
}

// pageRect returns where page i is drawn, in viewer coordinates.
func (v *Viewer) pageRect(i int) image.Rectangle {
	offX := -v.scrollX
	if v.contentW < float64(v.viewSize.X) {
		offX = (float64(v.viewSize.X) - v.contentW) / 2
	}
	x := math.Round(offX + v.gap + v.lefts[i])
	y := math.Round(v.tops[i] - v.scrollY())
	return image.Rect(int(x), int(y), int(x+v.widths[i]), int(y+v.heights[i]))
}

// toPage converts a viewer point to (page, normalized full-page coords).
// clampTo >= 0 forces that page (used while extending a selection).
func (v *Viewer) toPage(p f32.Point, st render.Style, clampTo int) (page int, x, y float64, ok bool) {
	if len(v.tops) == 0 {
		return 0, 0, 0, false
	}
	page = clampTo
	if page < 0 {
		page = v.pageUnder(p)
	}
	r := v.pageRect(page)
	if clampTo < 0 && !(image.Point{X: int(p.X), Y: int(p.Y)}).In(r) {
		return 0, 0, 0, false
	}
	nx := (float64(p.X) - float64(r.Min.X)) / float64(r.Dx())
	ny := (float64(p.Y) - float64(r.Min.Y)) / float64(r.Dy())
	if clampTo >= 0 {
		nx, ny = clampF(nx, 0, 1), clampF(ny, 0, 1)
	}
	c := st.PageCrop(page)
	if c == (pdf.Crop{}) {
		c = pdf.Crop{X0: 0, Y0: 0, X1: 1, Y1: 1}
	}
	return page, c.X0 + nx*(c.X1-c.X0), c.Y0 + ny*(c.Y1-c.Y0), true
}

// markAt returns the highlight under a viewer point.
func (v *Viewer) markAt(p f32.Point, st render.Style) (int64, bool) {
	page, x, y, ok := v.toPage(p, st, -1)
	if !ok {
		return 0, false
	}
	for _, m := range v.marks[page] {
		for _, r := range m.Rects {
			if r.Contains(x, y) {
				return m.ID, true
			}
		}
	}
	return 0, false
}

// pressText handles a primary press. It returns false when the press is
// not on text, so the caller can start panning instead.
func (v *Viewer) pressText(e f32.Point, now time.Duration, st render.Style) bool {
	v.pressPos, v.dragged = e, false
	// Multi-click detection, counting only presses that land on text (a
	// pan followed by a click must not count as a double-click).
	countClick := func() {
		d := e.Sub(v.lastClickP)
		if now-v.lastClickAt < 400*time.Millisecond && d.X*d.X+d.Y*d.Y < 36 {
			v.clicks++
		} else {
			v.clicks = 1
		}
		v.lastClickAt, v.lastClickP = now, e
	}

	page, x, y, ok := v.toPage(e, st, -1)
	if !ok {
		return false
	}
	l := v.TextLayout(page)
	if l == nil {
		return false
	}
	k, after, ok := l.HitTest(x, y)
	if !ok {
		v.clicks = 0
		// Not near text: keep clicks on highlights working, otherwise pan.
		_, onMark := v.markAt(e, st)
		if onMark {
			v.selecting = false
			return true
		}
		return false
	}
	countClick()
	if v.clicks >= 2 {
		s, en := l.WordAt(k)
		v.selPage, v.selA, v.selF, v.hasSel, v.selSpan = page, s, en, true, 0
		v.selecting = false
		v.dragged = true // counts as a finished selection on release
		return true
	}
	caret := k
	if after {
		caret++
	}
	v.selPage, v.selA, v.selF, v.selSpan = page, caret, caret, 0
	v.selecting, v.hasSel = true, false
	return true
}

func (v *Viewer) dragText(e f32.Point, st render.Style) {
	if !v.selecting {
		return
	}
	if d := e.Sub(v.pressPos); d.X*d.X+d.Y*d.Y > 16 {
		v.dragged = true
	}
	// Over another page the selection runs onto it; off the pages (in a
	// gap or margin) it stays on the page it reached.
	page, x, y, over := v.toPage(e, st, -1)
	if !over {
		page = v.selPage + v.selSpan
		_, x, y, _ = v.toPage(e, st, page)
	}
	l := v.TextLayout(page)
	if l == nil {
		return
	}
	if k, after, ok := l.HitTest(x, y); ok {
		if after {
			k++
		}
		v.selSpan, v.selF = page-v.selPage, k
		v.hasSel = v.selSpan != 0 || v.selF != v.selA
	}
}

func (v *Viewer) releaseText(e f32.Point, st render.Style) {
	wasSelecting := v.selecting
	v.selecting = false
	if v.dragged && v.hasSel {
		_, s, en, _ := v.Selection()
		v.events = append(v.events, ViewerEvent{Kind: EventSelected, Page: v.selPage, Start: s, End: en, At: e.Round()})
		return
	}
	// a click
	v.hasSel = false
	if l, ok := v.linkAt(e, st); ok && !v.dragged {
		v.events = append(v.events, ViewerEvent{Kind: EventLinkClicked, Link: l, At: e.Round()})
		return
	}
	if id, ok := v.markAt(e, st); ok {
		v.events = append(v.events, ViewerEvent{Kind: EventMarkClicked, ID: id, At: e.Round()})
		return
	}
	if wasSelecting || !v.dragged {
		v.events = append(v.events, ViewerEvent{Kind: EventClicked, At: e.Round()})
	}
}

// drawOverlays paints highlights, the selection and the bookmark ribbon on
// page i, whose image occupies (0,0)-(w,h) in the current transform.
func (v *Viewer) drawOverlays(gtx layout.Context, i, w, h int, st render.Style, accent color.NRGBA, at image.Point) {
	c := st.PageCrop(i)
	if c == (pdf.Crop{}) {
		c = pdf.Crop{X0: 0, Y0: 0, X1: 1, Y1: 1}
	}
	toScreen := func(r pdf.Rect) image.Rectangle {
		sx := float64(w) / (c.X1 - c.X0)
		sy := float64(h) / (c.Y1 - c.Y0)
		// pad a little: glyph boxes are tight
		pad := 0.15 * (r.Y1 - r.Y0) * sy
		return image.Rect(
			int(math.Floor((r.X0-c.X0)*sx-pad/2)), int(math.Floor((r.Y0-c.Y0)*sy-pad)),
			int(math.Ceil((r.X1-c.X0)*sx+pad/2)), int(math.Ceil((r.Y1-c.Y0)*sy+pad/2)))
	}
	for _, m := range v.marks[i] {
		// the color itself is blended into the page image (drawTints)
		col := m.Color
		var bounds image.Rectangle
		for _, r := range m.Rects {
			bounds = bounds.Union(toScreen(v.snap(i, r)))
		}
		if v.markScreen == nil {
			v.markScreen = map[int64]image.Rectangle{}
		}
		v.markScreen[m.ID] = bounds.Add(at)
		if m.HasNote && len(m.Rects) > 0 {
			last := toScreen(m.Rects[len(m.Rects)-1])
			d := gtx.Dp(7)
			dot := image.Rect(last.Max.X-d/2, last.Min.Y-d/2, last.Max.X+d/2, last.Min.Y+d/2)
			solid := col
			solid.A = 255
			paint.FillShape(gtx.Ops, solid, clip.Ellipse(dot).Op(gtx.Ops))
		}
	}
	v.drawFinds(gtx, i, toScreen)
	for _, rg := range v.SelectionRanges() {
		if rg.Page != i {
			continue
		}
		if l := v.cachedLayout(i); l != nil {
			sel := accent
			sel.A = 80
			var bounds image.Rectangle
			for _, r := range l.Rects(rg.Start, rg.End) {
				sr := toScreen(v.snap(i, r))
				paint.FillShape(gtx.Ops, sel, clip.Rect(sr).Op())
				bounds = bounds.Union(sr)
			}
			v.selScreen = v.selScreen.Union(bounds.Add(at))
		}
	}
	if v.bookmarks[i] {
		bw, bh := gtx.Dp(14), gtx.Dp(26)
		x := w - gtx.Dp(28)
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(float32(x), 0))
		p.LineTo(f32.Pt(float32(x+bw), 0))
		p.LineTo(f32.Pt(float32(x+bw), float32(bh)))
		p.LineTo(f32.Pt(float32(x+bw/2), float32(bh-bw/2)))
		p.LineTo(f32.Pt(float32(x), float32(bh)))
		p.Close()
		ribbon := accent
		paint.FillShape(gtx.Ops, ribbon, clip.Outline{Path: p.End()}.Op())
	}
}
