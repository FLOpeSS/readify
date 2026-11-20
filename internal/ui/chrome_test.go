package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/state"
)

// TestChromeAutoHide checks when the reader's bars show and hide.
func TestChromeAutoHide(t *testing.T) {
	h := openViewer(t, 1)
	a := &App{th: material.NewTheme(), prefs: state.Prefs{SpeechRate: 1}, msgCh: make(chan string, 4)}
	a.book = &book{doc: h.v.doc, r: h.v.r, viewer: h.v, title: "Test"}
	const H = 700
	var router input.Router
	var ops op.Ops
	gtxAt := func(now time.Time) layout.Context {
		ops.Reset()
		return layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(900, H)),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: now}
	}
	start := time.Now()
	c := &a.chrome
	c.lastMove, c.pointerY = start, -1 // just opened, mouse never moved

	if !a.chromeVisible(gtxAt(start.Add(time.Second)), H) {
		t.Error("bars should show right after opening")
	}
	if a.chromeVisible(gtxAt(start.Add(4*time.Second)), H) {
		t.Error("keyboard reading: bars should hide after 3 s even if the mouse never moved")
	}
	c.pointerY = 10 // resting on the top bar
	if !a.chromeVisible(gtxAt(start.Add(10*time.Second)), H) {
		t.Error("bars should stay while the mouse rests on them")
	}
	c.pointerY = -1 // left the window
	if a.chromeVisible(gtxAt(start.Add(10*time.Second)), H) {
		t.Error("bars should hide once the mouse left the window")
	}
	c.panel = panelText
	if !a.chromeVisible(gtxAt(start.Add(10*time.Second)), H) {
		t.Error("an open panel keeps the bars")
	}
	c.panel = panelNone

	// No redraw loop: once the bars are fully shown and the hide time has
	// passed (mouse on a bar), no wake-up may be scheduled in the past.
	c.alpha, c.pointerY = 1, 10
	now := start.Add(20 * time.Second)
	gtx := gtxAt(now)
	c.lastFrame = now.Add(-16 * time.Millisecond)
	a.animateChrome(gtx, a.chromeVisible(gtx, H))
	router.Frame(&ops)
	if wake, ok := router.WakeupTime(); ok && !wake.After(now) {
		t.Errorf("scheduled a redraw in the past (%v): this would redraw every frame", now.Sub(wake))
	}
}

// TestTextPanelBothLayouts draws the "Aa" panel for pages and for reflowed
// text, and switches between them the way a click does. (Switching to
// reflow once crashed: the text-size row has no clickable middle.)
func TestTextPanelBothLayouts(t *testing.T) {
	h := openViewer(t, 1)
	a := &App{th: material.NewTheme(), prefs: state.Prefs{SpeechRate: 1}, msgCh: make(chan string, 4)}
	a.book = &book{doc: h.v.doc, r: h.v.r, viewer: h.v, title: "Test"}
	t.Cleanup(func() {
		if c := a.book.reflow.cancel; c != nil {
			c()
		}
		a.book.bgWG.Wait()
	})
	a.reflowDefaults()
	pal := a.palette()
	var router input.Router
	var ops op.Ops
	draw := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(900, 700)),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
		a.chrome.panel = panelText
		a.layoutPanels(gtx, pal)
		router.Frame(&ops)
	}
	draw() // pages
	a.toggleReflow()
	draw() // reflow: text size, font, spacing, column
	for range 50 {
		a.pollReflow()
		if !a.book.reflow.building {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	draw()
	a.toggleReflow()
	draw() // back to pages
}
