package pdf

import (
	"strconv"
	"strings"

	"github.com/klippa-app/go-pdfium/requests"
)

// PageLabels are the page numbers a book prints (its /PageLabels): "xii"
// for a preface, "41" for the 42nd page of the file. nil means the book
// has none, or they are just 1, 2, 3…
type PageLabels []string

// NewPageLabels keeps raw labels (one per page, "" where a page has none)
// only when some page's label differs from its place in the file.
func NewPageLabels(raw []string) PageLabels {
	for i, s := range raw {
		if s = strings.TrimSpace(s); s != "" && s != strconv.Itoa(i+1) {
			l := make(PageLabels, len(raw))
			for j := range raw {
				l[j] = strings.TrimSpace(raw[j])
			}
			return l
		}
	}
	return nil
}

// Name is the number printed on page i (0-based), or i+1 when the book
// prints none.
func (l PageLabels) Name(i int) string {
	if i >= 0 && i < len(l) && l[i] != "" {
		return l[i]
	}
	return strconv.Itoa(i + 1)
}

// Differs reports whether page i is printed with another number than its
// place in the file.
func (l PageLabels) Differs(i int) bool { return l.Name(i) != strconv.Itoa(i+1) }

// Find returns the page (0-based) a reader means by s, out of n pages: a
// printed number first ("xii", "41"), case aside; otherwise the page's
// place in the file ("42").
func (l PageLabels) Find(s string, n int) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for i, lab := range l {
		if lab != "" && strings.EqualFold(lab, s) {
			return i, true
		}
	}
	if k, err := strconv.Atoi(s); err == nil && k >= 1 && k <= n {
		return k - 1, true
	}
	return 0, false
}

// readPageLabels reads every page's label. A book without /PageLabels
// has no label on its first page (the spec requires one there).
func (d *Document) readPageLabels() PageLabels {
	label := func(i int) (string, bool) {
		r, err := d.inst.FPDF_GetPageLabel(&requests.FPDF_GetPageLabel{Document: d.ref, Page: i})
		if err != nil {
			return "", false
		}
		return strings.TrimRight(r.Label, "\x00"), true
	}
	first, ok := label(0)
	if !ok {
		return nil
	}
	raw := make([]string, len(d.sizes))
	raw[0] = first
	for i := 1; i < len(raw); i++ {
		raw[i], _ = label(i)
	}
	return NewPageLabels(raw)
}

// PageLabels returns the book's printed page numbers (nil when none).
func (d *Document) PageLabels() PageLabels { return d.labels }
