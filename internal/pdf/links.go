package pdf

import (
	"math"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
)

// Link is a clickable area on a page.
type Link struct {
	Rect Rect    // normalized page coordinates
	Page int     // destination page for internal links, -1 otherwise
	Y    float64 // destination height on that page (normalized, 0 = top), -1 when unknown
	URI  string  // target of external links
}

// Internal reports whether the link points into this document.
func (l Link) Internal() bool { return l.Page >= 0 }

// Links returns the links of page i. Broken links are skipped.
func (d *Document) Links(i int) ([]Link, error) {
	if i < 0 || i >= len(d.sizes) {
		return nil, nil
	}
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}
	toNorm, err := d.pageTransform(i)
	if err != nil {
		return nil, err
	}
	var out []Link
	pos := 0
	for n := 0; n < 10000; n++ { // hard bound against malformed files
		res, err := d.inst.FPDFLink_Enumerate(&requests.FPDFLink_Enumerate{Page: page, StartPos: pos})
		if err != nil || res.Link == nil {
			break
		}
		if l, ok := d.link(*res.Link, toNorm); ok {
			out = append(out, l)
		}
		if res.NextStartPos == nil || *res.NextStartPos <= pos {
			break
		}
		pos = *res.NextStartPos
	}
	return out, nil
}

func (d *Document) link(ref references.FPDF_LINK, toNorm func(x, y float64) (float64, float64)) (Link, bool) {
	r, err := d.inst.FPDFLink_GetAnnotRect(&requests.FPDFLink_GetAnnotRect{Link: ref})
	if err != nil || r.Rect == nil {
		return Link{}, false
	}
	x0, y0 := toNorm(float64(r.Rect.Left), float64(r.Rect.Top))
	x1, y1 := toNorm(float64(r.Rect.Right), float64(r.Rect.Bottom))
	l := Link{
		Rect: Rect{math.Min(x0, x1), math.Min(y0, y1), math.Max(x0, x1), math.Max(y0, y1)},
		Page: -1, Y: -1,
	}
	if l.Rect.Empty() {
		return Link{}, false
	}

	var dest *references.FPDF_DEST
	if res, err := d.inst.FPDFLink_GetDest(&requests.FPDFLink_GetDest{Document: d.ref, Link: ref}); err == nil {
		dest = res.Dest
	}
	if dest == nil {
		act, err := d.inst.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: ref})
		if err != nil || act.Action == nil {
			return Link{}, false
		}
		typ, err := d.inst.FPDFAction_GetType(&requests.FPDFAction_GetType{Action: *act.Action})
		if err != nil {
			return Link{}, false
		}
		switch typ.Type {
		case enums.FPDF_ACTION_ACTION_GOTO:
			if res, err := d.inst.FPDFAction_GetDest(&requests.FPDFAction_GetDest{Document: d.ref, Action: *act.Action}); err == nil {
				dest = res.Dest
			}
		case enums.FPDF_ACTION_ACTION_URI:
			res, err := d.inst.FPDFAction_GetURIPath(&requests.FPDFAction_GetURIPath{Document: d.ref, Action: *act.Action})
			if err != nil || res.URIPath == nil || *res.URIPath == "" {
				return Link{}, false
			}
			l.URI = *res.URIPath
			return l, true
		default:
			return Link{}, false
		}
	}
	if dest == nil {
		return Link{}, false
	}
	idx, err := d.inst.FPDFDest_GetDestPageIndex(&requests.FPDFDest_GetDestPageIndex{Document: d.ref, Dest: *dest})
	if err != nil || idx.Index < 0 || idx.Index >= len(d.sizes) {
		return Link{}, false
	}
	l.Page = idx.Index
	if loc, err := d.inst.FPDFDest_GetLocationInPage(&requests.FPDFDest_GetLocationInPage{Dest: *dest}); err == nil && loc.Y != nil {
		if t, err := d.pageTransform(l.Page); err == nil {
			x := 0.0
			if loc.X != nil {
				x = float64(*loc.X)
			}
			_, ny := t(x, float64(*loc.Y))
			if ny >= 0 && ny <= 1 {
				l.Y = ny
			}
		}
	}
	return l, true
}
