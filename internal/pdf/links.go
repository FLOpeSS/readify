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
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inst == nil {
		return nil, ErrClosed
	}
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}
	toNorm, err := d.pageTransform(i)
	if err != nil {
		return nil, err
	}
	// Phase 1: everything that needs this page's link handles. Nothing in
	// here may load another page (that would free the handles).
	var out []Link
	var dests []destLoc
	pos := 0
	for n := 0; n < 10000; n++ { // hard bound against malformed files
		res, err := d.inst.FPDFLink_Enumerate(&requests.FPDFLink_Enumerate{Page: page, StartPos: pos})
		if err != nil || res.Link == nil {
			break
		}
		if l, loc, ok := d.link(*res.Link, toNorm); ok {
			out = append(out, l)
			dests = append(dests, loc)
		}
		if res.NextStartPos == nil || *res.NextStartPos <= pos {
			break
		}
		pos = *res.NextStartPos
	}
	// Phase 2: convert destination heights, which loads the target pages.
	for k := range out {
		loc := dests[k]
		if out[k].Page < 0 || !loc.ok {
			continue
		}
		if t, err := d.pageTransform(out[k].Page); err == nil {
			if _, ny := t(loc.x, loc.y); ny >= 0 && ny <= 1 {
				out[k].Y = ny
			}
		}
	}
	return out, nil
}

// destLoc is a link destination in the target page's coordinates.
type destLoc struct {
	x, y float64
	ok   bool
}

// link reads one link. It only uses the current page's handles; the
// destination height is returned in page space for the caller to convert.
func (d *Document) link(ref references.FPDF_LINK, toNorm func(x, y float64) (float64, float64)) (Link, destLoc, bool) {
	r, err := d.inst.FPDFLink_GetAnnotRect(&requests.FPDFLink_GetAnnotRect{Link: ref})
	if err != nil || r.Rect == nil {
		return Link{}, destLoc{}, false
	}
	x0, y0 := toNorm(float64(r.Rect.Left), float64(r.Rect.Top))
	x1, y1 := toNorm(float64(r.Rect.Right), float64(r.Rect.Bottom))
	l := Link{
		Rect: Rect{math.Min(x0, x1), math.Min(y0, y1), math.Max(x0, x1), math.Max(y0, y1)},
		Page: -1, Y: -1,
	}
	if l.Rect.Empty() {
		return Link{}, destLoc{}, false
	}

	var dest *references.FPDF_DEST
	if res, err := d.inst.FPDFLink_GetDest(&requests.FPDFLink_GetDest{Document: d.ref, Link: ref}); err == nil {
		dest = res.Dest
	}
	if dest == nil {
		act, err := d.inst.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: ref})
		if err != nil || act.Action == nil {
			return Link{}, destLoc{}, false
		}
		typ, err := d.inst.FPDFAction_GetType(&requests.FPDFAction_GetType{Action: *act.Action})
		if err != nil {
			return Link{}, destLoc{}, false
		}
		switch typ.Type {
		case enums.FPDF_ACTION_ACTION_GOTO:
			if res, err := d.inst.FPDFAction_GetDest(&requests.FPDFAction_GetDest{Document: d.ref, Action: *act.Action}); err == nil {
				dest = res.Dest
			}
		case enums.FPDF_ACTION_ACTION_URI:
			res, err := d.inst.FPDFAction_GetURIPath(&requests.FPDFAction_GetURIPath{Document: d.ref, Action: *act.Action})
			if err != nil || res.URIPath == nil || *res.URIPath == "" {
				return Link{}, destLoc{}, false
			}
			l.URI = *res.URIPath
			return l, destLoc{}, true
		default:
			return Link{}, destLoc{}, false
		}
	}
	if dest == nil {
		return Link{}, destLoc{}, false
	}
	idx, err := d.inst.FPDFDest_GetDestPageIndex(&requests.FPDFDest_GetDestPageIndex{Document: d.ref, Dest: *dest})
	if err != nil || idx.Index < 0 || idx.Index >= len(d.sizes) {
		return Link{}, destLoc{}, false
	}
	l.Page = idx.Index
	var dl destLoc
	if loc, err := d.inst.FPDFDest_GetLocationInPage(&requests.FPDFDest_GetLocationInPage{Dest: *dest}); err == nil && loc.Y != nil {
		dl = destLoc{y: float64(*loc.Y), ok: true}
		if loc.X != nil {
			dl.x = float64(*loc.X)
		}
	}
	return l, dl, true
}
