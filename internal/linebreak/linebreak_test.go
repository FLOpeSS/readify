package linebreak

import (
	"math"
	"strings"
	"testing"
	"unicode"
)

// A made-up font: letters 10 px, a space 5, the narrower spaces 1–3, an en
// space 10, a hyphen 6, an em space (the indent) 20.
var spaces = []Space{{' ', 5}, {' ', 1}, {' ', 2}, {' ', 3}, {' ', 10}}

func adv(r rune) float64 {
	for _, s := range spaces {
		if s.R == r {
			return s.W
		}
	}
	switch r {
	case '\n':
		return 0
	case '-':
		return 6
	case ' ':
		return 20
	}
	return 10
}

func xs(s string) []float64 {
	x := []float64{0}
	for _, r := range s {
		x = append(x, x[len(x)-1]+adv(r))
	}
	return x
}

func lineWidths(shown string) []float64 {
	var out []float64
	for _, l := range strings.Split(shown, "\n") {
		w := 0.0
		for _, r := range l {
			w += adv(r)
		}
		out = append(out, w)
	}
	return out
}

// syllables breaks every word of letters after each vowel that has two
// letters before it and three after: enough to exercise hyphenation.
func syllables(w []rune) []int {
	var at []int
	for k := 2; k <= len(w)-3; k++ {
		if strings.ContainsRune("aeiouáéíóú", unicode.ToLower(w[k-1])) {
			at = append(at, k)
		}
	}
	return at
}

const para = "Que me conste, ainda ninguém relatou o seu próprio delírio; faço-o eu, " +
	"e a ciência mo agradecerá. Se o leitor não é dado à contemplação destes " +
	"fenômenos mentais, pode saltar o capítulo; vá direito à narração."

// checkMaps asserts that the shown text, read back through SrcAt, is the
// paragraph, and that ShownAt finds every rune that is not a space.
func checkMaps(t *testing.T, text string, tx Text) {
	t.Helper()
	src := []rune(text)
	shown := []rune(tx.Shown)
	for k, r := range src {
		s := tx.ShownAt(k)
		if r != ' ' && (s >= len(shown) || shown[s] != r) {
			t.Fatalf("rune %d %q is shown at %d as %q", k, r, s, string(shown[min(s, len(shown)-1)]))
		}
		if r != ' ' && tx.SrcAt(s) != k {
			t.Fatalf("SrcAt(ShownAt(%d)) = %d", k, tx.SrcAt(s))
		}
	}
	if tx.ShownAt(len(src)) != len(shown) || tx.SrcAt(len(shown)) != len(src) {
		t.Fatal("the ends don't map to each other")
	}
	// Copying a selection rebuilds the paragraph's own text: no line ends,
	// added hyphens or spelled-out gaps.
	if got := string(src[tx.SrcAt(0):tx.SrcAt(len(shown))]); got != text {
		t.Fatalf("round trip lost text: %q", got)
	}
}

func TestIdentityWhenOff(t *testing.T) {
	tx := Layout(" ", para, xs(" "+para), Params{Width: 600, Spaces: spaces})
	if tx.Shown != " "+para {
		t.Fatalf("shown %q", tx.Shown)
	}
	if tx.ShownAt(0) != 1 || tx.SrcAt(0) != 0 || tx.SrcAt(1) != 0 {
		t.Fatal("the indent should shift the map by one")
	}
	checkMaps(t, para, tx)
}

func TestJustified(t *testing.T) {
	for _, hyph := range []bool{false, true} {
		p := Params{Width: 600, Justify: true, HyphenW: 6, Spaces: spaces}
		if hyph {
			p.Hyphen = syllables
		}
		tx := Layout("", para, xs(para), p)
		ws := lineWidths(tx.Shown)
		if len(ws) < 3 {
			t.Fatalf("hyph=%v: %d lines: %q", hyph, len(ws), tx.Shown)
		}
		for i, w := range ws[:len(ws)-1] {
			if math.Abs(w-p.Width) > 1 {
				t.Errorf("hyph=%v line %d is %.1f px, want %.0f: %q", hyph, i, w, p.Width, strings.Split(tx.Shown, "\n")[i])
			}
		}
		if last := ws[len(ws)-1]; last > p.Width {
			t.Errorf("hyph=%v: last line %.1f px is too wide", hyph, last)
		}
		if strings.Contains(tx.Shown, " \n") || strings.HasPrefix(strings.Split(tx.Shown, "\n")[1], " ") {
			t.Errorf("hyph=%v: a line ends or starts with a space: %q", hyph, tx.Shown)
		}
		checkMaps(t, para, tx)
	}
}

func TestHyphenationFillsRaggedLines(t *testing.T) {
	p := Params{Width: 600, HyphenW: 6, Spaces: spaces, Hyphen: syllables}
	tx := Layout("", para, xs(para), p)
	lines := strings.Split(tx.Shown, "\n")
	hyphens := 0
	for i, l := range lines {
		if w := lineWidths(l)[0]; w > p.Width {
			t.Errorf("line %d is %.0f px, wider than %.0f", i, w, p.Width)
		}
		if strings.HasSuffix(l, "-") && !strings.HasSuffix(l, "faço-") {
			hyphens++
		}
		if i < len(lines)-1 && p.Width-lineWidths(l)[0] > p.Width/10+60 {
			t.Errorf("line %d ends %.0f px short: %q", i, p.Width-lineWidths(l)[0], l)
		}
	}
	if hyphens == 0 {
		t.Errorf("no word was broken: %q", tx.Shown)
	}
	checkMaps(t, para, tx)
}

func TestBreaks(t *testing.T) {
	text := "faço-o 2024-12-05 http://ex.com/abcdefgh"
	R := []rune(text)
	c, runs := breaks(R, 0, syllables)
	var got []string
	for _, b := range c {
		got = append(got, string(R[:b.end])+"|")
	}
	// after the dash between letters; never inside a number or an address
	want := []string{"faço-|", "faço-o|", "faço-o 2024-12-05|", text + "|"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("breaks:\n got %q\nwant %q", got, want)
	}
	if len(runs) != 2 {
		t.Errorf("space runs %v", runs)
	}
}

func TestIndentAndLongWord(t *testing.T) {
	text := "Antidisestablishmentarianismos e mais palavras para encher a linha toda."
	p := Params{Width: 200, Justify: true, HyphenW: 6, Spaces: spaces}
	tx := Layout(" ", text, xs(" "+text), p)
	if !strings.HasPrefix(tx.Shown, " Antidis") {
		t.Fatalf("shown %q", tx.Shown)
	}
	// The long word is wider than the line: it stays whole, alone.
	if first := strings.Split(tx.Shown, "\n")[0]; first != " Antidisestablishmentarianismos" {
		t.Errorf("first line %q", first)
	}
	checkMaps(t, text, tx)
}

func TestJustifySpreadsEvenly(t *testing.T) {
	combos := spaceCombos(spaces)
	R := []rune("aa bb cc dd")
	x := xs(string(R))
	fill := justify(R, x, 0, len(R), 3, 13, combos) // 3 gaps of 5 → 3 of ~9.33
	total := 0.0
	for _, g := range fill {
		w := 0.0
		for _, s := range g {
			w += s.W
		}
		if w < 8 || w > 11 {
			t.Errorf("gap %.0f px, want about 9.3", w)
		}
		total += w
	}
	if total != 28 {
		t.Errorf("gaps add up to %.0f, want 28", total)
	}
}

// TestNoTailAlone: the last word of a paragraph is not broken so that its
// end sits alone on the last line, justified or ragged.
func TestNoTailAlone(t *testing.T) {
	text := "A modo que não gostaste, Virgília? Virgília abanou a cabeça."
	for _, justify := range []bool{true, false} {
		// 555 px in all; "…abanou a ca-" is 511 and fits, "cabeça." doesn't
		p := Params{Width: 520, Justify: justify, HyphenW: 6, Spaces: spaces, Hyphen: syllables}
		tx := Layout("", text, xs(text), p)
		if strings.Contains(tx.Shown, "ca-\nbeça") || !strings.Contains(tx.Shown, "\n") {
			t.Errorf("justify=%v: want \"…a\" / \"cabeça.\", got %q", justify, tx.Shown)
		}
		checkMaps(t, text, tx)
	}
}
