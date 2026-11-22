package pdf

import "testing"

// fakeInk is a 200x40 page with two "words" of ink on one line: columns
// 20–59 (letters 4px apart) and 80–119; rows 10–29.
func fakeInk() *InkMask {
	m := &InkMask{W: 200, H: 40, ink: make([]bool, 200*40)}
	for y := 10; y < 30; y++ {
		for x := 20; x < 120; x++ {
			inWord := (x < 60 || x >= 80) && x%6 != 0 // small gaps between letters
			m.ink[y*m.W+x] = inWord
		}
	}
	return m
}

func px(x0, x1 int) Rect {
	return Rect{X0: float64(x0) / 200, Y0: 10.0 / 40, X1: float64(x1) / 200, Y1: 30.0 / 40}
}

func TestInkSnap(t *testing.T) {
	m := fakeInk()
	tests := []struct {
		name   string
		in     Rect
		x0, x1 int
	}{
		{"box covers half the first word", px(35, 50), 20, 60},
		{"box starts in the white before it", px(10, 45), 20, 60},
		{"box ends in the gap between words", px(25, 70), 20, 60},
		{"second word, shifted right", px(90, 125), 80, 120},
	}
	for _, tt := range tests {
		got := m.Snap(tt.in)
		if int(got.X0*200+0.5) != tt.x0 || int(got.X1*200+0.5) != tt.x1 {
			t.Errorf("%s: got %.0f–%.0f, want %d–%d", tt.name, got.X0*200, got.X1*200, tt.x0, tt.x1)
		}
	}
	if r := (*InkMask)(nil).Snap(px(1, 5)); r != px(1, 5) {
		t.Error("a nil mask must leave the rectangle alone")
	}
}
