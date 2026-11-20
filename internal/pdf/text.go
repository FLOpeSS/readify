package pdf

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
)

// Rect is a rectangle in normalized coordinates of the full page:
// 0..1 on both axes, origin at the top-left (like the rendered image).
type Rect struct{ X0, Y0, X1, Y1 float64 }

// Empty reports whether r has no area.
func (r Rect) Empty() bool { return r.X1 <= r.X0 || r.Y1 <= r.Y0 }

// Contains reports whether the point lies inside r.
func (r Rect) Contains(x, y float64) bool { return x >= r.X0 && x <= r.X1 && y >= r.Y0 && y <= r.Y1 }

// Union returns the smallest rectangle covering r and s (ignoring empty ones).
func (r Rect) Union(s Rect) Rect {
	if r.Empty() {
		return s
	}
	if s.Empty() {
		return r
	}
	return Rect{math.Min(r.X0, s.X0), math.Min(r.Y0, s.Y0), math.Max(r.X1, s.X1), math.Max(r.Y1, s.Y1)}
}

// Char is one character of a page's text layer. Characters PDFium
// generates (spaces between words, line breaks) may have an empty Box.
type Char struct {
	R       rune
	Box     Rect
	Rotated bool // drawn at an angle (e.g. vertical text in a margin)
}

// lineBreakHyphen is how PDFium marks a hyphen it removed at a line end.
const lineBreakHyphen = '\x02'

// TextLayout is the positioned text of one page. Character indices are
// stable for a given file and are what annotations refer to.
type TextLayout struct {
	Page  int
	Chars []Char
}

// TextLayout extracts the characters of page i with their boxes.
func (d *Document) TextLayout(i int) (*TextLayout, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inst == nil {
		return nil, ErrClosed
	}
	if i < 0 || i >= len(d.sizes) {
		return nil, fmt.Errorf("page %d out of range", i)
	}
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}
	res, err := d.inst.GetPageTextStructured(&requests.GetPageTextStructured{
		Page: page,
		Mode: requests.GetPageTextStructuredModeChars,
	})
	if err != nil {
		return nil, err
	}

	toNorm, err := d.pageTransform(i)
	if err != nil {
		return nil, err
	}

	l := &TextLayout{Page: i, Chars: make([]Char, len(res.Chars))}
	for k, c := range res.Chars {
		r := []rune(c.Text)
		ch := Char{}
		if len(r) > 0 {
			ch.R = r[0]
		}
		// Angle is in radians; anything not (near) horizontal counts.
		if a := math.Mod(math.Abs(c.Angle), 2*math.Pi); a > 0.05 && a < 2*math.Pi-0.05 {
			ch.Rotated = true
		}
		p := c.PointPosition
		if p.Right > p.Left || p.Top > p.Bottom {
			x0, y0 := toNorm(p.Left, p.Top)
			x1, y1 := toNorm(p.Right, p.Bottom)
			ch.Box = Rect{math.Min(x0, x1), math.Min(y0, y1), math.Max(x0, x1), math.Max(y0, y1)}
		}
		l.Chars[k] = ch
	}
	d.joinSurrogates(page, l.Chars)
	return l, nil
}

// joinSurrogates (call with d.mu held) repairs characters outside the
// Basic Multilingual Plane (emoji, math letters). PDFium reports them as
// two UTF-16 halves, which arrive as two U+FFFD. The first half gets the
// whole character and the second becomes an empty placeholder (R == 0),
// so indices, which annotations refer to, stay the same.
func (d *Document) joinSurrogates(page requests.Page, chars []Char) {
	var tp *responses.FPDFText_LoadPage
	defer func() {
		if tp != nil {
			_, _ = d.inst.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: tp.TextPage})
		}
	}()
	unit := func(k int) rune {
		if tp == nil {
			var err error
			if tp, err = d.inst.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page}); err != nil {
				tp = nil
				return 0
			}
		}
		u, err := d.inst.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{TextPage: tp.TextPage, Index: k})
		if err != nil {
			return 0
		}
		return rune(u.Unicode)
	}
	for k := 0; k+1 < len(chars); k++ {
		if chars[k].R != utf8.RuneError || chars[k+1].R != utf8.RuneError {
			continue
		}
		hi, lo := unit(k), unit(k+1)
		if !utf16.IsSurrogate(hi) || !utf16.IsSurrogate(lo) {
			continue
		}
		if r := utf16.DecodeRune(hi, lo); r != utf8.RuneError {
			chars[k].R = r
			chars[k].Box = chars[k].Box.Union(chars[k+1].Box)
			chars[k+1] = Char{Rotated: chars[k].Rotated}
			k++
		}
	}
}

// pageTransform (call with d.mu held) returns a function mapping page-space coordinates (PDF
// points, origin bottom-left, possibly offset or rotated) to normalized
// coordinates of the rendered page (0..1, origin top-left). PDFium maps
// three points to device space; the transform is affine, so that fixes it.
func (d *Document) pageTransform(i int) (func(x, y float64) (float64, float64), error) {
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}
	const scale = 1_000_000 // device units per normalized unit (keeps integer rounding negligible)
	const step = 100.0      // page units between sample points
	dev := func(x, y float64) (float64, float64, error) {
		r, err := d.inst.FPDF_PageToDevice(&requests.FPDF_PageToDevice{
			Page: page, SizeX: scale, SizeY: scale, PageX: x, PageY: y,
		})
		if err != nil {
			return 0, 0, err
		}
		return float64(r.DeviceX) / scale, float64(r.DeviceY) / scale, nil
	}
	ox, oy, err := dev(0, 0)
	if err != nil {
		return nil, err
	}
	xx, xy, err := dev(step, 0)
	if err != nil {
		return nil, err
	}
	yx, yy, err := dev(0, step)
	if err != nil {
		return nil, err
	}
	ax, ay := (xx-ox)/step, (xy-oy)/step // per page-x unit
	bx, by := (yx-ox)/step, (yy-oy)/step // per page-y unit
	return func(x, y float64) (float64, float64) {
		return ox + ax*x + bx*y, oy + ay*x + by*y
	}, nil
}

// visible reports whether char k can be hit or highlighted.
func (l *TextLayout) visible(k int) bool {
	c := l.Chars[k]
	return !c.Box.Empty() && !unicode.IsSpace(c.R) && c.R != lineBreakHyphen && c.R != 0
}

// HitTest returns the index of the character at or nearest to the point
// (normalized page coordinates) and whether the point is past its middle
// (so a selection should include it). ok is false for pages without text
// or points far from any text.
func (l *TextLayout) HitTest(x, y float64) (idx int, after bool, ok bool) {
	best, bestD := -1, math.Inf(1)
	for k := range l.Chars {
		if !l.visible(k) {
			continue
		}
		b := l.Chars[k].Box
		// distance from point to box; vertical distance weighs more so the
		// nearest char on the same line wins over one just above/below
		dx := math.Max(0, math.Max(b.X0-x, x-b.X1))
		dy := math.Max(0, math.Max(b.Y0-y, y-b.Y1))
		d := dx + 4*dy
		if d < bestD {
			best, bestD = k, d
			if d == 0 {
				break
			}
		}
	}
	if best < 0 || bestD > 0.15 {
		return 0, false, false
	}
	b := l.Chars[best].Box
	return best, x > (b.X0+b.X1)/2, true
}

// Rects returns highlight rectangles for chars [start, end), merged into
// one rectangle per line.
func (l *TextLayout) Rects(start, end int) []Rect {
	start, end = max(start, 0), min(end, len(l.Chars))
	var out []Rect
	var cur Rect
	for k := start; k < end; k++ {
		if !l.visible(k) {
			continue
		}
		b := l.Chars[k].Box
		if !cur.Empty() && sameLine(cur, b) && b.X0 >= cur.X0-0.002 {
			cur = cur.Union(b)
			continue
		}
		if !cur.Empty() {
			out = append(out, cur)
		}
		cur = b
	}
	if !cur.Empty() {
		out = append(out, cur)
	}
	return out
}

// sameLine reports whether two boxes overlap vertically by at least half
// of the smaller height.
func sameLine(a, b Rect) bool {
	ov := math.Min(a.Y1, b.Y1) - math.Max(a.Y0, b.Y0)
	h := math.Min(a.Y1-a.Y0, b.Y1-b.Y0)
	return h > 0 && ov >= h/2
}

// Text returns the plain text of chars [start, end) as a reader would
// copy it: words split by a line-end hyphen are joined, line breaks become
// spaces and whitespace runs collapse.
func (l *TextLayout) Text(start, end int) string {
	start, end = max(start, 0), min(end, len(l.Chars))
	var b strings.Builder
	for k := start; k < end; k++ {
		r := l.Chars[k].R
		switch {
		case r == lineBreakHyphen || r == 0xAD:
			// joined word: skip the marker and the line break after it
			for k+1 < end && (l.Chars[k+1].R == '\r' || l.Chars[k+1].R == '\n') {
				k++
			}
		case r == 0:
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// WordAt returns the range [start, end) of the word containing char k.
func (l *TextLayout) WordAt(k int) (int, int) {
	isWord := func(i int) bool {
		r := l.Chars[i].R
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '’' || r == '-' || r == lineBreakHyphen
	}
	if k < 0 || k >= len(l.Chars) || !isWord(k) {
		return k, k + 1
	}
	s, e := k, k+1
	for s > 0 && (isWord(s-1) || (l.Chars[s-1].R == '\n' || l.Chars[s-1].R == '\r') && s > 1 && l.Chars[s-2].R == lineBreakHyphen) {
		s--
	}
	for e < len(l.Chars) && (isWord(e) || (l.Chars[e].R == '\r' || l.Chars[e].R == '\n') && l.Chars[e-1].R == lineBreakHyphen) {
		e++
	}
	return s, e
}
