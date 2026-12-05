package ocr

import (
	"slices"
	"strings"
	"testing"
)

// A log in the shape OCRmyPDF 16 writes with -v1: pages are worked on in
// parallel and finish out of order; "Grafting" ends each one, twice.
const sampleLog = `Start processing 3 pages concurrently
    1 page already has text! - rasterizing text and running OCR anyway
    1 Running: ['tesseract', '-l', 'por', '/tmp/x/000001_ocr.png', '/tmp/x/000001_ocr_hocr', 'hocr', 'txt']
    3 Running: ['tesseract', '-l', 'por', '/tmp/x/000003_ocr.png', '/tmp/x/000003_ocr_hocr', 'hocr', 'txt']
    3 por
    3 Emplacement update
    3 Grafting
    3 Grafting with ctm pikepdf.Matrix(1.0001, 0, 0, 1.00003, 2.84217e-14, 0)
    2 stderr = GPL Ghostscript 10.07.1 (2026-05-19)
Processing pages 2 through 2.
Page 2
    1 Grafting
    1 Grafting with ctm pikepdf.Matrix(1, 0, 0, 1, 0, 0)
    4 skipping all processing on this page
Postprocessing...
`

func TestPageLogCountsDonePages(t *testing.T) {
	var got []int
	l := &pageLog{progress: func(n int) { got = append(got, n) }}
	// Written in odd chunks, as a pipe delivers it.
	for s := sampleLog; s != ""; {
		n := min(len(s), 17)
		l.Write([]byte(s[:n]))
		s = s[n:]
	}
	if want := []int{1, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("progress calls = %v, want %v (pages 3, 1 and the skipped 4)", got, want)
	}
	if l.last != "Postprocessing..." {
		t.Errorf("last line = %q", l.last)
	}
}

func TestPageLine(t *testing.T) {
	for _, c := range []struct {
		in   string
		page int
		ok   bool
	}{
		{"   12 Grafting", 12, true},
		{"  554 skipping all processing on this page", 554, true},
		{"Page 2", 0, false},                   // Ghostscript's own output
		{"12 Grafting", 0, false},              // not indented
		{"    Running: ['gs']", 0, false},      // no page number
		{"    0 Grafting", 0, false},           // pages count from 1
		{"Start processing 3 pages", 0, false}, // not a page line
	} {
		page, _, ok := pageLine(c.in)
		if page != c.page || ok != c.ok {
			t.Errorf("pageLine(%q) = %d, %v; want %d, %v", c.in, page, ok, c.page, c.ok)
		}
	}
}

func TestPageLogKeepsLastLineForErrors(t *testing.T) {
	l := &pageLog{}
	l.Write([]byte(strings.Join([]string{"    1 por", "PriorOcrFoundError: page already has text", ""}, "\n")))
	if l.last != "PriorOcrFoundError: page already has text" {
		t.Errorf("last = %q", l.last)
	}
}
