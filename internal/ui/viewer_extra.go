package ui

import (
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

// extras holds links, history, read-aloud highlight and the reading
// ruler; embedded in Viewer.
type extras struct {
	links map[int][]pdf.Link // guarded by layoutMu, filled by prefetchLayouts

	hoverLink  pdf.Link
	hoverOK    bool
	hoverAt    image.Point
	hoverSince time.Duration

	back, forward []position

	speakOn                   bool
	speakPage, speakS, speakE int

	Ruler       bool
	rulerPage   int
	rulerLine   int
	rulerByKeys bool // last moved with the keyboard (ignore the resting mouse)
}

type position struct {
	page int
	frac float64
}

// ---------------------------------------------------------------- links

func (v *Viewer) pageLinks(i int) []pdf.Link {
	v.layoutMu.Lock()
	defer v.layoutMu.Unlock()
	return v.links[i]
}

func (v *Viewer) storeLinks(i int, l []pdf.Link) {
	v.layoutMu.Lock()
	defer v.layoutMu.Unlock()
	if v.links == nil || len(v.links) > 40 {
		v.links = map[int][]pdf.Link{}
	}
	v.links[i] = l
}

// linkAt returns the link under a viewer point.
func (v *Viewer) linkAt(p f32.Point, st render.Style) (pdf.Link, bool) {
	page, x, y, ok := v.toPage(p, st, -1)
	if !ok {
		return pdf.Link{}, false
	}
	for _, l := range v.pageLinks(page) {
		if l.Rect.Contains(x, y) {
			return l, true
		}
	}
	return pdf.Link{}, false
}

func (v *Viewer) updateHover(p f32.Point, now time.Duration, st render.Style) {
	l, ok := v.linkAt(p, st)
	if !ok {
		v.hoverOK = false
		return
	}
	if !v.hoverOK || l != v.hoverLink {
		v.hoverSince = now
	}
	v.hoverLink, v.hoverOK, v.hoverAt = l, true, p.Round()
}

// HoverLink returns the link under the pointer, where, and since when.
func (v *Viewer) HoverLink() (pdf.Link, image.Point, time.Duration, bool) {
	return v.hoverLink, v.hoverAt, v.hoverSince, v.hoverOK && !v.dragging
}

// ---------------------------------------------------------------- history

func (v *Viewer) here() position { return position{v.anchorPage, v.anchorFrac} }

// JumpTo goes to height y (normalized, -1 = top) of page, remembering the
// current place so Back returns to it.
func (v *Viewer) JumpTo(page int, y float64) {
	v.back = append(v.back, v.here())
	if len(v.back) > 100 {
		v.back = v.back[1:]
	}
	v.forward = v.forward[:0]
	v.goToY(page, y)
}

// goToY shows height y of a page near the top of the window.
func (v *Viewer) goToY(page int, y float64) {
	page = clampInt(page, 0, v.doc.PageCount()-1)
	if y < 0 || page >= len(v.heights) {
		v.GoToPage(page) // also covers jumps before the first layout
		return
	}
	// y is in full-page coordinates; convert to the displayed (cropped) page.
	c := v.r.Style().PageCrop(page)
	if c == (pdf.Crop{}) {
		c = pdf.Crop{X0: 0, Y0: 0, X1: 1, Y1: 1}
	}
	frac := (y - c.Y0) / (c.Y1 - c.Y0)
	v.SetPosition(page, frac-0.03-float64(v.PadTop)/max(1, v.heights[page]))
}

// Back returns to where the last jump started.
func (v *Viewer) Back() bool {
	if len(v.back) == 0 {
		return false
	}
	p := v.back[len(v.back)-1]
	v.back = v.back[:len(v.back)-1]
	v.forward = append(v.forward, v.here())
	v.SetPosition(p.page, p.frac)
	return true
}

// Forward undoes Back.
func (v *Viewer) Forward() bool {
	if len(v.forward) == 0 {
		return false
	}
	p := v.forward[len(v.forward)-1]
	v.forward = v.forward[:len(v.forward)-1]
	v.back = append(v.back, v.here())
	v.SetPosition(p.page, p.frac)
	return true
}

// ---------------------------------------------------------------- speaking

// SetSpeaking highlights the sentence being read (on=false clears it).
func (v *Viewer) SetSpeaking(on bool, page, start, end int) {
	v.speakOn, v.speakPage, v.speakS, v.speakE = on, page, start, end
}

// normToView converts a full-page normalized rect to viewer coordinates.
func (v *Viewer) normToView(page int, r pdf.Rect, st render.Style) image.Rectangle {
	c := st.PageCrop(page)
	if c == (pdf.Crop{}) {
		c = pdf.Crop{X0: 0, Y0: 0, X1: 1, Y1: 1}
	}
	pr := v.pageRect(page)
	sx := float64(pr.Dx()) / (c.X1 - c.X0)
	sy := float64(pr.Dy()) / (c.Y1 - c.Y0)
	return image.Rect(
		pr.Min.X+int(math.Floor((r.X0-c.X0)*sx)), pr.Min.Y+int(math.Floor((r.Y0-c.Y0)*sy)),
		pr.Min.X+int(math.Ceil((r.X1-c.X0)*sx)), pr.Min.Y+int(math.Ceil((r.Y1-c.Y0)*sy)))
}

// ShowRange scrolls so chars [start,end) of page are visible, placing them
// a third down the window when they are not.
func (v *Viewer) ShowRange(page, start, end int) {
	l := v.TextLayout(page)
	if l == nil || len(v.tops) == 0 {
		v.GoToPage(page)
		return
	}
	var box pdf.Rect
	for _, r := range l.Rects(start, end) {
		box = box.Union(r)
	}
	if box.Empty() {
		return
	}
	vr := v.normToView(page, box, v.r.Style())
	top, bottom := v.visibleBand()
	margin := (bottom - top) / 8
	if vr.Min.Y >= top+margin && vr.Max.Y <= bottom-margin {
		return
	}
	v.ScrollBy(0, float64(vr.Min.Y-(top+(bottom-top)/3)))
}

// ---------------------------------------------------------------- ruler

// rulerLines returns the text lines of a page (normalized rects).
func (v *Viewer) rulerLines(page int) []pdf.Rect {
	l := v.cachedLayout(page)
	if l == nil {
		return nil
	}
	return l.Rects(0, len(l.Chars))
}

// MoveRuler steps the ruler by n lines (crossing pages) and keeps it in view.
func (v *Viewer) MoveRuler(n int) {
	if len(v.tops) == 0 {
		return
	}
	if !v.rulerByKeys {
		v.rulerPage = v.CurrentPage()
		v.rulerLine = -1
		if n < 0 {
			v.rulerLine = 0
		}
	}
	v.rulerByKeys = true
	page, line := v.rulerPage, v.rulerLine+n
	for tries := 0; tries < 8; tries++ {
		lines := v.rulerLines(page)
		if line >= 0 && line < len(lines) {
			break
		}
		if line < 0 && page > 0 {
			page--
			line = len(v.rulerLines(v.preload(page))) - 1
		} else if line >= len(lines) && page < len(v.tops)-1 {
			page++
			v.preload(page)
			line = 0
		} else {
			line = max(0, min(line, len(lines)-1))
			break
		}
	}
	v.rulerPage, v.rulerLine = page, line
	if lines := v.rulerLines(page); line >= 0 && line < len(lines) {
		vr := v.normToView(page, lines[line], v.r.Style())
		top, bottom := v.visibleBand()
		if vr.Min.Y < top+(bottom-top)/6 || vr.Max.Y > bottom-(bottom-top)/6 {
			v.ScrollBy(0, float64(vr.Min.Y-(top+(bottom-top)/3)))
		}
	}
}

// preload makes sure page's text layout is cached and returns page.
func (v *Viewer) preload(page int) int {
	v.TextLayout(page)
	return page
}

// rulerFromPointer moves the ruler to the line under the pointer.
func (v *Viewer) rulerFromPointer(st render.Style) {
	page, _, y, ok := v.toPage(v.cursor, st, -1)
	if !ok {
		return
	}
	lines := v.rulerLines(page)
	best, bestD := -1, math.Inf(1)
	for i, r := range lines {
		d := 0.0
		if y < r.Y0 {
			d = r.Y0 - y
		} else if y > r.Y1 {
			d = y - r.Y1
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	if best >= 0 {
		v.rulerPage, v.rulerLine = page, best
	}
}

// drawRuler dims everything but the ruler line.
func (v *Viewer) drawRuler(gtx layout.Context, st render.Style, accent color.NRGBA) {
	if !v.Ruler {
		return
	}
	if !v.rulerByKeys {
		v.rulerFromPointer(st)
	}
	lines := v.rulerLines(v.rulerPage)
	if v.rulerLine < 0 || v.rulerLine >= len(lines) {
		return
	}
	band := v.normToView(v.rulerPage, lines[v.rulerLine], st)
	pad := band.Dy() / 2
	top, bottom := band.Min.Y-pad, band.Max.Y+pad/2
	dim := color.NRGBA{A: 110}
	w := v.viewSize.X
	paint.FillShape(gtx.Ops, dim, clip.Rect{Max: image.Pt(w, max(0, top))}.Op())
	paint.FillShape(gtx.Ops, dim, clip.Rect{Min: image.Pt(0, bottom), Max: image.Pt(w, v.viewSize.Y)}.Op())
	line := accent
	line.A = 160
	paint.FillShape(gtx.Ops, line, clip.Rect{Min: image.Pt(band.Min.X, bottom-gtx.Dp(2)), Max: image.Pt(band.Max.X, bottom)}.Op())
}

// drawSpeaking underlines and tints the sentence being read.
func (v *Viewer) drawSpeaking(gtx layout.Context, st render.Style, accent color.NRGBA) {
	if !v.speakOn {
		return
	}
	l := v.cachedLayout(v.speakPage)
	if l == nil {
		return
	}
	tint := accent
	tint.A = 45
	for _, r := range l.Rects(v.speakS, v.speakE) {
		vr := v.normToView(v.speakPage, v.snap(v.speakPage, r), st)
		pad := vr.Dy() / 6
		vr.Min.Y -= pad
		vr.Max.Y += pad
		paint.FillShape(gtx.Ops, tint, clip.UniformRRect(vr, gtx.Dp(2)).Op(gtx.Ops))
	}
}
