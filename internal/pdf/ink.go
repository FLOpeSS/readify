package pdf

import "math"

// InkMask marks the dark pixels ("ink") of a rendered page. Scanned
// books often carry a text layer whose character positions are a little
// off the printed words; highlights snapped to the ink sit on the words.
type InkMask struct {
	W, H int
	ink  []bool
}

// InkMask renders page i at dpi (in gray, without the reading theme) and
// marks its ink.
func (d *Document) InkMask(i int, dpi float64) (*InkMask, error) {
	img, err := d.Render(i, dpi, Crop{})
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	m := &InkMask{W: b.Dx(), H: b.Dy(), ink: make([]bool, b.Dx()*b.Dy())}
	for y := 0; y < m.H; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < m.W; x++ {
			p := row[4*x:]
			lum := (299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])) / 1000
			m.ink[y*m.W+x] = lum < 128
		}
	}
	return m, nil
}

// colInk reports ink in column x between rows y0 and y1.
func (m *InkMask) colInk(x, y0, y1 int) bool {
	if x < 0 || x >= m.W {
		return false
	}
	for y := max(0, y0); y <= min(m.H-1, y1); y++ {
		if m.ink[y*m.W+x] {
			return true
		}
	}
	return false
}

// Snap moves the left and right edges of r (normalized page coordinates,
// one line of text) onto the printed word: an edge inside a word grows to
// the word's end, an edge in white space shrinks to the first ink. A gap
// as wide as a space between words stops it, so a highlight never takes
// in the neighbor. r is returned unchanged when there's no ink to go by.
func (m *InkMask) Snap(r Rect) Rect {
	if m == nil || r.Empty() {
		return r
	}
	fx, fy := float64(m.W), float64(m.H)
	x0, x1 := int(math.Floor(r.X0*fx)), int(math.Ceil(r.X1*fx))
	y0, y1 := int(math.Floor(r.Y0*fy)), int(math.Ceil(r.Y1*fy))
	h := y1 - y0
	if h < 3 || x1 <= x0 {
		return r
	}
	// First fit the line itself: a box set a little too high or low is
	// moved onto the run of ink rows under it.
	if ny0, ny1, ok := m.lineRows(x0, x1, y0, y1); ok {
		y0, y1 = ny0, ny1
		r.Y0, r.Y1 = float64(y0)/fy, float64(y1)/fy
	}
	// The whole line height: a T's bar or a cedilla links letters that
	// the x-height band alone would split.
	ya, yb := y0, y1
	// Wider than the space between letters (1–2px at this size), narrower
	// than a word space (a third of the line height or more).
	gap := max(3, int(0.3*float64(h)+0.5))
	reach := 2 * h // how far an edge may move

	// An edge in a gap narrower than a word space is inside a word.
	inWord := func(x, dir int) (int, bool) {
		for c := x; c != x+dir*gap; c += dir {
			if m.colInk(c, ya, yb) {
				return c, true
			}
		}
		return x, false
	}
	left := func(x int) int {
		if c, ok := inWord(x, -1); ok {
			x = c
		}
		if m.colInk(x, ya, yb) { // grow over the rest of the word
			last, empty := x, 0
			for c := x - 1; c >= x-reach && empty < gap; c-- {
				if m.colInk(c, ya, yb) {
					last, empty = c, 0
				} else {
					empty++
				}
			}
			return last
		}
		for c := x + 1; c < x1; c++ { // shrink to the first ink
			if m.colInk(c, ya, yb) {
				return c
			}
		}
		return x
	}
	right := func(x int) int {
		if c, ok := inWord(x, 1); ok {
			x = c
		}
		if m.colInk(x, ya, yb) {
			last, empty := x, 0
			for c := x + 1; c <= x+reach && empty < gap; c++ {
				if m.colInk(c, ya, yb) {
					last, empty = c, 0
				} else {
					empty++
				}
			}
			return last
		}
		for c := x - 1; c > x0; c-- {
			if m.colInk(c, ya, yb) {
				return c
			}
		}
		return x
	}
	nx0, nx1 := left(x0), right(x1-1)+1
	if nx1-nx0 < 2 {
		return r
	}
	return Rect{X0: float64(nx0) / fx, Y0: r.Y0, X1: float64(nx1) / fx, Y1: r.Y1}
}

// rowInk counts ink pixels in row y between columns x0 and x1.
func (m *InkMask) rowInk(y, x0, x1 int) int {
	if y < 0 || y >= m.H {
		return 0
	}
	n := 0
	for x := max(0, x0); x < min(m.W, x1); x++ {
		if m.ink[y*m.W+x] {
			n++
		}
	}
	return n
}

// lineRows finds the printed line a box [y0, y1) belongs to: the run of
// inked rows (1px gaps allowed) that overlaps it most, looked for within
// half a line above and below. ok is false when there's no clear line
// (nothing inked, or a run so tall it must span two lines).
func (m *InkMask) lineRows(x0, x1, y0, y1 int) (int, int, bool) {
	h := y1 - y0
	lo, hi := y0-h/2, y1+h/2
	minInk := max(1, (x1-x0)/40) // a speck isn't a line
	bestA, bestB, bestOv := 0, 0, 0
	for y := lo; y < hi; {
		if m.rowInk(y, x0, x1) < minInk {
			y++
			continue
		}
		a, b := y, y+1
		for b < hi && (m.rowInk(b, x0, x1) >= minInk || m.rowInk(b+1, x0, x1) >= minInk) {
			b++
		}
		ov := min(b, y1) - max(a, y0)
		if ov > bestOv {
			bestA, bestB, bestOv = a, b, ov
		}
		y = b + 1
	}
	if bestOv <= 0 || bestB-bestA > h*8/5 || bestB-bestA < h/3 {
		return 0, 0, false
	}
	return bestA, bestB, true
}
