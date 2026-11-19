// Package render turns PDF pages into GPU-ready images in the background.
//
// The UI tells the Renderer which pages it wants every frame (most important
// first). A worker goroutine renders missing pages, applies the color theme,
// and keeps results in a memory-bounded LRU cache. While a page at the exact
// resolution is not ready, Best returns the closest cached resolution so the
// UI can show a scaled preview instead of a blank page.
package render

import (
	"image"
	"log"
	"math"
	"sync"

	"gioui.org/op/paint"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/pdf"
)

// Key identifies one rendered image.
type Key struct {
	Page int
	DPI  int
}

// Entry is a rendered page.
type Entry struct {
	Key
	Op   paint.ImageOp
	Size image.Point

	bytes   int
	lastUse uint64
}

// Style is everything besides page and resolution that changes the pixels.
type Style struct {
	Theme imgproc.Theme
	Crop  bool
	Crops [2]pdf.Crop // crop for even (0) and odd (1) page indexes
}

// PageCrop returns the crop applied to page i under this style.
func (s Style) PageCrop(i int) pdf.Crop {
	if !s.Crop {
		return pdf.Crop{}
	}
	return s.Crops[i%2]
}

// Renderer renders pages of one document. Create with New, stop with Close.
type Renderer struct {
	doc     *pdf.Document
	onReady func()

	mu     sync.Mutex
	cond   *sync.Cond
	style  Style
	gen    uint64
	wanted []Key
	cache  map[int]map[int]*Entry // page -> dpi -> entry
	failed map[Key]bool
	bytes  int
	budget int
	tick   uint64
	closed bool
	done   sync.WaitGroup
}

// New starts a renderer. onReady is called (from the worker goroutine)
// whenever a new page image is available; use it to invalidate the window.
func New(doc *pdf.Document, style Style, onReady func()) *Renderer {
	r := &Renderer{
		doc:     doc,
		onReady: onReady,
		style:   style,
		cache:   map[int]map[int]*Entry{},
		failed:  map[Key]bool{},
		budget:  384 << 20,
	}
	r.cond = sync.NewCond(&r.mu)
	r.done.Add(1)
	go r.worker()
	return r
}

// Style returns the current style.
func (r *Renderer) Style() Style {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.style
}

// SetStyle changes theme/crop. Cached pages are dropped when it differs.
func (r *Renderer) SetStyle(s Style) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s == r.style {
		return
	}
	r.style = s
	r.gen++
	r.cache = map[int]map[int]*Entry{}
	r.failed = map[Key]bool{}
	r.bytes = 0
	r.cond.Signal()
}

// Want replaces the list of pages the UI needs, most important first.
func (r *Renderer) Want(keys []Key) {
	r.mu.Lock()
	r.wanted = append(r.wanted[:0], keys...)
	r.mu.Unlock()
	r.cond.Signal()
}

// Best returns the cached image for page at dpi, or the cached image with
// the closest resolution. exact reports whether the resolution matched.
func (r *Renderer) Best(page, dpi int) (e *Entry, exact bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.cache[page]
	if len(m) == 0 {
		return nil, false
	}
	r.tick++
	if e := m[dpi]; e != nil {
		e.lastUse = r.tick
		return e, true
	}
	var best *Entry
	bestD := math.Inf(1)
	for d, c := range m {
		// Prefer sharper images: penalize lower resolutions a bit more.
		diff := float64(d - dpi)
		if diff < 0 {
			diff = -diff * 1.5
		}
		if diff < bestD {
			best, bestD = c, diff
		}
	}
	best.lastUse = r.tick
	return best, false
}

// Close stops the worker and waits until it no longer touches the
// document (a render in progress finishes first), so the document can be
// closed safely afterwards. Pending renders are discarded.
func (r *Renderer) Close() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.cond.Broadcast()
	r.done.Wait()
}

func (r *Renderer) next() (Key, Style, uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		if r.closed {
			return Key{}, Style{}, 0, false
		}
		for _, k := range r.wanted {
			if r.cache[k.Page][k.DPI] == nil && !r.failed[k] {
				return k, r.style, r.gen, true
			}
		}
		r.cond.Wait()
	}
}

func (r *Renderer) worker() {
	defer r.done.Done()
	for {
		k, style, gen, ok := r.next()
		if !ok {
			return
		}
		img, err := r.doc.Render(k.Page, float64(k.DPI), style.PageCrop(k.Page))
		if err == nil {
			imgproc.ApplyTheme(img, style.Theme)
		}

		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return
		}
		if gen != r.gen {
			r.mu.Unlock()
			continue
		}
		if err != nil {
			log.Printf("render page %d: %v", k.Page+1, err)
			if len(r.failed) > 1000 { // e.g. a broken page tried at many zoom levels
				r.failed = map[Key]bool{}
			}
			r.failed[k] = true
			r.mu.Unlock()
			continue
		}
		r.tick++
		e := &Entry{
			Key:     k,
			Op:      paint.NewImageOp(img),
			Size:    img.Bounds().Size(),
			bytes:   len(img.Pix),
			lastUse: r.tick,
		}
		if r.cache[k.Page] == nil {
			r.cache[k.Page] = map[int]*Entry{}
		}
		r.cache[k.Page][k.DPI] = e
		r.bytes += e.bytes
		r.evictLocked()
		r.mu.Unlock()
		r.onReady()
	}
}

// evictLocked drops least recently used images until under budget,
// never dropping images the UI currently wants.
func (r *Renderer) evictLocked() {
	if r.bytes <= r.budget {
		return
	}
	keep := make(map[Key]bool, len(r.wanted))
	for _, k := range r.wanted {
		keep[k] = true
	}
	for r.bytes > r.budget {
		var victim *Entry
		for _, m := range r.cache {
			for _, e := range m {
				if keep[e.Key] {
					continue
				}
				if victim == nil || e.lastUse < victim.lastUse {
					victim = e
				}
			}
		}
		if victim == nil {
			return
		}
		delete(r.cache[victim.Page], victim.DPI)
		if len(r.cache[victim.Page]) == 0 {
			delete(r.cache, victim.Page)
		}
		r.bytes -= victim.bytes
	}
}

// AnalyzeMargins samples pages at low resolution and returns crop regions
// for even and odd page indexes (books mirror their margins). It is slow-ish
// (tens of renders) and meant to run in a goroutine.
func AnalyzeMargins(doc *pdf.Document) [2]pdf.Crop {
	n := doc.PageCount()
	start := 0
	if n > 12 {
		start = 2 // skip cover pages
	}
	const samplesPerSide = 20
	var boxes [2][]imgproc.NormRect
	step := max(1, (n-start)/(samplesPerSide*2))
	for i := start; i < n; i += step {
		img, err := doc.Render(i, 36, pdf.Crop{})
		if err != nil {
			continue
		}
		boxes[i%2] = append(boxes[i%2], imgproc.ContentBounds(img, 40))
	}
	var out [2]pdf.Crop
	for side := range out {
		b := boxes[side]
		if len(b) == 0 { // single-page docs: use the other side's samples
			b = boxes[1-side]
		}
		c := imgproc.CropRegion(b, 0.02)
		out[side] = pdf.Crop{X0: c.X0, Y0: c.Y0, X1: c.X1, Y1: c.Y1}
	}
	return out
}
