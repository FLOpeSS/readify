package pdf

import (
	"fmt"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
)

// ImageCover returns the fraction of page i covered by its largest image
// (0..1). A scanned page is one picture of the whole page; when such a
// page also has text, that text was laid over it by OCR (by a scanner or
// later), not typeset.
func (d *Document) ImageCover(i int) (float64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inst == nil {
		return 0, ErrClosed
	}
	if i < 0 || i >= len(d.sizes) {
		return 0, fmt.Errorf("page %d out of range", i)
	}
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}
	cnt, err := d.inst.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page})
	if err != nil {
		return 0, err
	}
	area := d.sizes[i].W * d.sizes[i].H
	best := 0.0
	// OCR layers often make each word its own object, with the picture
	// last: look at them all (type checks are cheap).
	for k := 0; k < min(cnt.Count, 20000); k++ {
		obj, err := d.inst.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: page, Index: k})
		if err != nil {
			continue
		}
		// Merged or re-saved PDFs often wrap each scanned page in a form
		// object; the form then stands for the picture it holds.
		if !d.holdsImage(obj.PageObject, 0) {
			continue
		}
		b, err := d.inst.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: obj.PageObject})
		if err != nil {
			continue
		}
		w := float64(min(b.Right, float32(d.sizes[i].W)) - max(b.Left, 0))
		h := float64(min(b.Top, float32(d.sizes[i].H)) - max(b.Bottom, 0))
		if w > 0 && h > 0 && area > 0 {
			best = max(best, w*h/area)
		}
	}
	return min(best, 1), nil
}

// holdsImage reports whether obj is an image or a form containing one
// (call with d.mu held).
func (d *Document) holdsImage(obj references.FPDF_PAGEOBJECT, depth int) bool {
	t, err := d.inst.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: obj})
	if err != nil {
		return false
	}
	switch t.Type {
	case enums.FPDF_PAGEOBJ_IMAGE:
		return true
	case enums.FPDF_PAGEOBJ_FORM:
		if depth >= 3 {
			return false
		}
		n, err := d.inst.FPDFFormObj_CountObjects(&requests.FPDFFormObj_CountObjects{PageObject: obj})
		if err != nil {
			return false
		}
		for k := 0; k < min(n.Count, 50); k++ {
			child, err := d.inst.FPDFFormObj_GetObject(&requests.FPDFFormObj_GetObject{PageObject: obj, Index: uint64(k)})
			if err == nil && d.holdsImage(child.PageObject, depth+1) {
				return true
			}
		}
	}
	return false
}
