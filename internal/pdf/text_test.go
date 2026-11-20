package pdf

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestPageTextReal(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	start := time.Now()
	total := 0
	for i := 0; i < d.PageCount(); i++ {
		s, err := d.PageText(i)
		if err != nil {
			t.Fatal(err)
		}
		total += len(s)
	}
	t.Logf("extracted %d bytes from %d pages in %v (author %q)", total, d.PageCount(), time.Since(start), d.Author)
	s, _ := d.PageText(min(10, d.PageCount()-1))
	t.Logf("sample: %.200q", s)
}

// TestTextLayoutReal checks that character boxes line up with the rendered
// page: most visible characters must have ink inside their box.
func TestTextLayoutReal(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	page := min(10, d.PageCount()-1)
	start := time.Now()
	l, err := d.TextLayout(page)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("layout of page %d: %d chars in %v", page+1, len(l.Chars), time.Since(start))

	img, err := d.Render(page, 150, Crop{})
	if err != nil {
		t.Fatal(err)
	}
	W, H := img.Bounds().Dx(), img.Bounds().Dy()
	checked, inked := 0, 0
	for k := range l.Chars {
		if !l.visible(k) {
			continue
		}
		b := l.Chars[k].Box
		if b.X0 < 0 || b.Y0 < 0 || b.X1 > 1 || b.Y1 > 1 {
			t.Fatalf("char %d %q box outside page: %+v", k, l.Chars[k].R, b)
		}
		checked++
		found := false
		for y := int(b.Y0 * float64(H)); y < int(b.Y1*float64(H)) && !found; y++ {
			for x := int(b.X0 * float64(W)); x < int(b.X1*float64(W)); x++ {
				o := img.PixOffset(x, y)
				// any ink, including light gray text
				if int(img.Pix[o])+int(img.Pix[o+1])+int(img.Pix[o+2]) < 3*215 {
					found = true
					break
				}
			}
		}
		if found {
			inked++
		} else if testing.Verbose() {
			t.Logf("no ink in box of char %d %q (U+%04X) %+v", k, l.Chars[k].R, l.Chars[k].R, b)
		}
	}
	t.Logf("%d of %d visible chars have ink inside their box", inked, checked)
	if checked == 0 || float64(inked) < 0.95*float64(checked) {
		t.Errorf("boxes do not line up with the rendered page (%d/%d)", inked, checked)
	}

	// The hyphenated word "entra-nhas" must copy as one word.
	full := l.Text(0, len(l.Chars))
	if !strings.Contains(full, "entranhas") {
		t.Skip("the rest of this test needs the Brás Cubas PDF used in development")
	}
	if k, _, ok := l.HitTest((l.Chars[100].Box.X0+l.Chars[100].Box.X1)/2, (l.Chars[100].Box.Y0+l.Chars[100].Box.Y1)/2); !ok || k != 100 {
		t.Errorf("hit test at char 100 returned %d %v", k, ok)
	}
	s, e := l.WordAt(runeIndex(runesOf(l), []rune("entra")))
	t.Logf("WordAt(entra…) = %q, rects %d", l.Text(s, e), len(l.Rects(s, e)))
	if got := l.Text(s, e); got != "entranhas" {
		t.Errorf("WordAt across the line break = %q, want entranhas", got)
	}
}

func runesOf(l *TextLayout) []rune {
	r := make([]rune, len(l.Chars))
	for i, c := range l.Chars {
		r[i] = c.R
	}
	return r
}

func runeIndex(hay, needle []rune) int {
	for i := 0; i+len(needle) <= len(hay); i++ {
		if string(hay[i:i+len(needle)]) == string(needle) {
			return i
		}
	}
	return -1
}

func TestRotatedChars(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	l, err := d.TextLayout(min(10, d.PageCount()-1))
	if err != nil {
		t.Fatal(err)
	}
	var rotated []rune
	for _, c := range l.Chars {
		if c.Rotated {
			rotated = append(rotated, c.R)
		}
	}
	t.Logf("%d of %d chars rotated: %q", len(rotated), len(l.Chars), string(rotated))
}

// TestLayoutJoinsSurrogates checks that emoji and other characters outside
// the BMP come out whole, never as a pair of U+FFFD.
func TestLayoutJoinsSurrogates(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	wide := 0
	for i := 0; i < d.PageCount(); i++ {
		l, err := d.TextLayout(i)
		if err != nil {
			t.Fatal(err)
		}
		for k, c := range l.Chars {
			if c.R > 0xFFFF {
				wide++
			}
			if k > 0 && c.R == '�' && l.Chars[k-1].R == '�' {
				t.Fatalf("page %d char %d: a split surrogate pair", i+1, k)
			}
		}
		if s := l.Text(0, len(l.Chars)); strings.ContainsRune(s, 0) {
			t.Fatalf("page %d: text contains a NUL placeholder", i+1)
		}
	}
	t.Logf("%d characters outside the BMP", wide)
}
