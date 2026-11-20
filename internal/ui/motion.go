package ui

import (
	"context"
	"image"
	"os/exec"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
)

// Motion: popovers fade in while growing slightly from the point they
// open from, so they read as coming out of the button that opened them.
// Short and ease-out (fast start, gentle stop); closing is instant.

const appearDur = 160 * time.Millisecond

type appearState struct {
	start time.Time
	frame uint64 // last frame the popover was drawn in
}

// appear animates the popover drawn until the returned function is
// called. key identifies the popover; it restarts after the popover was
// not drawn for a frame (closed and opened again). origin is the point,
// in the popover's own coordinates, it grows from. Only the drawing is
// transformed; hit areas registered before appear stay where they are.
func (a *App) appear(gtx layout.Context, key any, origin image.Point) func() {
	if a.noMotion {
		return func() {}
	}
	if a.anims == nil {
		a.anims = map[any]*appearState{}
	}
	st := a.anims[key]
	if st == nil || st.frame+1 < a.frameN {
		st = &appearState{start: gtx.Now}
		a.anims[key] = st
	}
	st.frame = a.frameN
	t := float32(gtx.Now.Sub(st.start)) / float32(appearDur)
	if t >= 1 {
		return func() {}
	}
	t = max(0, t)
	gtx.Execute(op.InvalidateCmd{})
	e := 1 - (1-t)*(1-t)*(1-t) // ease-out cubic
	s := 0.95 + 0.05*e
	o := f32.Pt(float32(origin.X), float32(origin.Y))
	lift := float32(gtx.Dp(4)) * (1 - e)
	tr := op.Affine(f32.AffineId().Scale(o, f32.Pt(s, s)).Offset(f32.Pt(0, -lift))).Push(gtx.Ops)
	fade := paint.PushOpacity(gtx.Ops, e)
	return func() {
		fade.Pop()
		tr.Pop()
	}
}

// desktopAnimations reports whether the desktop wants animations (GNOME's
// "Animations" switch in Accessibility); true when it can't tell.
func desktopAnimations() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.desktop.interface", "enable-animations").Output()
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(out)) != "false"
}
