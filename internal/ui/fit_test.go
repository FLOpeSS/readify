package ui

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

// writeTestPDF writes a PDF with blank pages of the given sizes (points).
func writeTestPDF(t *testing.T, sizes [][2]float64) string {
	t.Helper()
	var b bytes.Buffer
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), s)
	}
	b.WriteString("%PDF-1.4\n")
	kids := ""
	for i := range sizes {
		kids += fmt.Sprintf("%d 0 R ", 3+i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, len(sizes)))
	for _, s := range sizes {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %g %g] >>", s[0], s[1]))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	path := filepath.Join(t.TempDir(), "sizes.pdf")
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestFitWidthIgnoresOversizedPages: a scanned book whose answer key is
// in landscape spreads at the back must not be shown at half size. Fit
// width fits the typical page; the wide pages are shrunk to fit.
func TestFitWidthIgnoresOversizedPages(t *testing.T) {
	path := writeTestPDF(t, [][2]float64{{380, 595}, {380, 595}, {380, 595}, {842, 595}})
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := render.New(doc, render.Style{}, func() {})
	v := NewViewer(doc, r)
	defer func() { r.Close(); v.Close(); doc.Close() }()
	h := &harness{t: t, v: v}
	h.frame()

	avail := float64(v.viewSize.X) - 2*v.gap // 900 - 2*16
	for i := 0; i < 3; i++ {
		if math.Abs(v.widths[i]-avail) > 1 {
			t.Errorf("portrait page %d is %.0f px wide, want the window width %.0f", i, v.widths[i], avail)
		}
		if got := v.pageRect(i).Min.X; got != int(v.gap) {
			t.Errorf("portrait page %d starts at x=%d, want %d", i, got, int(v.gap))
		}
	}
	if v.widths[3] > avail+1 {
		t.Errorf("landscape page is %.0f px wide, wider than the window (%.0f)", v.widths[3], avail)
	}
	if math.Abs(v.widths[3]-avail) > 1 {
		t.Errorf("landscape page is %.0f px wide, want it fitted to %.0f", v.widths[3], avail)
	}
	if v.pageDPI(3) >= v.pageDPI(0) {
		t.Errorf("the shrunk landscape page renders at %d dpi, want less than the portrait pages' %d", v.pageDPI(3), v.pageDPI(0))
	}
	if v.contentW > float64(v.viewSize.X)+1 {
		t.Errorf("content is %.0f px wide in a %d px window: fit width should not need panning", v.contentW, v.viewSize.X)
	}
}
