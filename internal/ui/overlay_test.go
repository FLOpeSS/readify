package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/dict"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/speech"
	"github.com/sneto/reader/internal/state"
)

// TestOverlaysRender draws the read-aloud bar, the definition card and a
// link preview in their different states, to catch layout crashes.
func TestOverlaysRender(t *testing.T) {
	h := openViewer(t, 13)
	a := &App{w: new(app.Window), th: material.NewTheme(), prefs: state.Prefs{SpeechRate: 1}, msgCh: make(chan string, 4)}
	a.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()), text.NoSystemFonts())
	a.book = &book{doc: h.v.doc, r: h.v.r, viewer: h.v, title: "Test"}
	pal := a.palette()

	var router input.Router
	var ops op.Ops
	draw := func(name string, f func(gtx layout.Context)) {
		t.Helper()
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(900, 700)),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
		h.v.Layout(gtx, pal.bar, pal.bar, pal.accent)
		f(gtx)
		router.Frame(&ops)
	}
	c := &a.book.comfort

	// read-aloud bar: playing (no narrator yet) and with a narrator
	c.active = true
	draw("reading bar", func(gtx layout.Context) { a.layoutReadingBar(gtx, pal) })
	c.narr = &speech.Narrator{Engine: speech.Espeak{}}
	draw("reading bar with engine", func(gtx layout.Context) { a.layoutReadingBar(gtx, pal) })

	// definition card: busy, error, results (incl. a foreign-language one)
	c.langDone, c.lang = true, "pt"
	c.defWord, c.defAnchor, c.defBusy = "pensante", image.Rect(300, 300, 380, 320), true
	draw("definition busy", func(gtx layout.Context) { a.layoutDefinition(gtx, pal) })
	c.defBusy, c.defErr = false, "timeout"
	draw("definition error", func(gtx layout.Context) { a.layoutDefinition(gtx, pal) })
	c.defErr, c.defSource = "", "Wiktionary"
	c.defEntries = []dict.Entry{
		{Word: "pensante", PartOfSpeech: "Adjective", Language: "Spanish", LangCode: "es", Definitions: []string{"thinking"}},
		{Word: "pensante", PartOfSpeech: "Adjective", Language: "Portuguese", LangCode: "pt", Definitions: []string{"que pensa", "two", "three"}},
	}
	c.defAnchor = image.Rect(850, 680, 899, 699) // near the corner: must stay on screen
	draw("definition results", func(gtx layout.Context) { a.layoutDefinition(gtx, pal) })
	c.defWord = ""

	// link preview: internal (renders the destination) and external
	h.v.hoverLink, h.v.hoverOK, h.v.hoverAt = pdf.Link{Page: 12, Y: 0.3}, true, image.Pt(400, 200)
	c.hoverSeen, c.hoverAt = h.v.hoverLink, time.Now().Add(-time.Second)
	draw("internal link preview", func(gtx layout.Context) { a.layoutLinkPreview(gtx, pal) })
	deadline := time.Now().Add(3 * time.Second)
	for {
		if p, ready := a.preview(h.v.hoverLink); ready {
			if p.size.X == 0 || p.size.Y == 0 {
				t.Fatalf("empty preview image %v", p.size)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("link preview never rendered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	draw("internal link preview ready", func(gtx layout.Context) { a.layoutLinkPreview(gtx, pal) })
	h.v.hoverLink = pdf.Link{Page: -1, Y: -1, URI: "https://example.com/a/very/long/path"}
	c.hoverSeen, c.hoverAt = h.v.hoverLink, time.Now().Add(-time.Second)
	draw("external link preview", func(gtx layout.Context) { a.layoutLinkPreview(gtx, pal) })
}
