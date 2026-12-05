package imgproc

import (
	"image"
	"image/color"
	"testing"
)

func TestThemeString(t *testing.T) {
	cases := map[Theme]string{
		ThemeLight: "Light",
		ThemeSepia: "Sepia",
		ThemeDark:  "Dark",
		ThemeNight: "Night",
	}
	for th, want := range cases {
		if got := th.String(); got != want {
			t.Errorf("Theme.String(%d) = %q, want %q", th, got, want)
		}
	}
}

func TestThemeNext(t *testing.T) {
	if got := ThemeLight.Next(); got != ThemeSepia {
		t.Errorf("Light.Next() = %v, want Sepia", got)
	}
	if got := ThemeSepia.Next(); got != ThemeDark {
		t.Errorf("Sepia.Next() = %v, want Dark", got)
	}
	if got := ThemeDark.Next(); got != ThemeNight {
		t.Errorf("Dark.Next() = %v, want Night", got)
	}
	if got := ThemeNight.Next(); got != ThemeLight {
		t.Errorf("Night.Next() = %v, want Light", got)
	}
}

func TestThemeBackgroundPaper(t *testing.T) {
	wantBg := map[Theme]color.NRGBA{
		ThemeLight: {0xE8, 0xE8, 0xE8, 0xFF},
		ThemeSepia: {0xDC, 0xD3, 0xBF, 0xFF},
		ThemeDark:  {0x10, 0x13, 0x18, 0xFF},
		ThemeNight: {0x0E, 0x0C, 0x09, 0xFF},
	}
	wantPaper := map[Theme]color.NRGBA{
		ThemeLight: {0xFF, 0xFF, 0xFF, 0xFF},
		ThemeSepia: {244, 236, 216, 0xFF},
		ThemeDark:  {27, 30, 37, 0xFF},
		ThemeNight: {20, 17, 13, 0xFF},
	}
	for th, want := range wantBg {
		if got := th.Background(); got != want {
			t.Errorf("Background(%v) = %v, want %v", th, got, want)
		}
	}
	for th, want := range wantPaper {
		if got := th.Paper(); got != want {
			t.Errorf("Paper(%v) = %v, want %v", th, got, want)
		}
	}
}

func onePixel(r, g, b uint8) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Pix[0] = r
	img.Pix[1] = g
	img.Pix[2] = b
	img.Pix[3] = 255
	return img
}

func near(t *testing.T, got, want, tol uint8) {
	t.Helper()
	if got < want-tol || got > want+tol {
		t.Errorf("got %d, want %d (±%d)", got, want, tol)
	}
}

func TestApplyThemeLightNoop(t *testing.T) {
	img := onePixel(12, 34, 56)
	ApplyTheme(img, ThemeLight)
	if img.Pix[0] != 12 || img.Pix[1] != 34 || img.Pix[2] != 56 {
		t.Errorf("Light changed pixels: %v", img.Pix[:4])
	}
}

func TestApplyThemeDark(t *testing.T) {
	img := onePixel(255, 255, 255)
	ApplyTheme(img, ThemeDark)
	near(t, img.Pix[0], 27, 2)
	near(t, img.Pix[1], 30, 2)
	near(t, img.Pix[2], 37, 2)

	img = onePixel(0, 0, 0)
	ApplyTheme(img, ThemeDark)
	near(t, img.Pix[0], 222, 2)
	near(t, img.Pix[1], 226, 2)
	near(t, img.Pix[2], 232, 2)

	// mid-grey lands halfway between the (blue-tinted) ink and paper
	img = onePixel(128, 128, 128)
	ApplyTheme(img, ThemeDark)
	near(t, img.Pix[0], 124, 2)
	near(t, img.Pix[1], 128, 2)
	near(t, img.Pix[2], 134, 2)
}

func TestApplyThemeDarkRedStaysReddish(t *testing.T) {
	img := onePixel(255, 0, 0)
	ApplyTheme(img, ThemeDark)
	if !(img.Pix[0] > img.Pix[1] && img.Pix[0] > img.Pix[2]) {
		t.Errorf("red not reddish after Dark: %v", img.Pix[:3])
	}
}

func TestApplyThemeSepia(t *testing.T) {
	img := onePixel(255, 255, 255)
	ApplyTheme(img, ThemeSepia)
	near(t, img.Pix[0], 244, 2)
	near(t, img.Pix[1], 236, 2)
	near(t, img.Pix[2], 216, 2)

	img = onePixel(0, 0, 0)
	ApplyTheme(img, ThemeSepia)
	near(t, img.Pix[0], 59, 2)
	near(t, img.Pix[1], 46, 2)
	near(t, img.Pix[2], 30, 2)

	img = onePixel(255, 0, 0)
	ApplyTheme(img, ThemeSepia)
	if !(img.Pix[0] > img.Pix[1] && img.Pix[0] > img.Pix[2]) {
		t.Errorf("red not reddish after Sepia: %v", img.Pix[:3])
	}
}

func fill(img *image.RGBA, c color.NRGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = c.R
		img.Pix[i+1] = c.G
		img.Pix[i+2] = c.B
		img.Pix[i+3] = c.A
	}
}

func drawPixel(img *image.RGBA, x, y int, c color.NRGBA) {
	o := img.PixOffset(x, y)
	img.Pix[o] = c.R
	img.Pix[o+1] = c.G
	img.Pix[o+2] = c.B
	img.Pix[o+3] = c.A
}

func TestContentBounds(t *testing.T) {
	w, h := 200, 100
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, color.NRGBA{255, 255, 255, 255})

	// Text block: rows 20..60, cols 30..120.
	ink := color.NRGBA{0, 0, 0, 255}
	for y := 20; y <= 60; y++ {
		for x := 30; x <= 120; x++ {
			drawPixel(img, x, y, ink)
		}
	}
	// Isolated single-pixel specks that must be ignored.
	drawPixel(img, 5, 5, ink)
	drawPixel(img, 195, 95, ink)
	drawPixel(img, 100, 2, ink)

	got := ContentBounds(img, 40)
	want := NormRect{
		X0: 30.0 / 200.0,
		Y0: 20.0 / 100.0,
		X1: 121.0 / 200.0,
		Y1: 61.0 / 100.0,
	}
	if abs(got.X0-want.X0) > 1e-9 || abs(got.Y0-want.Y0) > 1e-9 ||
		abs(got.X1-want.X1) > 1e-9 || abs(got.Y1-want.Y1) > 1e-9 {
		t.Errorf("ContentBounds = %+v, want %+v", got, want)
	}
}

func TestContentBoundsBlank(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	fill(img, color.NRGBA{255, 255, 255, 255})
	if got := ContentBounds(img, 40); !got.Empty() {
		t.Errorf("blank page ContentBounds = %+v, want empty", got)
	}
}

func TestCropRegionEmptyInput(t *testing.T) {
	if got := CropRegion(nil, 0.02); got != FullPage {
		t.Errorf("CropRegion(nil) = %+v, want FullPage", got)
	}
	empty := []NormRect{{X0: 1, Y0: 1, X1: 0, Y1: 0}}
	if got := CropRegion(empty, 0.02); got != FullPage {
		t.Errorf("CropRegion(all empty) = %+v, want FullPage", got)
	}
}

func TestCropRegionOutliers(t *testing.T) {
	var boxes []NormRect
	for i := 0; i < 19; i++ {
		boxes = append(boxes, NormRect{X0: 0.10, Y0: 0.05, X1: 0.90, Y1: 0.95})
	}
	// One full-bleed outlier.
	boxes = append(boxes, NormRect{X0: 0, Y0: 0, X1: 1, Y1: 1})

	got := CropRegion(boxes, 0.02)
	want := NormRect{X0: 0.08, Y0: 0.03, X1: 0.92, Y1: 0.97}
	if abs(got.X0-want.X0) > 1e-9 || abs(got.Y0-want.Y0) > 1e-9 ||
		abs(got.X1-want.X1) > 1e-9 || abs(got.Y1-want.Y1) > 1e-9 {
		t.Errorf("CropRegion = %+v, want %+v", got, want)
	}
}

func TestCropRegionSafety(t *testing.T) {
	// A tiny region must fall back to FullPage.
	boxes := []NormRect{{X0: 0.49, Y0: 0.49, X1: 0.5, Y1: 0.5}}
	if got := CropRegion(boxes, 0); got != FullPage {
		t.Errorf("tiny region CropRegion = %+v, want FullPage", got)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func BenchmarkApplyTheme(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1600, 2200))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = uint8(i % 256)
		img.Pix[i+1] = uint8((i / 2) % 256)
		img.Pix[i+2] = uint8((i / 3) % 256)
		img.Pix[i+3] = 255
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ApplyTheme(img, ThemeDark)
	}
}

// TestTint: the theme's paper becomes the tint, its ink stays, and on a
// white page the result is a multiply blend.
func TestTint(t *testing.T) {
	tint := color.NRGBA{250, 220, 130, 255}
	for _, th := range []Theme{ThemeLight, ThemeSepia, ThemeDark} {
		img := image.NewRGBA(image.Rect(0, 0, 3, 1))
		for x, c := range []color.NRGBA{th.Paper(), th.Ink(), {128, 128, 128, 255}} {
			img.SetRGBA(x, 0, color.RGBA(c))
		}
		Tint(img, th, tint)
		if got := img.RGBAAt(0, 0); got != color.RGBA(tint) {
			t.Errorf("%v: paper became %v, want the tint %v", th, got, tint)
		}
		if got := img.RGBAAt(1, 0); got != color.RGBA(th.Ink()) {
			t.Errorf("%v: ink became %v, want it unchanged", th, got)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{128, 128, 128, 255})
	Tint(img, ThemeLight, tint)
	if got := img.RGBAAt(0, 0); got != (color.RGBA{125, 110, 65, 255}) {
		t.Errorf("grey under a light highlight = %v, want the multiply (125,110,65)", got)
	}
}
