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
