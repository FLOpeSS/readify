package pdf

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLinkedPDF writes a two-page Letter PDF whose first page has an
// internal link (to page 2 at height 400pt) and a web link.
func writeLinkedPDF(t *testing.T) string {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots [5 0 R 6 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
		"<< /Type /Annot /Subtype /Link /Rect [72 700 272 720] /Border [0 0 0] /Dest [4 0 R /XYZ 0 400 0] >>",
		"<< /Type /Annot /Subtype /Link /Rect [72 600 272 620] /Border [0 0 0] /A << /S /URI /URI (https://example.com/x) >> >>",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	path := filepath.Join(t.TempDir(), "links.pdf")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLinks(t *testing.T) {
	d, err := Open(writeLinkedPDF(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	links, err := d.Links(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 2 {
		t.Fatalf("got %d links: %+v", len(links), links)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.002 }
	in, web := links[0], links[1]
	if !in.Internal() || in.Page != 1 || !near(in.Y, (792-400)/792.0) {
		t.Errorf("internal link = %+v, want page 2 at y=%.3f", in, (792-400)/792.0)
	}
	if !near(in.Rect.X0, 72/612.0) || !near(in.Rect.Y0, (792-720)/792.0) || !near(in.Rect.X1, 272/612.0) || !near(in.Rect.Y1, (792-700)/792.0) {
		t.Errorf("internal link rect = %+v", in.Rect)
	}
	if web.Internal() || web.URI != "https://example.com/x" {
		t.Errorf("web link = %+v", web)
	}
	if l, _ := d.Links(1); len(l) != 0 {
		t.Errorf("page 2 should have no links, got %+v", l)
	}
}
