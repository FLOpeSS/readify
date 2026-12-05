// Package imgproc implements page-image processing for the reader.
package imgproc

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// Theme selects the rendering color theme for the reader.
type Theme int

const (
	ThemeLight Theme = iota
	ThemeSepia
	ThemeDark
	ThemeNight
)

func (t Theme) String() string {
	switch t {
	case ThemeLight:
		return "Light"
	case ThemeSepia:
		return "Sepia"
	case ThemeDark:
		return "Dark"
	case ThemeNight:
		return "Night"
	default:
		return "Unknown"
	}
}

// Next returns the next theme in the cycle Light -> Sepia -> Dark -> Night -> Light.
func (t Theme) Next() Theme {
	return (t + 1) % 4
}

// Background returns the window background color around the pages.
func (t Theme) Background() color.NRGBA {
	switch t {
	case ThemeSepia:
		return color.NRGBA{0xDC, 0xD3, 0xBF, 0xFF}
	case ThemeDark:
		return color.NRGBA{0x10, 0x13, 0x18, 0xFF}
	case ThemeNight:
		return color.NRGBA{0x0E, 0x0C, 0x09, 0xFF}
	default:
		return color.NRGBA{0xE8, 0xE8, 0xE8, 0xFF}
	}
}

// Paper returns the page placeholder color shown while a page renders.
func (t Theme) Paper() color.NRGBA {
	switch t {
	case ThemeSepia:
		return sepiaPaper
	case ThemeDark:
		return darkPaper
	case ThemeNight:
		return nightPaper
	default:
		return color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	}
}

// Ink returns the color the theme gives black text.
func (t Theme) Ink() color.NRGBA {
	switch t {
	case ThemeSepia:
		return sepiaInk
	case ThemeDark:
		return darkInk
	case ThemeNight:
		return nightInk
	default:
		return color.NRGBA{0, 0, 0, 0xFF}
	}
}

// Tint recolors the paper of a themed page image to tint and keeps its
// ink, which is how a highlight should look: each channel is mapped
// linearly so the theme's paper becomes tint and its ink stays as it is.
// On a white page with black text this is a multiply blend, as Apple
// Books and Kindle draw highlights: the text stays black and the color
// stays strong, where a translucent fill would lift the ink toward the
// color. On sepia and dark pages it keeps their own ink in the same way
// (on dark, plain multiply would darken the light text and leave the
// black paper unchanged, so the mark would vanish).
func Tint(img *image.RGBA, t Theme, tint color.NRGBA) {
	paper, ink := t.Paper(), t.Ink()
	var lut [3][256]uint8
	for ci, ch := range [3][3]uint8{{paper.R, ink.R, tint.R}, {paper.G, ink.G, tint.G}, {paper.B, ink.B, tint.B}} {
		p, k, d := float64(ch[0]), float64(ch[1]), float64(ch[2])
		for v := range 256 {
			out := d
			if p != k {
				out = k + (float64(v)-k)*(d-k)/(p-k)
			}
			lut[ci][v] = clamp8(int(math.Round(out)))
		}
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for y := 0; y < h; y++ {
		o := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y)
		for x := 0; x < w; x, o = x+1, o+4 {
			img.Pix[o] = lut[0][img.Pix[o]]
			img.Pix[o+1] = lut[1][img.Pix[o+1]]
			img.Pix[o+2] = lut[2][img.Pix[o+2]]
		}
	}
}

// Theme paper/ink reference colors used both by Paper() and ApplyTheme.
var (
	sepiaPaper = color.NRGBA{244, 236, 216, 255}
	sepiaInk   = color.NRGBA{59, 46, 30, 255}
	// ink-blue night, matching the app's dark interface
	darkPaper = color.NRGBA{27, 30, 37, 255}
	darkInk   = color.NRGBA{222, 226, 232, 255}
	// warm near-black with amber ink for evening reading
	nightPaper = color.NRGBA{20, 17, 13, 255}
	nightInk   = color.NRGBA{244, 208, 148, 255}
)

// themeTables holds per-channel, per-lightness offset lookup tables. For an
// input channel value c and pixel luminance L, the output channel is
// clamp(c + off[ch][L]).
type themeTables [3][256]int

// buildTables precomputes the offset tables for a paper/ink pair. The mapped
// lightness L' is ink + (paper-ink)*L/255, and off = L' - L, so that the
// output channel is c - L + L' while keeping the chroma offset (c - L) intact.
func buildTables(paper, ink color.NRGBA) themeTables {
	var off themeTables
	chans := [3]struct{ ink, paper int }{
		{int(ink.R), int(paper.R)},
		{int(ink.G), int(paper.G)},
		{int(ink.B), int(paper.B)},
	}
	for L := 0; L < 256; L++ {
		for ci, c := range chans {
			mapped := float64(c.ink) + float64(c.paper-c.ink)*float64(L)/255.0
			off[ci][L] = int(math.Round(mapped)) - L
		}
	}
	return off
}

var (
	sepiaTables = buildTables(sepiaPaper, sepiaInk)
	darkTables  = buildTables(darkPaper, darkInk)
	nightTables = buildTables(nightPaper, nightInk)
)

// ApplyTheme recolors an opaque rendered page in place. ThemeLight is a no-op.
func ApplyTheme(img *image.RGBA, t Theme) {
	if img == nil || t == ThemeLight {
		return
	}
	var off themeTables
	switch t {
	case ThemeSepia:
		off = sepiaTables
	case ThemeDark:
		off = darkTables
	case ThemeNight:
		off = nightTables
	default:
		return
	}

	pix := img.Pix
	stride := img.Stride
	minX := img.Rect.Min.X
	minY := img.Rect.Min.Y
	w := img.Rect.Dx()
	h := img.Rect.Dy()

	for y := 0; y < h; y++ {
		base := (minY+y)*stride + minX*4
		for x := 0; x < w; x++ {
			o := base + x*4
			r := int(pix[o])
			g := int(pix[o+1])
			b := int(pix[o+2])
			l := (299*r + 587*g + 114*b) / 1000
			pix[o] = clamp8(r + off[0][l])
			pix[o+1] = clamp8(g + off[1][l])
			pix[o+2] = clamp8(b + off[2][l])
		}
	}
}

func clamp8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// NormRect is a rectangle in normalized page coordinates (0..1, origin
// top-left).
type NormRect struct{ X0, Y0, X1, Y1 float64 }

// Empty reports whether the rectangle has no area.
func (r NormRect) Empty() bool {
	return r.X1 <= r.X0 || r.Y1 <= r.Y0
}

// Dx returns the width of the rectangle.
func (r NormRect) Dx() float64 { return r.X1 - r.X0 }

// Dy returns the height of the rectangle.
func (r NormRect) Dy() float64 { return r.Y1 - r.Y0 }

// FullPage is the whole page.
var FullPage = NormRect{0, 0, 1, 1}

// ContentBounds returns the normalized bounding box of the "ink" on a page
// image. It returns an Empty() NormRect when the page is blank.
func ContentBounds(img *image.RGBA, threshold uint8) NormRect {
	if img == nil {
		return NormRect{}
	}
	rect := img.Rect
	w, h := rect.Dx(), rect.Dy()
	if w <= 0 || h <= 0 {
		return NormRect{}
	}

	minInkRow := max(2, w/500)
	minInkCol := max(2, h/500)
	lumLimit := 255 - int(threshold)

	rowInk := make([]int, h)
	colInk := make([]int, w)

	pix := img.Pix
	stride := img.Stride
	minX := rect.Min.X
	minY := rect.Min.Y

	for y := 0; y < h; y++ {
		base := (minY+y)*stride + minX*4
		for x := 0; x < w; x++ {
			o := base + x*4
			r := int(pix[o])
			g := int(pix[o+1])
			b := int(pix[o+2])
			if (299*r+587*g+114*b)/1000 < lumLimit {
				rowInk[y]++
				colInk[x]++
			}
		}
	}

	y0, y1 := -1, -1
	for y := 0; y < h; y++ {
		if rowInk[y] >= minInkRow {
			if y0 < 0 {
				y0 = y
			}
			y1 = y
		}
	}
	x0, x1 := -1, -1
	for x := 0; x < w; x++ {
		if colInk[x] >= minInkCol {
			if x0 < 0 {
				x0 = x
			}
			x1 = x
		}
	}
	if y0 < 0 || x0 < 0 {
		return NormRect{}
	}

	return NormRect{
		X0: float64(x0) / float64(w),
		Y0: float64(y0) / float64(h),
		X1: float64(x1+1) / float64(w),
		Y1: float64(y1+1) / float64(h),
	}
}

// CropRegion combines per-page content boxes into one crop region applied to
// many pages. It returns FullPage when there are no non-empty boxes or the
// result covers less than 25% of the page area.
func CropRegion(boxes []NormRect, pad float64) NormRect {
	xs0 := make([]float64, 0, len(boxes))
	ys0 := make([]float64, 0, len(boxes))
	xs1 := make([]float64, 0, len(boxes))
	ys1 := make([]float64, 0, len(boxes))
	for _, b := range boxes {
		if b.Empty() {
			continue
		}
		xs0 = append(xs0, b.X0)
		ys0 = append(ys0, b.Y0)
		xs1 = append(xs1, b.X1)
		ys1 = append(ys1, b.Y1)
	}
	if len(xs0) == 0 {
		return FullPage
	}

	r := NormRect{
		X0: clamp01(percentile(xs0, 10) - pad),
		Y0: clamp01(percentile(ys0, 10) - pad),
		X1: clamp01(percentile(xs1, 90) + pad),
		Y1: clamp01(percentile(ys1, 90) + pad),
	}
	if r.Empty() || r.Dx()*r.Dy() < 0.25 {
		return FullPage
	}
	return r
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// percentile returns the p-th percentile (p in 0..100) of vals using linear
// interpolation between closest ranks. It sorts vals in place.
func percentile(vals []float64, p float64) float64 {
	n := len(vals)
	if n == 0 {
		return 0
	}
	sort.Float64s(vals)
	idx := p / 100 * float64(n-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return vals[lo]
	}
	frac := idx - float64(lo)
	return vals[lo] + (vals[hi]-vals[lo])*frac
}
