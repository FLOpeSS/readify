// Package pdf wraps the PDF engine (PDFium via go-pdfium) behind a small API,
// so the rest of the app never talks to the engine directly and the engine
// can be swapped (e.g. for MuPDF) later.
package pdf

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	pdfium_errors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/single_threaded"
)

// Size is a page size in PDF points (1/72 inch).
type Size struct{ W, H float64 }

// OutlineItem is one entry of the table of contents, flattened depth-first.
type OutlineItem struct {
	Title string
	Page  int // 0-based; -1 when the entry has no destination in this file
	Depth int

	// Num and Name split a numbered chapter ("3", "Dativo") when the
	// contents were detected from headings; empty otherwise.
	Num, Name string
}

// Crop selects a sub-rectangle of a page, in normalized coordinates (0..1,
// origin top-left). The zero value means the whole page.
type Crop struct{ X0, Y0, X1, Y1 float64 }

func (c Crop) full() bool { return c == Crop{} || c == Crop{0, 0, 1, 1} }

var (
	engineOnce sync.Once
	engine     pdfium.Pdfium
	engineErr  error
)

// instance returns the process-wide PDFium instance. PDFium is not thread
// safe; the single-threaded go-pdfium instance serializes every call.
func instance() (pdfium.Pdfium, error) {
	engineOnce.Do(func() {
		pool := single_threaded.Init(single_threaded.Config{})
		engine, engineErr = pool.GetInstance(30 * time.Second)
	})
	return engine, engineErr
}

// Document is an open PDF file. All methods are safe for concurrent use.
type Document struct {
	// mu makes each method one uninterrupted sequence of PDFium calls on
	// this document. PDFium keeps only one page of a document loaded; a
	// call that loads another page frees handles (links, …) that a
	// multi-call sequence on the first page still uses. PDFium's own lock
	// only serializes single calls, so without mu concurrent users of one
	// document (rendering, text prefetch, link prefetch, reflow analysis)
	// could use freed memory and crash later in FPDF_CloseDocument.
	mu sync.Mutex

	inst    pdfium.Pdfium
	ref     references.FPDF_DOCUMENT
	Path    string
	Title   string
	Author  string
	sizes   []Size
	outline []OutlineItem
	labels  PageLabels
}

// ErrClosed is returned by methods called after Close.
var ErrClosed = errors.New("document is closed")

// ErrPassword is returned when the file is encrypted.
var ErrPassword = errors.New("this PDF is password protected")

// Open opens a PDF and reads its page sizes, title and outline.
func Open(path string) (*Document, error) {
	inst, err := instance()
	if err != nil {
		return nil, fmt.Errorf("starting PDF engine: %w", err)
	}
	p := path
	res, err := inst.OpenDocument(&requests.OpenDocument{FilePath: &p})
	if err != nil {
		if errors.Is(err, pdfium_errors.ErrPassword) {
			return nil, ErrPassword
		}
		return nil, err
	}
	d := &Document{inst: inst, ref: res.Document, Path: path}

	cnt, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.ref})
	if err != nil {
		d.Close()
		return nil, err
	}
	if cnt.PageCount == 0 {
		d.Close()
		return nil, errors.New("the PDF has no pages")
	}
	d.sizes = make([]Size, cnt.PageCount)
	for i := range d.sizes {
		s, err := inst.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{Document: d.ref, Index: i})
		if err != nil || s.Width <= 0 || s.Height <= 0 {
			d.sizes[i] = Size{612, 792} // US Letter fallback for broken pages
			continue
		}
		d.sizes[i] = Size{s.Width, s.Height}
	}

	if m, err := inst.FPDF_GetMetaText(&requests.FPDF_GetMetaText{Document: d.ref, Tag: "Title"}); err == nil {
		d.Title = strings.TrimSpace(m.Value)
	}
	if m, err := inst.FPDF_GetMetaText(&requests.FPDF_GetMetaText{Document: d.ref, Tag: "Author"}); err == nil {
		d.Author = strings.TrimSpace(m.Value)
	}
	if bm, err := inst.GetBookmarks(&requests.GetBookmarks{Document: d.ref}); err == nil {
		d.outline = flatten(bm.Bookmarks, 0, nil)
	}
	d.labels = d.readPageLabels()
	return d, nil
}

func flatten(bms []responses.GetBookmarksBookmark, depth int, out []OutlineItem) []OutlineItem {
	for _, b := range bms {
		page := -1
		if b.DestInfo != nil {
			page = b.DestInfo.PageIndex
		} else if b.ActionInfo != nil && b.ActionInfo.DestInfo != nil {
			page = b.ActionInfo.DestInfo.PageIndex
		}
		out = append(out, OutlineItem{Title: b.Title, Page: page, Depth: depth})
		out = flatten(b.Children, depth+1, out)
	}
	return out
}

// PageCount returns the number of pages.
func (d *Document) PageCount() int { return len(d.sizes) }

// PageSize returns the size of page i in points.
func (d *Document) PageSize(i int) Size { return d.sizes[i] }

// Outline returns the flattened table of contents (may be empty).
func (d *Document) Outline() []OutlineItem { return d.outline }

// maxSide caps one rendered image (GPU texture limits and memory).
const maxSide = 8192

// Render draws page i at the given resolution (dots per inch), restricted
// to crop. The result is an opaque RGBA image with origin (0,0).
func (d *Document) Render(i int, dpi float64, crop Crop) (*image.RGBA, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inst == nil {
		return nil, ErrClosed
	}
	if i < 0 || i >= len(d.sizes) {
		return nil, fmt.Errorf("page %d out of range", i)
	}
	sz := d.sizes[i]
	if c := crop; !c.full() {
		sz = Size{sz.W * (c.X1 - c.X0), sz.H * (c.Y1 - c.Y0)}
	}
	// Keep the output inside maxSide pixels on both axes.
	if long := max(sz.W, sz.H) * dpi / 72; long > maxSide {
		dpi *= maxSide / long
	}
	req := &requests.RenderPageInDPI{
		Page:        requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}},
		DPI:         max(1, int(dpi+0.5)),
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
	}
	if !crop.full() {
		full := d.sizes[i]
		req.Crop = &requests.RenderPageCrop{
			X:      crop.X0 * full.W,
			Y:      crop.Y0 * full.H,
			Width:  (crop.X1 - crop.X0) * full.W,
			Height: (crop.Y1 - crop.Y0) * full.H,
		}
	}
	res, err := d.inst.RenderPageInDPI(req)
	if err != nil {
		return nil, err
	}
	defer res.Cleanup()
	img, ok := res.Result.RenderedImage.(*image.RGBA)
	if !ok || img == nil {
		return nil, errors.New("unexpected image format from PDF engine")
	}
	return img, nil
}

// PageText returns the plain text of page i (empty for scanned pages
// without a text layer).
func (d *Document) PageText(i int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inst == nil {
		return "", ErrClosed
	}
	if i < 0 || i >= len(d.sizes) {
		return "", fmt.Errorf("page %d out of range", i)
	}
	res, err := d.inst.GetPageText(&requests.GetPageText{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}},
	})
	if err != nil {
		return "", err
	}
	return res.Text, nil
}

// Close releases the document.
func (d *Document) Close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inst == nil {
		return
	}
	_, _ = d.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.ref})
	d.inst = nil
}
