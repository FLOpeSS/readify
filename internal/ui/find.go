package ui

import (
	"image"
	"math"
	"sort"
	"strings"
	"unicode"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"golang.org/x/text/unicode/norm"

	"github.com/sneto/reader/internal/pdf"
)

// Search matches on the page. The library's index finds the pages; this
// finds the words on them the same way (case and accents ignored, the
// last word as a prefix, "quoted text" as a phrase), marks them and steps
// through them.

// findQuery is a search split into terms. A term is one word, or the
// words of a quoted phrase, which must follow each other.
type findQuery struct {
	terms [][]string // folded words
}

func (q findQuery) empty() bool { return len(q.terms) == 0 }

// parseFind splits a search the way the index does (buildFTSQuery): words
// outside quotes are terms of their own, quoted words form a phrase, and
// an unbalanced trailing quote counts as plain words.
func parseFind(s string) findQuery {
	var q findQuery
	parts := strings.Split(s, `"`)
	unterminated := len(parts)%2 == 0
	for i, part := range parts {
		ws := findWords(part)
		if len(ws) == 0 {
			continue
		}
		if i%2 == 0 || (unterminated && i == len(parts)-1) {
			for _, w := range ws {
				q.terms = append(q.terms, []string{w})
			}
			continue
		}
		q.terms = append(q.terms, ws)
	}
	return q
}

// findWords returns the folded words of s (runs of letters and digits).
func findWords(s string) []string {
	var ws []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			ws = append(ws, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if isFindLetter(r) {
			cur.WriteString(foldRune(r))
		} else {
			flush()
		}
	}
	flush()
	return ws
}

func isFindLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// foldRune lowercases r and drops its accents ("Ç" → "c").
func foldRune(r rune) string {
	if r < 0x80 {
		return string(unicode.ToLower(r))
	}
	var b strings.Builder
	for _, d := range norm.NFD.String(string(unicode.ToLower(r))) {
		if !unicode.Is(unicode.Mn, d) {
			b.WriteRune(d)
		}
	}
	return b.String()
}

// pageWord is one word of a page: chars [start,end) and its folded text.
type pageWord struct {
	start, end int
	text       string
}

// pageWords splits a page's text into words as the index sees them:
// a word broken at a line end ("entra-" / "nhas", or PDFium's removed
// hyphen) is one word.
func pageWords(l *pdf.TextLayout) []pageWord {
	var out []pageWord
	cs := l.Chars
	n := len(cs)
	var cur strings.Builder
	start := -1
	flush := func(end int) {
		if start >= 0 {
			out = append(out, pageWord{start, end, cur.String()})
			cur.Reset()
			start = -1
		}
	}
	for k := 0; k < n; k++ {
		r := cs[k].R
		if isFindLetter(r) {
			if start < 0 {
				start = k
			}
			cur.WriteString(foldRune(r))
			continue
		}
		if start >= 0 {
			if j := lineJoin(cs, k); j > k {
				k = j - 1 // continue the word on the next line
				continue
			}
		}
		flush(k)
	}
	flush(n)
	return out
}

// lineJoin reports where a word continues when chars from k join two
// halves of a word split at a line end: a removed hyphen (U+0002) or a
// soft hyphen, or '-' before the line break. It returns k when they don't.
func lineJoin(cs []pdf.Char, k int) int {
	r := cs[k].R
	j := k + 1
	brk := false
	for j < len(cs) {
		switch cs[j].R {
		case '\r', '\n':
			brk = true
		case ' ', '\t':
		default:
			goto done
		}
		j++
	}
done:
	if j >= len(cs) || !isFindLetter(cs[j].R) {
		return k
	}
	if r == '\x02' || r == 0xAD || (r == '-' && brk) {
		return j
	}
	return k
}

// findMatches returns the char ranges of every match of q on the page,
// in reading order. Every term is marked where it occurs; the last word
// of the last term matches as a prefix.
func findMatches(l *pdf.TextLayout, q findQuery) [][2]int {
	if l == nil || q.empty() {
		return nil
	}
	words := pageWords(l)
	var out [][2]int
	for ti, term := range q.terms {
		last := ti == len(q.terms)-1
	scan:
		for i := 0; i+len(term) <= len(words); i++ {
			for j, w := range term {
				got := words[i+j].text
				if last && j == len(term)-1 {
					if !strings.HasPrefix(got, w) {
						continue scan
					}
				} else if got != w {
					continue scan
				}
			}
			out = append(out, [2]int{words[i].start, words[i+len(term)-1].end})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	// a word matched by two terms is marked once
	merged := out[:0]
	for _, m := range out {
		if k := len(merged) - 1; k >= 0 && m[0] < merged[k][1] {
			merged[k][1] = max(merged[k][1], m[1])
			continue
		}
		merged = append(merged, m)
	}
	return merged
}

// findPos is one match: the n-th on a page.
type findPos struct {
	page, n int
}

// stepFind returns the match after (dir > 0) or before cur. pages are the
// pages with results in book order; count gives each page's matches.
// Without a current match it starts at page here. It wraps around the
// book and skips pages where no match is found on the page itself.
func stepFind(cur findPos, ok bool, dir, here int, pages []int, count func(int) int) (findPos, bool) {
	if len(pages) == 0 {
		return findPos{}, false
	}
	var i int // index in pages to look at next
	if ok {
		if n := count(cur.page); cur.n+dir >= 0 && cur.n+dir < n {
			return findPos{cur.page, cur.n + dir}, true
		}
		i = sort.SearchInts(pages, cur.page)
		if i < len(pages) && pages[i] == cur.page || dir < 0 {
			i += dir
		}
	} else {
		i = sort.SearchInts(pages, here) // first page at or after here
		if dir < 0 && (i == len(pages) || pages[i] != here) {
			i-- // last page before here
		}
	}
	for tries := 0; tries < len(pages); tries++ {
		i = (i%len(pages) + len(pages)) % len(pages)
		if n := count(pages[i]); n > 0 {
			if dir > 0 {
				return findPos{pages[i], 0}, true
			}
			return findPos{pages[i], n - 1}, true
		}
		i += dir
	}
	return findPos{}, false
}

// ---------------------------------------------------------------- viewer

// finder is the viewer's search state, embedded in Viewer.
type finder struct {
	findQ     findQuery
	findText  string
	findPages map[int][][2]int // matches per page, found lazily
	findShown bool             // marks drawn on the pages
	findCur   findPos
	findOK    bool // findCur is set
}

// findColor marks search matches: an orange that is none of the
// highlight colors, drawn as an outline so the words stay as dark as
// the rest of the page.
var findColor = rgb(0xf07400)

// SetFindQuery sets the search whose matches are counted and marked. An
// empty search clears the marks.
func (v *Viewer) SetFindQuery(q string) {
	if q == v.findText {
		return
	}
	v.findText, v.findQ = q, parseFind(q)
	v.findPages = map[int][][2]int{}
	v.findOK = false
	if v.findQ.empty() {
		v.findShown = false
	}
}

// ShowFind turns the search marks on or off.
func (v *Viewer) ShowFind(on bool) {
	v.findShown = on && !v.findQ.empty()
	if !on {
		v.findOK = false
	}
}

// FindShown reports whether search matches are marked.
func (v *Viewer) FindShown() bool { return v.findShown }

// pageFinds returns the matches on page i. With wait it extracts the
// page's text now; otherwise it asks for it in the background and
// reports false until it is there.
func (v *Viewer) pageFinds(i int, wait bool) ([][2]int, bool) {
	if v.findQ.empty() {
		return nil, true
	}
	if m, ok := v.findPages[i]; ok {
		return m, true
	}
	l := v.cachedLayout(i)
	if l == nil && wait {
		l = v.TextLayout(i)
	}
	if l == nil {
		if !wait {
			v.prefetchLayouts(i, i)
		}
		return nil, false
	}
	m := findMatches(l, v.findQ)
	if v.findPages == nil {
		v.findPages = map[int][][2]int{}
	}
	v.findPages[i] = m
	return m, true
}

// FindCount is the number of matches on page i, once its text is known.
func (v *Viewer) FindCount(i int) (int, bool) {
	m, ok := v.pageFinds(i, false)
	return len(m), ok
}

// FindAt shows the n-th match of page (counting from the end when n < 0)
// and marks every match.
func (v *Viewer) FindAt(page, n int) {
	m, _ := v.pageFinds(page, true)
	if n < 0 {
		n += len(m)
	}
	v.findShown = !v.findQ.empty()
	if n < 0 || n >= len(m) {
		v.findOK = false
		v.GoToPage(page)
		return
	}
	v.findCur, v.findOK = findPos{page, n}, true
	v.showCentered(page, m[n][0], m[n][1])
}

// StepFind goes to the next (dir > 0) or previous match among pages, the
// pages with results. It returns the page shown.
func (v *Viewer) StepFind(dir int, pages []int) (int, bool) {
	count := func(p int) int { m, _ := v.pageFinds(p, true); return len(m) }
	pos, ok := stepFind(v.findCur, v.findOK, dir, v.CurrentPage(), pages, count)
	if !ok {
		return 0, false
	}
	v.FindAt(pos.page, pos.n)
	return pos.page, true
}

// showCentered scrolls chars [start,end) of page to the middle of the
// window unless they are already well inside it.
func (v *Viewer) showCentered(page, start, end int) {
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
	if p := v.pageRect(page); p.Max.Y < 0 || p.Min.Y > v.viewSize.Y {
		v.GoToPage(page) // far away: land on the page first
	}
	vr := v.normToView(page, box, v.r.Style())
	top, bottom := v.visibleBand()
	margin := (bottom - top) / 8
	if vr.Min.Y < top+margin || vr.Max.Y > bottom-margin {
		mid := (vr.Min.Y + vr.Max.Y) / 2
		v.ScrollBy(0, float64(mid-(top+bottom)/2))
	}
	if vr.Min.X < 0 || vr.Max.X > v.viewSize.X {
		v.ScrollBy(float64((vr.Min.X+vr.Max.X)/2-v.viewSize.X/2), 0)
	}
}

// drawFinds outlines the search matches on page i; toScreen maps a page
// rectangle to the page image. The current match has a heavier outline.
func (v *Viewer) drawFinds(gtx layout.Context, i int, toScreen func(pdf.Rect) image.Rectangle) {
	if !v.findShown {
		return
	}
	m, ok := v.pageFinds(i, false)
	if !ok {
		return
	}
	l := v.cachedLayout(i)
	if l == nil {
		return
	}
	for n, r := range m {
		cur := v.findOK && v.findCur == findPos{i, n}
		w, col := float32(math.Max(1, float64(gtx.Dp(1.5)))), findColor
		col.A = 200
		if cur {
			w, col.A = float32(gtx.Dp(3)), 255
		}
		for _, pr := range l.Rects(r[0], r[1]) {
			sr := toScreen(v.snap(i, pr)).Inset(-gtx.Dp(1))
			if cur {
				glow := findColor
				glow.A = 70
				g := sr.Inset(-int(w))
				paint.FillShape(gtx.Ops, glow, clip.Stroke{Path: clip.UniformRRect(g, gtx.Dp(4)).Path(gtx.Ops), Width: w}.Op())
			}
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: clip.UniformRRect(sr, gtx.Dp(3)).Path(gtx.Ops), Width: w}.Op())
		}
	}
}
