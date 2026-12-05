// Package linebreak sets a paragraph into lines of a given width: ragged
// or justified, with or without hyphenation.
//
// Gio's text shaper can neither justify nor hyphenate, so the paragraph is
// broken here and handed to it with explicit line ends ("\n"), a hyphen
// where a word is split, and, in justified lines, the gaps between words
// widened or narrowed by spelling each gap with space characters of other
// widths (U+2002–U+200A). Every line is a little narrower than the width
// it is given, so the shaper never wraps it again.
//
// The shown text differs from the paragraph's own, so Text maps rune
// positions both ways: highlights find their runes on screen, and a
// selection on screen finds the paragraph's runes.
package linebreak

import (
	"math"
	"sort"
	"unicode"
)

// Space is a space character the font has, with its width in px.
type Space struct {
	R rune
	W float64
}

// Params says how to set a paragraph.
type Params struct {
	Width   float64 // px each line may take
	Justify bool
	// Hyphen returns where a word of letters may break (k: before
	// word[k]); nil sets the text without hyphenation.
	Hyphen  func(word []rune) []int
	HyphenW float64 // width of "-"
	// Spaces are the space characters to build justified gaps from; the
	// first is U+0020.
	Spaces []Space
}

// Text is a paragraph as shown, with the maps between its runes and the
// paragraph's.
type Text struct {
	Shown   string
	toShown []int // paragraph rune boundary → shown rune boundary
	toSrc   []int // shown rune boundary → paragraph rune boundary
}

// ShownAt is where paragraph rune k is shown (k = its length: the end).
func (t *Text) ShownAt(k int) int {
	return t.toShown[min(max(k, 0), len(t.toShown)-1)]
}

// SrcAt is the paragraph rune at or after shown rune s; added runes (an
// indent, a hyphen, a line end, extra space) give the next real one.
func (t *Text) SrcAt(s int) int {
	return t.toSrc[min(max(s, 0), len(t.toSrc)-1)]
}

// Identity shows lead (an indent) and text as they are.
func Identity(lead, text string) Text {
	L, n := len([]rune(lead)), len([]rune(text))
	t := Text{Shown: lead + text, toShown: make([]int, n+1), toSrc: make([]int, L+n+1)}
	for k := range t.toShown {
		t.toShown[k] = L + k
	}
	for s := range t.toSrc {
		t.toSrc[s] = max(0, s-L)
	}
	return t
}

// The interword glue, as fractions of the natural space: how far a gap
// may stretch before a line counts as loose, and how far it may shrink at
// most. Shrinking is kept small; tight lines read worse on screen than on
// paper.
const (
	stretch = 0.5
	shrink  = 0.3
)

// Penalties, in TeX's units: a hyphenated line end, two in a row, and a
// hyphen on the line before the last, which leaves a scrap of a word
// alone at the end of the paragraph.
const (
	hyphenPenalty   = 50
	doubleHyphen    = 3000
	finalHyphen     = 5000
	linePenalty     = 10
	unbreakableBad  = 1e7 // a line with nowhere to stretch, far from full
	aloneTail       = 1e7 // the end of a broken word alone on the last line
	overfullDemerit = 1e18
)

type kind uint8

const (
	atSpace    kind = iota // a line ends before a run of spaces
	atHyphen               // inside a word: a hyphen is added
	atExplicit             // after a hyphen or dash already in the text
	atEnd                  // the end of the paragraph
)

type brk struct {
	end, next int // the line's content ends at end; the next line starts at next
	kind      kind
}

// Layout sets lead+text into lines. x holds the pen position before each
// rune of lead+text as shaped on one line, and its end (len runes+1).
func Layout(lead, text string, x []float64, p Params) Text {
	R := []rune(lead + text)
	L := len([]rune(lead))
	n := len(R)
	if len(x) != n+1 || p.Width <= 0 || len(p.Spaces) == 0 || (!p.Justify && p.Hyphen == nil) {
		return Identity(lead, text)
	}
	cands, runStarts := breaks(R, L, p.Hyphen)
	gapsIn := func(start, end int) int { // runs of spaces inside [start, end)
		lo := sort.SearchInts(runStarts, start)
		hi := sort.SearchInts(runStarts, end)
		return hi - lo
	}
	width := func(start int, b brk) float64 {
		w := x[b.end] - x[start]
		if b.kind == atHyphen {
			w += p.HyphenW
		}
		return w
	}
	space := p.Spaces[0].W

	var lines []int // indexes into cands, one per line end
	if p.Justify {
		lines = bestFit(cands, width, gapsIn, p.Width, space)
	} else {
		lines = firstFit(cands, width, p.Width)
	}

	// Emit the shown text.
	shown := make([]rune, 0, n+len(lines)*3)
	srcOf := make([]int, 0, cap(shown))
	toShown := make([]int, n-L+1)
	for k := range toShown {
		toShown[k] = -1
	}
	put := func(r rune, i int) { // i: index into R, or -1 for an added rune
		if i >= L {
			toShown[i-L] = len(shown)
			srcOf = append(srcOf, i-L)
		} else {
			srcOf = append(srcOf, -1)
		}
		shown = append(shown, r)
	}
	drop := func(i int) {
		if i >= L {
			toShown[i-L] = len(shown)
		}
	}
	combos := spaceCombos(p.Spaces)
	start := 0
	for li, ci := range lines {
		b := cands[ci]
		last := li == len(lines)-1
		// the gaps of a justified line: each run of spaces is spelled anew
		var fill [][]Space
		if p.Justify && !last {
			if g := gapsIn(start, b.end); g > 0 {
				fill = justify(R, x, start, b.end, g, p.Width-width(start, b), combos)
			}
		}
		gap := 0
		for i := start; i < b.end; {
			if R[i] != ' ' || fill == nil {
				put(R[i], i)
				i++
				continue
			}
			j := i
			for j < b.end && R[j] == ' ' {
				j++
			}
			for k, sp := range fill[gap] {
				if k == 0 {
					put(sp.R, i)
				} else {
					put(sp.R, -1)
				}
			}
			for k := i + 1; k < j; k++ {
				drop(k)
			}
			gap++
			i = j
		}
		if b.kind == atHyphen {
			put('-', -1)
		}
		if !last {
			if b.kind == atSpace {
				put('\n', b.end) // the space becomes the line end
				for k := b.end + 1; k < b.next; k++ {
					drop(k)
				}
			} else {
				put('\n', -1)
			}
		} else {
			for k := b.end; k < n; k++ { // trailing spaces
				put(R[k], k)
			}
		}
		start = b.next
	}

	t := Text{Shown: string(shown), toShown: toShown, toSrc: make([]int, len(shown)+1)}
	t.toShown[n-L] = len(shown)
	for k := n - L - 1; k >= 0; k-- {
		if t.toShown[k] < 0 {
			t.toShown[k] = t.toShown[k+1]
		}
	}
	t.toSrc[len(shown)] = n - L
	for s := len(shown) - 1; s >= 0; s-- {
		if srcOf[s] >= 0 {
			t.toSrc[s] = srcOf[s]
		} else {
			t.toSrc[s] = t.toSrc[s+1]
		}
	}
	return t
}

var dashes = map[rune]bool{'-': true, '‐': true, '–': true, '—': true}

// breaks lists where lines may end, in order, and where each run of
// spaces starts.
func breaks(R []rune, L int, hyph func([]rune) []int) (cands []brk, runStarts []int) {
	n := len(R)
	end := n
	for end > L && R[end-1] == ' ' {
		end--
	}
	for i := L; i < end; {
		if R[i] == ' ' {
			j := i
			for j < n && R[j] == ' ' {
				j++
			}
			runStarts = append(runStarts, i)
			if i > 0 {
				cands = append(cands, brk{i, j, atSpace})
			}
			i = j
			continue
		}
		// a word: up to the next space
		j := i
		for j < end && R[j] != ' ' {
			j++
		}
		cands = append(cands, wordBreaks(R, i, j, hyph)...)
		i = j
	}
	cands = append(cands, brk{end, n, atEnd})
	return cands, runStarts
}

// wordBreaks finds the breaks inside the word R[i:j]: after a hyphen or
// dash between letters, and at hyphenation points of its runs of letters.
func wordBreaks(R []rune, i, j int, hyph func([]rune) []int) []brk {
	var out []brk
	word := R[i:j]
	plain := true // a word, not a number, address or code
	for k, r := range word {
		if unicode.IsDigit(r) || r == '/' || r == '@' || r == '_' || r == '\\' ||
			(r == '.' && k > 0 && k+1 < len(word) && unicode.IsLetter(word[k+1])) {
			plain = false
		}
	}
	isLetter := func(r rune) bool { return unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) }
	for k := i; k < j; {
		if !isLetter(R[k]) {
			if dashes[R[k]] && k > i && k+1 < j && isLetter(R[k-1]) && isLetter(R[k+1]) {
				out = append(out, brk{k + 1, k + 1, atExplicit})
			}
			k++
			continue
		}
		m := k
		for m < j && isLetter(R[m]) {
			m++
		}
		if hyph != nil && plain {
			for _, at := range hyph(R[k:m]) {
				out = append(out, brk{k + at, k + at, atHyphen})
			}
		}
		k = m
	}
	return out
}

// bestFit chooses the line ends that make the paragraph's lines most even
// (Knuth and Plass's total fit, without the fitness classes): each line's
// badness grows with the cube of how far its gaps stretch or shrink.
func bestFit(c []brk, width func(int, brk) float64, gapsIn func(int, int) int, W, space float64) []int {
	m := len(c)
	best := make([]float64, m)
	prev := make([]int, m)
	for j := range c {
		best[j], prev[j] = math.Inf(1), -2
		for i := j - 1; i >= -1; i-- {
			start, before := 0, 0.0
			hyphBefore := false
			if i >= 0 {
				if math.IsInf(best[i], 1) {
					continue
				}
				start, before = c[i].next, best[i]
				hyphBefore = c[i].kind == atHyphen || c[i].kind == atExplicit
			}
			if start > c[j].end {
				continue
			}
			w := width(start, c[j])
			g := float64(gapsIn(start, c[j].end))
			var d float64
			if c[j].kind == atEnd {
				if w > W {
					break // the last line is set as it is: it must fit
				}
				d = linePenalty * linePenalty
				if hyphBefore && c[i].kind == atHyphen {
					d += finalHyphen
					if g == 0 {
						d += aloneTail // the last line would be the word's tail alone
					}
				}
			} else {
				slack := W - w
				if slack < 0 && -slack > g*space*shrink {
					break // too wide; starting earlier only makes it wider
				}
				var bad float64
				switch {
				case slack < 0:
					r := -slack / (g * space * shrink)
					bad = 100 * r * r * r
				case g == 0:
					bad = unbreakableBad
					if slack < space {
						bad = 0
					}
				default:
					r := slack / (g * space * stretch)
					bad = 100 * r * r * r
				}
				d = (linePenalty + bad) * (linePenalty + bad)
				if c[j].kind == atHyphen || c[j].kind == atExplicit {
					d += hyphenPenalty * hyphenPenalty
					if hyphBefore {
						d += doubleHyphen
					}
				}
			}
			if before+d < best[j] {
				best[j], prev[j] = before+d, i
			}
		}
		if math.IsInf(best[j], 1) {
			// Even alone after the line before, this stretch is too wide
			// (a word longer than the line): accept it overfull.
			if j == 0 {
				best[j], prev[j] = overfullDemerit, -1
			} else {
				best[j], prev[j] = best[j-1]+overfullDemerit, j-1
			}
		}
	}
	var lines []int
	for j := m - 1; j >= 0; j = prev[j] {
		lines = append(lines, j)
	}
	for a, b := 0, len(lines)-1; a < b; a, b = a+1, b-1 {
		lines[a], lines[b] = lines[b], lines[a]
	}
	return lines
}

// firstFit fills each ragged line as far as it goes, breaking a word when
// the line would otherwise end more than a tenth of its width short.
func firstFit(c []brk, width func(int, brk) float64, W float64) []int {
	var lines []int
	start, from := 0, 0
	for from < len(c) {
		good, hyph := -1, -1
		for j := from; j < len(c); j++ {
			if width(start, c[j]) > W {
				break
			}
			if c[j].kind == atHyphen {
				hyph = j
			} else {
				good = j
			}
		}
		pick := good
		switch {
		case good < 0 && hyph < 0:
			pick = from // nothing fits: the word overflows
		case good < 0 || (hyph > good && W-width(start, c[good]) > W/10 && !lastWord(c, hyph)):
			pick = hyph
		}
		lines = append(lines, pick)
		if c[pick].kind == atEnd {
			break
		}
		start, from = c[pick].next, pick+1
	}
	return lines
}

// lastWord reports whether break j is inside the paragraph's last word:
// breaking there would leave the word's tail alone on the last line.
func lastWord(c []brk, j int) bool {
	for _, b := range c[j+1:] {
		if b.kind == atSpace {
			return false
		}
	}
	return true
}

type combo struct {
	sp []Space
	w  float64
}

// spaceCombos spells gaps of many widths from one to three space
// characters, sorted by width.
func spaceCombos(sp []Space) []combo {
	var out []combo
	for a := range sp {
		out = append(out, combo{[]Space{sp[a]}, sp[a].W})
		for b := a; b < len(sp); b++ {
			out = append(out, combo{[]Space{sp[a], sp[b]}, sp[a].W + sp[b].W})
			for c := b; c < len(sp); c++ {
				out = append(out, combo{[]Space{sp[a], sp[b], sp[c]}, sp[a].W + sp[b].W + sp[c].W})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].w < out[j].w })
	return out
}

// justify spells each of the g runs of spaces in R[start:end] so the
// line grows by extra px, sharing it evenly. Choosing each gap to keep the
// running total on target leaves the line's end within a fraction of the
// finest space.
func justify(R []rune, x []float64, start, end, g int, extra float64, combos []combo) [][]Space {
	out := make([][]Space, 0, g)
	want, got := 0.0, 0.0
	for i := start; i < end; {
		if R[i] != ' ' {
			i++
			continue
		}
		j := i
		for j < end && R[j] == ' ' {
			j++
		}
		want += x[j] - x[i] + extra/float64(g)
		var cs []Space
		// a gap wider than any combination: whole widest ones first
		widest := combos[len(combos)-1]
		for want-got > widest.w*1.5 {
			cs = append(cs, widest.sp...)
			got += widest.w
		}
		need := want - got
		k := sort.Search(len(combos), func(k int) bool { return combos[k].w >= need })
		pick := min(k, len(combos)-1)
		if k > 0 && (k == len(combos) || need-combos[k-1].w < combos[k].w-need) {
			pick = k - 1
		}
		cs = append(cs, combos[pick].sp...)
		got += combos[pick].w
		out = append(out, cs)
		i = j
	}
	return out
}
