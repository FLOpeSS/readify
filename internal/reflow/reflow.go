// Package reflow turns positioned PDF characters into paragraphs and
// headings suitable for a reflowable reading mode.
package reflow

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sneto/reader/internal/pdf"
)

// Page is the positioned text of one page.
type Page struct {
	Index int // 0-based page number
	Chars []pdf.Char
}

// Kind is the kind of a block.
type Kind int

const (
	Paragraph Kind = iota
	Heading
)

// Span is the part of a block on one page: chars [Start, End) of that page.
type Span struct{ Page, Start, End int }

// Block is a paragraph or heading.
type Block struct {
	Kind  Kind
	Text  string // whitespace collapsed, hyphen joins applied
	Spans []Span // in order; a paragraph continuing on the next page has 2 spans
}

// charItem is one visible character belonging to a line.
type charItem struct {
	idx   int
	r     rune
	x0    float64
	x1    float64
	space bool // a word separator preceded this character
}

// textLine is a run of characters on one page sharing a baseline.
type textLine struct {
	y0, y1  float64
	x0, x1  float64
	items   []charItem
	heights []float64
	dropCap bool
}

func (l *textLine) start() int { return l.items[0].idx }
func (l *textLine) end() int   { return l.items[len(l.items)-1].idx + 1 }

func (l *textLine) center() float64 { return (l.y0 + l.y1) / 2 }

func (l *textLine) text() string {
	var b strings.Builder
	wrote := false
	for _, it := range l.items {
		if it.space && wrote {
			b.WriteByte(' ')
		}
		b.WriteRune(it.r)
		wrote = true
	}
	return b.String()
}

func (l *textLine) medianHeight() float64 { return median(l.heights) }

type pageInfo struct {
	index int
	chars []pdf.Char
	h     float64
	lines []textLine
	l, r  float64
	pitch float64
}

// Build analyzes all pages (in order) and returns the blocks of the book.
func Build(pages []Page) []Block {
	if len(pages) == 0 {
		return nil
	}

	infos := make([]pageInfo, 0, len(pages))
	for _, p := range pages {
		h := pageHeight(p.Chars)
		lines := buildLines(p.Chars, h)

		kept := lines[:0]
		for i := range lines {
			removePageNumberToken(&lines[i], p.Index+1, 0.03)
			if len(lines[i].items) == 0 {
				continue
			}
			if isDigitLine(lines[i].text()) {
				continue
			}
			kept = append(kept, lines[i])
		}
		lines = mergeDropCaps(kept, h)
		infos = append(infos, pageInfo{index: p.Index, chars: p.Chars, h: h, lines: lines})
	}

	removeRepeatedEdges(infos)

	for i := range infos {
		infos[i].l, infos[i].r, infos[i].pitch = metrics(infos[i].lines, infos[i].h)
	}

	var blocks []Block
	var prevLine *textLine
	var prevInfo *pageInfo

	for pi := range infos {
		info := &infos[pi]
		for j := range info.lines {
			ln := &info.lines[j]

			if isHeading(ln, info.h) {
				if j > 0 && isHeading(&info.lines[j-1], info.h) &&
					len(blocks) > 0 && blocks[len(blocks)-1].Kind == Heading &&
					blocks[len(blocks)-1].Spans[len(blocks[len(blocks)-1].Spans)-1].Page == info.index {
					appendLine(&blocks[len(blocks)-1], info.index, ln)
				} else {
					blocks = append(blocks, Block{
						Kind:  Heading,
						Text:  ln.text(),
						Spans: []Span{{Page: info.index, Start: ln.start(), End: ln.end()}},
					})
				}
				prevLine = ln
				continue
			}

			brk := true
			if len(blocks) > 0 && blocks[len(blocks)-1].Kind == Paragraph {
				switch {
				case j > 0:
					brk = needBreak(&info.lines[j-1], ln, info.l, info.r, info.pitch, false)
				case prevLine != nil && prevInfo != nil:
					brk = needBreak(prevLine, ln, info.l, prevInfo.r, info.pitch, true)
				default:
					brk = false
				}
			}

			if brk {
				blocks = append(blocks, Block{
					Kind:  Paragraph,
					Text:  ln.text(),
					Spans: []Span{{Page: info.index, Start: ln.start(), End: ln.end()}},
				})
			} else {
				appendLine(&blocks[len(blocks)-1], info.index, ln)
			}
			prevLine = ln
		}
		if len(info.lines) > 0 {
			prevLine = &info.lines[len(info.lines)-1]
			prevInfo = info
		}
	}

	for i := range blocks {
		blocks[i].Text = cleanText(blocks[i].Text)
	}
	return blocks
}

func appendLine(b *Block, page int, ln *textLine) {
	if n := len(b.Spans); n > 0 && b.Spans[n-1].Page == page {
		b.Spans[n-1].End = ln.end()
	} else {
		b.Spans = append(b.Spans, Span{Page: page, Start: ln.start(), End: ln.end()})
	}
	b.Text = joinLines(b.Text, ln.text())
}

func joinLines(a, b string) string {
	if a == "" {
		return b
	}
	if strings.HasSuffix(a, "\x02") {
		return strings.TrimSuffix(a, "\x02") + b
	}
	return a + " " + b
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\x02", "")
	return strings.Join(strings.Fields(s), " ")
}

func pageHeight(chars []pdf.Char) float64 {
	var hs []float64
	for _, c := range chars {
		if c.Rotated || c.R == 0 || unicode.IsSpace(c.R) || c.Box.Empty() {
			continue
		}
		hs = append(hs, c.Box.Y1-c.Box.Y0)
	}
	return median(hs)
}

func buildLines(chars []pdf.Char, h float64) []textLine {
	var lines []textLine
	pendingSpace := false

	for i, c := range chars {
		r := c.R
		if c.Rotated || r == 0 || r == '\r' || r == '\n' {
			continue
		}
		if r == 0xFE0F || r == 0x20E3 {
			// Emoji style selector and the keycap frame: "1️⃣" reads as
			// "1" (the frame can't be drawn around a digit from another font).
			continue
		}
		if unicode.IsSpace(r) {
			pendingSpace = true
			continue
		}
		if c.Box.Empty() {
			continue
		}

		cy := (c.Box.Y0 + c.Box.Y1) / 2
		joined := false
		if n := len(lines); n > 0 {
			ln := &lines[n-1]
			lo, hi := ln.y0, ln.y1
			if hi-lo < h {
				mid := (lo + hi) / 2
				lo, hi = mid-h/2, mid+h/2
			}
			tol := 0.25 * h
			if cy >= lo-tol && cy <= hi+tol {
				ln.y0 = math.Min(ln.y0, c.Box.Y0)
				ln.y1 = math.Max(ln.y1, c.Box.Y1)
				ln.x1 = math.Max(ln.x1, c.Box.X1)
				ln.items = append(ln.items, charItem{
					idx: i, r: r, x0: c.Box.X0, x1: c.Box.X1, space: pendingSpace,
				})
				ln.heights = append(ln.heights, c.Box.Y1-c.Box.Y0)
				pendingSpace = false
				joined = true
			}
		}
		if joined {
			continue
		}

		lines = append(lines, textLine{
			y0: c.Box.Y0,
			y1: c.Box.Y1,
			x0: c.Box.X0,
			x1: c.Box.X1,
			items: []charItem{{
				idx: i, r: r, x0: c.Box.X0, x1: c.Box.X1,
			}},
			heights: []float64{c.Box.Y1 - c.Box.Y0},
		})
		pendingSpace = false
	}
	return lines
}

// removePageNumberToken drops a leading or trailing token equal to the page
// number when a horizontal gap separates it from the rest of the line.
func removePageNumberToken(ln *textLine, num int, minGap float64) {
	target := strconv.Itoa(num)
	n := len(target)
	if len(ln.items) <= n {
		return
	}

	changed := false
	if itemText(ln.items[:n]) == target {
		if ln.items[n].x0-ln.items[n-1].x1 > minGap {
			ln.items = ln.items[n:]
			ln.items[0].space = false
			changed = true
		}
	}

	m := len(ln.items)
	if m > n && itemText(ln.items[m-n:]) == target {
		first := ln.items[m-n]
		prev := ln.items[m-n-1]
		if first.x0-prev.x1 > minGap {
			ln.items = ln.items[:m-n]
			changed = true
		}
	}

	if changed && len(ln.items) > 0 {
		ln.x0 = ln.items[0].x0
		ln.x1 = ln.items[0].x1
		for _, it := range ln.items[1:] {
			ln.x1 = math.Max(ln.x1, it.x1)
		}
	}
}

func itemText(items []charItem) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteRune(it.r)
	}
	return b.String()
}

func isDigitLine(s string) bool {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 3 {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func mergeDropCaps(lines []textLine, h float64) []textLine {
	if h <= 0 {
		return lines
	}
	out := make([]textLine, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if len(ln.items) == 1 && !unicode.IsSpace(ln.items[0].r) &&
			ln.y1-ln.y0 > 2.5*h && i+1 < len(lines) {
			next := &lines[i+1]
			drop := ln.items[0]
			drop.space = false
			next.items = append([]charItem{drop}, next.items...)
			next.x0 = math.Min(next.x0, drop.x0)
			next.y0 = math.Min(next.y0, ln.y0)
			next.y1 = math.Max(next.y1, ln.y1)
			next.dropCap = true
			continue
		}
		out = append(out, ln)
	}
	return out
}

func removeRepeatedEdges(infos []pageInfo) {
	dropFirst := make([]bool, len(infos))
	dropLast := make([]bool, len(infos))

	for i := range infos {
		for _, j := range []int{i - 1, i + 1} {
			if j < 0 || j >= len(infos) {
				continue
			}
			if edgeEqual(infos[i].lines, infos[j].lines, true) {
				dropFirst[i] = true
			}
			if edgeEqual(infos[i].lines, infos[j].lines, false) {
				dropLast[i] = true
			}
		}
	}

	for i := range infos {
		if dropFirst[i] && len(infos[i].lines) > 0 {
			infos[i].lines = infos[i].lines[1:]
		}
		if dropLast[i] && len(infos[i].lines) > 0 {
			infos[i].lines = infos[i].lines[:len(infos[i].lines)-1]
		}
	}
}

func edgeEqual(a, b []textLine, first bool) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	var x, y string
	if first {
		x = lettersOnly(a[0].text())
		y = lettersOnly(b[0].text())
	} else {
		x = lettersOnly(a[len(a)-1].text())
		y = lettersOnly(b[len(b)-1].text())
	}
	return x != "" && x == y
}

func lettersOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func metrics(lines []textLine, h float64) (l, r, pitch float64) {
	if len(lines) == 0 {
		return 0, 1, 2.5 * h
	}

	counts := make(map[int]int, len(lines))
	bestKey, bestCount := 0, -1
	for _, ln := range lines {
		k := int(math.Round(ln.x0 / 0.005))
		counts[k]++
		if counts[k] > bestCount || (counts[k] == bestCount && k < bestKey) {
			bestKey, bestCount = k, counts[k]
		}
	}
	l = float64(bestKey) * 0.005

	xs := make([]float64, len(lines))
	for i, ln := range lines {
		xs[i] = ln.x1
	}
	sort.Float64s(xs)
	idx := int(math.Ceil(0.9*float64(len(xs)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(xs) {
		idx = len(xs) - 1
	}
	r = xs[idx]

	var diffs []float64
	for i := 1; i < len(lines); i++ {
		d := lines[i].center() - lines[i-1].center()
		if d > 0 {
			diffs = append(diffs, d)
		}
	}
	if len(diffs) == 0 {
		pitch = 2.5 * h
	} else {
		pitch = median(diffs)
	}
	return l, r, pitch
}

func isHeading(ln *textLine, h float64) bool {
	if h <= 0 || len(ln.items) == 0 {
		return false
	}
	if utf8.RuneCountInString(ln.text()) > 100 {
		return false
	}
	if startsWithDialogue(ln.text()) {
		return false
	}
	return ln.medianHeight() >= 1.35*h
}

func needBreak(prev, cur *textLine, curLeft, prevRight, pitch float64, crossPage bool) bool {
	if !crossPage && cur.y0-prev.y1 > 1.6*pitch {
		return true
	}
	if cur.x0 > curLeft+0.02 && !cur.dropCap {
		return true
	}
	if startsWithDialogue(cur.text()) {
		return true
	}
	if prev.x1 < prevRight-0.08 && endsPunctuated(prev.text()) {
		return true
	}
	return false
}

func startsWithDialogue(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '—' || r == '–'
}

func endsPunctuated(s string) bool {
	if strings.HasSuffix(s, "\x02") {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	switch r {
	case '.', '!', '?', ':', '…', '»', '”', '"':
		return true
	}
	return false
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	n := len(c)
	if n%2 == 1 {
		return c[n/2]
	}
	return (c[n/2-1] + c[n/2]) / 2
}
