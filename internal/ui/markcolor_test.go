package ui

import (
	"image/color"
	"math"
	"testing"

	"github.com/sneto/reader/internal/imgproc"
)

func srgbToLinear(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func linearToSRGB(x float64) uint8 {
	x = math.Min(1, math.Max(0, x))
	if x <= 0.0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return uint8(math.Round(255 * x))
}

// blendLinear paints c over base the way Gio does: in linear light.
func blendLinear(base, c color.NRGBA) color.NRGBA {
	a := float64(c.A) / 255
	mix := func(b, v uint8) uint8 { return linearToSRGB(srgbToLinear(b)*(1-a) + srgbToLinear(v)*a) }
	return color.NRGBA{mix(base.R, c.R), mix(base.G, c.G), mix(base.B, c.B), 255}
}

func contrast(a, b color.NRGBA) float64 {
	l := func(c color.NRGBA) float64 {
		return 0.2126*srgbToLinear(c.R) + 0.7152*srgbToLinear(c.G) + 0.0722*srgbToLinear(c.B)
	}
	la, lb := l(a), l(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// TestMarkContrast: text under a highlight of any color stays readable
// (WCAG AA, 4.5:1) in every theme, and the mark still shows on the paper.
func TestMarkContrast(t *testing.T) {
	inks := map[imgproc.Theme]color.NRGBA{
		imgproc.ThemeLight: {14, 14, 14, 255},
		imgproc.ThemeSepia: {59, 46, 30, 255},
		imgproc.ThemeDark:  {222, 226, 232, 255},
	}
	for th, ink := range inks {
		paper := th.Paper()
		for _, c := range annotColors {
			m := markColor(c, th)
			fg, bg := blendLinear(ink, m), blendLinear(paper, m)
			if r := contrast(fg, bg); r < 4.5 {
				t.Errorf("theme %d, color %v: text under the mark is %.1f:1, want 4.5:1 or more", th, c, r)
			}
			if bg == paper {
				t.Errorf("theme %d, color %v: the mark does not change the paper", th, c)
			}
		}
	}
	// the measured case from the audit: old 41% yellow on white
	old := swatch(annotColors[0])
	old.A = 105
	if got := blendLinear(color.NRGBA{14, 14, 14, 255}, old); got.R < 160 || got.R > 170 {
		t.Errorf("blendLinear does not match Gio's measured result: %v, want about (165,135,36)", got)
	}
}
