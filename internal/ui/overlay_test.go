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

// TestReflowMode builds the reflowed book, checks the position follows
// when switching modes, and draws it in every text setting.
func TestReflowMode(t *testing.T) {
	h := openViewer(t, 45)
	a := &App{th: material.NewTheme(), prefs: state.Prefs{SpeechRate: 1}, msgCh: make(chan string, 4)}
	a.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()), text.NoSystemFonts())
	a.book = &book{doc: h.v.doc, r: h.v.r, viewer: h.v, title: "Test"}
	t.Cleanup(func() {
		if c := a.book.reflow.cancel; c != nil {
			c()
		}
		a.book.bgWG.Wait()
	})
	pal := a.palette()

	h.v.SetPosition(41, 0)
	h.frame()
	start := time.Now()
	a.toggleReflow()
	u := &a.book.reflow
	for u.building && time.Since(start) < 20*time.Second {
		a.pollReflow()
		time.Sleep(5 * time.Millisecond)
	}
	if u.building || len(u.blocks) == 0 {
		t.Fatalf("reflow not built (building=%v, %d blocks)", u.building, len(u.blocks))
	}
	t.Logf("%d blocks for %d pages in %v", len(u.blocks), h.v.doc.PageCount(), time.Since(start))
	top, ok := a.reflowTopBlock()
	if !ok || top.Spans[len(top.Spans)-1].Page < 41 || top.Spans[0].Page > 42 {
		t.Fatalf("reflow opened at %+v, want around page 42", top.Spans)
	}

	var router input.Router
	var ops op.Ops
	for _, sans := range []bool{false, true} {
		for _, size := range []float64{12, 19, 40} {
			a.prefs.ReflowSans, a.prefs.ReflowSize = sans, size
			ops.Reset()
			gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(900, 700)),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
			a.layoutReflow(gtx, pal)
			router.Frame(&ops)
		}
	}

	// Scroll down a few screens, switch back: the page view follows.
	for range 6 {
		a.reflowScroll(600)
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(900, 700)),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
		a.layoutReflow(gtx, pal)
	}
	top, _ = a.reflowTopBlock()
	a.toggleReflow()
	h.frame()
	// The paragraph is shown a third down the window; that is the page
	// being read (the window's top edge may still show the page before).
	if p := h.v.CurrentPage(); p != top.Spans[0].Page {
		t.Errorf("back in page view reading page %d, want %d", p+1, top.Spans[0].Page+1)
	}
}

// TestReflowNavigation: jumping to a page (contents, search hit, page box)
// while in reflow mode moves the reflowed text, not only the hidden pages.
func TestReflowNavigation(t *testing.T) {
	h := openViewer(t, 45)
	a := &App{th: material.NewTheme(), prefs: state.Prefs{SpeechRate: 1}, msgCh: make(chan string, 4)}
	a.book = &book{doc: h.v.doc, r: h.v.r, viewer: h.v, title: "Test"}
	t.Cleanup(func() {
		if c := a.book.reflow.cancel; c != nil {
			c()
		}
		a.book.bgWG.Wait()
	})
	h.v.SetPosition(5, 0)
	h.frame()
	a.toggleReflow()
	u := &a.book.reflow
	for deadline := time.Now().Add(20 * time.Second); u.building && time.Now().Before(deadline); {
		a.pollReflow()
		time.Sleep(5 * time.Millisecond)
	}
	a.goToPage(41)
	top, ok := a.reflowTopBlock()
	if !ok || top.Spans[len(top.Spans)-1].Page < 41 {
		t.Fatalf("reflow did not move to page 42: top block %+v", top.Spans)
	}
	// Toggling off while a build runs cancels it without a spurious flash.
	a.toggleReflow()
	a.toggleReflow() // on: uses the built blocks
	if u.building {
		t.Fatal("blocks should be reused")
	}
	u.blocks = nil
	a.toggleReflow() // off
	a.toggleReflow() // on: rebuilds
	a.toggleReflow() // off during the build: the analysis finishes (it also
	// feeds the generated contents) but reflow stays off, silently.
	for deadline := time.Now().Add(20 * time.Second); u.building && time.Now().Before(deadline); {
		a.pollReflow()
		time.Sleep(5 * time.Millisecond)
	}
	if u.on || u.blocks == nil {
		t.Fatalf("after the build: on=%v, %d blocks", u.on, len(u.blocks))
	}
	select {
	case m := <-a.msgCh:
		t.Fatalf("unexpected message %q", m)
	default:
	}
}
