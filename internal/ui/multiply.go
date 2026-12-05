package ui

import (
	"image"
	"image/color"
	"math"
	"slices"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

// Highlights on the page view are blended into the page image on the
// CPU: the paper under a mark takes its color and the ink stays as dark
// as the rest of the page (imgproc.Tint). A translucent fill, which is
// all the GPU path offers, lifts the ink toward the color.

// highlightPaper is the color the paper takes under a highlight of color
// c in theme t. On light and sepia it is the paper multiplied by the
// color at 60%; on dark the color is mixed into the paper at 36%, a tint
// of the night paper that keeps the light text at 5:1 or better (see
// TestMarkContrast).
func highlightPaper(c color.NRGBA, t imgproc.Theme) color.NRGBA {
	c.A = 255
	paper := t.Paper()
	switch t {
	case imgproc.ThemeLight, imgproc.ThemeSepia:
		m := mixRGB(rgb(0xffffff), c, 0.6)
		return color.NRGBA{mul8(paper.R, m.R), mul8(paper.G, m.G), mul8(paper.B, m.B), 255}
	default:
		return mixRGB(paper, c, 0.36)
	}
}

func mul8(a, b uint8) uint8 { return uint8((int(a)*int(b) + 127) / 255) }

// mixRGB is a + (b-a)·t per channel, rounded, opaque.
func mixRGB(a, b color.NRGBA, t float64) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}

// tintKey identifies the patches of one mark on one rendered image (the
// entry changes with the resolution, theme and crop).
type tintKey struct {
	e   *render.Entry
	id  int64
	col color.NRGBA
}

// tintPatch is a mark's highlighted copy of the page pixels under it.
type tintPatch struct {
	rects []image.Rectangle // in the entry's pixels
	ops   []paint.ImageOp
	frame uint64 // last frame drawn
}

// tints caches highlight patches; embedded in Viewer.
type tints struct {
	tintCache map[tintKey]*tintPatch
	tintFrame uint64
}

// markPixels maps a page rectangle to pixels of an image of the cropped
// page sized size, padded a little like the selection (glyph boxes are
// tight).
func markPixels(r pdf.Rect, c pdf.Crop, size image.Point) image.Rectangle {
	sx := float64(size.X) / (c.X1 - c.X0)
	sy := float64(size.Y) / (c.Y1 - c.Y0)
	pad := 0.15 * (r.Y1 - r.Y0) * sy
	px := image.Rect(
		int(math.Floor((r.X0-c.X0)*sx-pad/2)), int(math.Floor((r.Y0-c.Y0)*sy-pad)),
		int(math.Ceil((r.X1-c.X0)*sx+pad/2)), int(math.Ceil((r.Y1-c.Y0)*sy+pad/2)))
	return px.Intersect(image.Rectangle{Max: size})
}

// drawTints draws the highlights of page i over its image e, in the
// image's own pixel space (the caller has scaled it onto the page).
func (v *Viewer) drawTints(gtx layout.Context, i int, e *render.Entry, st render.Style) {
	if e.Img == nil || len(v.marks[i]) == 0 {
		return
	}
	c := st.PageCrop(i)
	if c == (pdf.Crop{}) {
		c = pdf.Crop{X0: 0, Y0: 0, X1: 1, Y1: 1}
	}
	for _, m := range v.marks[i] {
		rects := make([]image.Rectangle, 0, len(m.Rects))
		for _, r := range m.Rects {
			if px := markPixels(v.snap(i, r), c, e.Size); !px.Empty() {
				rects = append(rects, px)
			}
		}
		p := v.tintPatch(tintKey{e, m.ID, m.Color}, rects, st.Theme)
		radius := max(1, int(float64(gtx.Dp(2))*float64(e.Size.X)/math.Max(1, v.widths[i])))
		for k, r := range p.rects {
			t := op.Offset(r.Min).Push(gtx.Ops)
			cl := clip.UniformRRect(image.Rectangle{Max: r.Size()}, radius).Push(gtx.Ops)
			p.ops[k].Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			cl.Pop()
			t.Pop()
		}
	}
}

// tintPatch returns the patches for a mark, made now when the cache has
// none for these rectangles.
func (v *Viewer) tintPatch(k tintKey, rects []image.Rectangle, th imgproc.Theme) *tintPatch {
	p := v.tintCache[k]
	if p == nil || !slices.Equal(p.rects, rects) {
		p = &tintPatch{rects: rects}
		paper := highlightPaper(k.col, th)
		for _, r := range rects {
			img := image.NewRGBA(image.Rectangle{Max: r.Size()})
			for y := 0; y < r.Dy(); y++ {
				src := k.e.Img.PixOffset(k.e.Img.Rect.Min.X+r.Min.X, k.e.Img.Rect.Min.Y+r.Min.Y+y)
				copy(img.Pix[y*img.Stride:y*img.Stride+4*r.Dx()], k.e.Img.Pix[src:src+4*r.Dx()])
			}
			imgproc.Tint(img, th, paper)
			p.ops = append(p.ops, paint.NewImageOp(img))
		}
		if v.tintCache == nil {
			v.tintCache = map[tintKey]*tintPatch{}
		}
		v.tintCache[k] = p
	}
	p.frame = v.tintFrame
	return p
}

// sweepTints drops patches not drawn in the frame just finished (pages
// scrolled away, images replaced by sharper ones).
func (v *Viewer) sweepTints() {
	for k, p := range v.tintCache {
		if p.frame != v.tintFrame {
			delete(v.tintCache, k)
		}
	}
	v.tintFrame++
}
