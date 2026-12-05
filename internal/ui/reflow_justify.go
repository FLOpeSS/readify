package ui

import (
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"

	"github.com/sneto/reader/internal/hyphen"
	"github.com/sneto/reader/internal/linebreak"
	"github.com/sneto/reader/internal/reflow"
)

// Justified and hyphenated Reflow text. Gio's labels do neither, so a
// paragraph is shaped once on a single line to learn where each rune
// falls, broken into lines by package linebreak, and handed to the label
// with its line ends, hyphens and spelled-out gaps. The result is kept
// until the column, the font or the settings change.

// shownKey is everything a paragraph's lines depend on.
type shownKey struct {
	width, px     int
	face          font.Typeface
	lead          int
	justify, hyph bool
	lang          string
}

type shownText struct {
	key shownKey
	t   linebreak.Text
}

// spaceChars are the spaces a justified gap is spelled with: the plain
// space, then en, three-, four- and six-per-em, punctuation, thin and
// hair spaces. Fonts without them get them from the shaper's fallback,
// which sizes them as Unicode says.
var spaceChars = []rune{' ', ' ', ' ', ' ', ' ', ' ', ' ', ' '}

// spaceSet is the widths of the spaces and of a hyphen in a face and size.
type spaceSet struct {
	spaces []linebreak.Space
	hyphen float64
}

// reflowShown is block i as the label shows it: after lead em-space
// indents, and set justified or hyphenated when chosen. width is the
// column in px.
func (a *App) reflowShown(gtx layout.Context, i, lead int, face font.Typeface, size unit.Sp, width int) *linebreak.Text {
	u := &a.book.reflow
	blk := u.blocks[i]
	p := a.prefs
	heading := blk.Kind == reflow.Heading // centred: set as it is
	k := shownKey{width: width, px: gtx.Sp(size), face: face, lead: lead,
		justify: p.ReflowJustify && !heading, hyph: p.ReflowHyphens && !heading}
	if k.hyph {
		k.lang = a.bookLang()
	}
	if u.sel.shown == nil {
		u.sel.shown = map[int]*shownText{}
	}
	if s, ok := u.sel.shown[i]; ok && s.key == k {
		return &s.t
	}
	leadS := strings.Repeat(" ", lead)
	var hyph func([]rune) []int
	if h := hyphen.For(k.lang); k.hyph && h != nil {
		hyph = h.Points
	}
	var t linebreak.Text
	if !k.justify && hyph == nil {
		t = linebreak.Identity(leadS, blk.Text)
	} else {
		sp := a.spaceSet(gtx, face, size)
		x := a.runeX(gtx, font.Font{Typeface: face}, size, leadS+blk.Text)
		// A little short of the column, so the shaper never wraps a line
		// again over a rounding or a kerning pair.
		t = linebreak.Layout(leadS, blk.Text, x, linebreak.Params{
			Width: float64(width) - 2, Justify: k.justify, Hyphen: hyph,
			HyphenW: sp.hyphen, Spaces: sp.spaces,
		})
	}
	s := &shownText{key: k, t: t}
	u.sel.shown[i] = s
	return &s.t
}

// runeX shapes s on one line and returns the pen position before each of
// its runes, and after the last. Runes inside a ligature share its width.
func (a *App) runeX(gtx layout.Context, f font.Font, size unit.Sp, s string) []float64 {
	n := len([]rune(s))
	x := make([]float64, n+1)
	sh := a.th.Shaper
	sh.LayoutString(text.Parameters{
		Font:     f,
		PxPerEm:  fixed.I(gtx.Sp(size)),
		MaxWidth: 1 << 24,
		Locale:   gtx.Locale,
	}, s)
	k := 0
	start := 0.0 // where the current cluster began
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		if g.Flags&text.FlagClusterBreak == 0 {
			continue
		}
		end := fix(g.X + g.Advance)
		if g.Runes == 0 {
			start = end
			continue
		}
		for r := 0; r < int(g.Runes) && k+r < n; r++ {
			x[k+r+1] = start + (end-start)*float64(r+1)/float64(g.Runes)
		}
		k += int(g.Runes)
		start = end
	}
	for ; k < n; k++ { // runes the shaper didn't report: no width
		x[k+1] = x[k]
	}
	return x
}

func fix(v fixed.Int26_6) float64 { return float64(v) / 64 }

func (a *App) spaceSet(gtx layout.Context, face font.Typeface, size unit.Sp) spaceSet {
	k := charWKey{face, float32(size), gtx.Metric.PxPerSp}
	if s, ok := a.spaces[k]; ok {
		return s
	}
	f := font.Font{Typeface: face}
	em := float64(gtx.Sp(size))
	var s spaceSet
	for _, r := range spaceChars {
		w := a.runeX(gtx, f, size, string(r))[1]
		if w > 0 && w < em { // a face that draws a box for it would be wider
			s.spaces = append(s.spaces, linebreak.Space{R: r, W: w})
		}
	}
	if len(s.spaces) == 0 || s.spaces[0].R != ' ' {
		s.spaces = append([]linebreak.Space{{R: ' ', W: em / 4}}, s.spaces...)
	}
	s.hyphen = a.runeX(gtx, f, size, "-")[1]
	if a.spaces == nil {
		a.spaces = map[charWKey]spaceSet{}
	}
	a.spaces[k] = s
	return s
}
