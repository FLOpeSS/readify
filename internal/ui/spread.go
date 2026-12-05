package ui

import "gioui.org/f32"

// Two-page spread: facing pages side by side, as in a printed book. The
// cover is alone, then each odd page (0-based) is a left page and the
// next one faces it. A page wider than tall is a spread already (a
// scanned double page, a fold-out) and stands alone; the pages after it
// keep their sides.

// spreadGutter is the gap between facing pages, in dp.
const spreadGutter = 4

// spreadPairs reports, for each page, whether it is a left page with the
// next page beside it.
func (v *Viewer) spreadPairs() []bool {
	n := v.doc.PageCount()
	return pairPages(n, func(i int) bool {
		s := v.doc.PageSize(i)
		return s.W > s.H
	})
}

// pairPages pairs n pages for a spread; wide pages stand alone.
func pairPages(n int, wide func(int) bool) []bool {
	pairs := make([]bool, n)
	for i := 1; i+1 < n; i++ {
		if i%2 == 1 && !wide(i) && !wide(i+1) {
			pairs[i] = true
			i++
		}
	}
	return pairs
}

// rowEnd is the last page in page i's row: its facing page in a spread,
// otherwise i.
func (v *Viewer) rowEnd(i int) int {
	if i+1 < len(v.tops) && v.tops[i+1] == v.tops[i] {
		return i + 1
	}
	return i
}

// pageUnder is the page under a viewer point: in a spread, the one of
// the row the point is over (or nearest).
func (v *Viewer) pageUnder(p f32.Point) int {
	i := v.pageAt(v.scrollY() + float64(p.Y))
	if e := v.rowEnd(i); e > i {
		if mid := (v.pageRect(i).Max.X + v.pageRect(e).Min.X) / 2; int(p.X) >= mid {
			return e
		}
	}
	return i
}

// StepPage goes to the next (dir > 0) or previous page, or spread.
func (v *Viewer) StepPage(dir int) {
	cur := v.CurrentPage()
	if len(v.tops) == 0 {
		v.GoToPage(cur + dir)
		return
	}
	if dir > 0 {
		v.GoToPage(v.rowEnd(cur) + 1)
	} else if cur > 0 {
		v.GoToPage(v.pageAt(v.tops[cur] - 1))
	}
}

// SetSpread turns the spread on or off, fitting the pages to the window.
func (v *Viewer) SetSpread(on bool) {
	if on == v.Spread {
		return
	}
	v.Spread, v.FitWidth, v.moved = on, true, true
}
