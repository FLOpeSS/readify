package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/reflow"
	"github.com/sneto/reader/internal/state"
)

// reflowMeasures are the column presets in characters per line: Narrow,
// Medium and Wide, inside the comfortable 45–80 range for prose. Set in
// characters, the column follows the font size.
var reflowMeasures = []float64{60, 68, 80}

// typo is the Reflow text settings in use (the prefs hold the current
// book's, which are also the default for a book read for the first time).
func (a *App) typo() *state.Typography {
	p := a.prefs
	return &state.Typography{Size: p.ReflowSize, Line: p.ReflowLine, Measure: p.ReflowMeasure, Sans: p.ReflowSans, Indent: p.ReflowIndent,
		Justify: p.ReflowJustify, Hyphens: p.ReflowHyphens}
}

// useTypo applies a book's saved text settings.
func (a *App) useTypo(t *state.Typography) {
	if t == nil {
		return
	}
	p := &a.prefs
	if t.Size > 0 {
		p.ReflowSize = t.Size
	}
	if t.Line > 0 {
		p.ReflowLine = t.Line
	}
	if t.Measure > 0 {
		p.ReflowMeasure = t.Measure
	}
	p.ReflowSans, p.ReflowIndent = t.Sans, t.Indent
	p.ReflowJustify, p.ReflowHyphens = t.Justify, t.Hyphens
}

// measureFromWidth carries an old column choice in dp (540, 680, 900)
// over to the presets in characters.
func measureFromWidth(dp float64) float64 {
	if dp == 0 {
		return reflowMeasures[1]
	}
	return reflowMeasures[nearest([]float64{540, 680, 900}, dp)]
}

// typical running text, to measure the average character width
const measureSample = "Que me conste, ainda ninguém relatou o seu próprio delírio; faço-o eu, " +
	"e a ciência mo agradecerá. It was the best of times, it was the worst of times."

type charWKey struct {
	face font.Typeface
	size float32
	px   float32
}

// charWidth is the average width in px of a character of running text in
// face at size.
func (a *App) charWidth(gtx layout.Context, face font.Typeface, size unit.Sp) float64 {
	k := charWKey{face, float32(size), gtx.Metric.PxPerSp}
	if w, ok := a.charW[k]; ok {
		return w
	}
	var ops op.Ops
	g := gtx
	g.Ops = &ops
	g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
	l := material.Label(a.th, size, measureSample)
	l.Font.Typeface = face
	l.MaxLines = 1
	d := l.Layout(g)
	w := max(1, float64(d.Size.X)/float64(len([]rune(measureSample))))
	if a.charW == nil {
		a.charW = map[charWKey]float64{}
	}
	a.charW[k] = w
	return w
}

// reflowLead is how many runes the shown text of block i has before the
// block's own text: an em space for a first-line indent.
func (a *App) reflowLead(i int) int {
	if !a.prefs.ReflowIndent {
		return 0
	}
	bs := a.book.reflow.blocks
	if i <= 0 || bs[i].Kind != reflow.Paragraph || bs[i-1].Kind != reflow.Paragraph { // none after a heading
		return 0
	}
	return 1
}
