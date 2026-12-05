package pdf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLabeledPDF writes a PDF of n blank pages whose catalog has
// /PageLabels << /Nums [nums] >> (no labels when nums is "").
func writeLabeledPDF(t *testing.T, n int, nums string) string {
	t.Helper()
	labels := ""
	if nums != "" {
		labels = " /PageLabels << /Nums [" + nums + "] >>"
	}
	kids := make([]string, n)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R" + labels + " >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n),
	}
	for range n {
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] >>")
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
	path := filepath.Join(t.TempDir(), "labels.pdf")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestPageLabels reads a book whose front matter is numbered i–iii, its
// body 1–3 and an appendix A-1, A-2.
func TestPageLabels(t *testing.T) {
	d, err := Open(writeLabeledPDF(t, 8, "0 << /S /r >> 3 << /S /D >> 6 << /S /D /P (A-) >>"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	want := []string{"i", "ii", "iii", "1", "2", "3", "A-1", "A-2"}
	l := d.PageLabels()
	for i, w := range want {
		if got := l.Name(i); got != w {
			t.Errorf("page %d label = %q, want %q", i, got, w)
		}
	}
	if !l.Differs(3) || l.Differs(-1) {
		t.Error("Differs is wrong")
	}
}

func TestNoPageLabels(t *testing.T) {
	for _, nums := range []string{"", "0 << /S /D >>"} { // none, or just 1, 2, 3
		d, err := Open(writeLabeledPDF(t, 3, nums))
		if err != nil {
			t.Fatal(err)
		}
		if l := d.PageLabels(); l != nil {
			t.Errorf("nums %q: labels = %q, want none", nums, l)
		}
		if got := d.PageLabels().Name(1); got != "2" {
			t.Errorf("unlabeled page 1 = %q, want 2", got)
		}
		d.Close()
	}
}

func TestPageLabelsFind(t *testing.T) {
	l := NewPageLabels([]string{"i", "ii", "", "1", "2", "3", "4", "5", "A-1"})
	for _, c := range []struct {
		in   string
		page int
		ok   bool
	}{
		{"ii", 1, true},
		{"II", 1, true},    // case aside
		{" A-1 ", 8, true}, // spaces aside
		{"3", 5, true},     // the printed 3, not the file's third page
		{"9", 8, true},     // no page prints 9: the file's ninth
		{"10", 0, false},   // past the end
		{"0", 0, false},
		{"xii", 0, false},
		{"", 0, false},
	} {
		p, ok := l.Find(c.in, len(l))
		if p != c.page || ok != c.ok {
			t.Errorf("Find(%q) = %d, %v; want %d, %v", c.in, p, ok, c.page, c.ok)
		}
	}
	if got := l.Name(2); got != "3" {
		t.Errorf("a page without a label is named %q, want its place, 3", got)
	}
	var none PageLabels
	if p, ok := none.Find("12", 20); !ok || p != 11 {
		t.Errorf("without labels Find(12) = %d, %v; want 11", p, ok)
	}
	if NewPageLabels([]string{"1", "2", ""}) != nil {
		t.Error("labels equal to the page places are kept")
	}
}
