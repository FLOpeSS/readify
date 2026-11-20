package ui

import (
	"testing"

	"gioui.org/app"
)

// TestInvalidateWithWindow: the helper background work uses to request a
// frame must work with a real window (it once called itself forever,
// crashing the app at startup, which tests without a window missed).
func TestInvalidateWithWindow(t *testing.T) {
	a := &App{w: new(app.Window)}
	a.invalidate()
	(&App{}).invalidate() // and without one
}
