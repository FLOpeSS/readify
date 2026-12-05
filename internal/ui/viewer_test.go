package ui

import (
	"image"
	"image/color"
	"os"
	"reflect"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

// harness drives a Viewer through Gio's input router without a window.
type harness struct {
	t      *testing.T
	v      *Viewer
	router input.Router
	ops    op.Ops
	now    time.Time
}

func (h *harness) frame() {
	h.ops.Reset()
	gtx := layout.Context{
		Ops:         &h.ops,
		Constraints: layout.Exact(image.Pt(900, 1000)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Source:      h.router.Source(),
		Now:         h.now,
	}
	h.v.Layout(gtx, color.NRGBA{A: 255}, color.NRGBA{255, 255, 255, 255}, color.NRGBA{0, 0, 255, 255})
	h.router.Frame(&h.ops)
}

func (h *harness) pointer(kind pointer.Kind, p f32.Point) {
	h.now = h.now.Add(30 * time.Millisecond)
	if kind == pointer.Drag {
		kind = pointer.Move // the router turns moves with a pressed button into drags
	}
	h.router.Queue(pointer.Event{Kind: kind, Position: p, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Time: time.Duration(h.now.UnixNano())})
	h.frame()
}

// screenPos returns the viewer position of the middle of char k on page.
func (h *harness) screenPos(page, k int) f32.Point { return h.screenPosAt(page, k, 0.5) }

// screenPosAt returns a point at fraction fx across char k (0 = left edge).
func (h *harness) screenPosAt(page, k int, fx float64) f32.Point {
	l := h.v.TextLayout(page)
	b := l.Chars[k].Box
	r := h.v.pageRect(page)
	x := b.X0 + fx*(b.X1-b.X0)
	return f32.Pt(float32(r.Min.X)+float32(x*float64(r.Dx())), float32(r.Min.Y)+float32((b.Y0+b.Y1)/2*float64(r.Dy())))
}

func find(l *pdf.TextLayout, phrase string) (int, int) {
	p := []rune(phrase)
	for i := 0; i+len(p) <= len(l.Chars); i++ {
		ok := true
		for j, r := range p {
			if l.Chars[i+j].R != r {
				ok = false
				break
			}
		}
		if ok {
			return i, i + len(p)
		}
	}
	return -1, -1
}

// TestViewerSelectAndClick drags across a phrase, double-clicks a word
// broken across lines, and clicks a highlight — using real input events.
//
//	READER_TEST_PDF=/path/book.pdf go test ./internal/ui -run Viewer -v
func TestViewerSelectAndClick(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := render.New(doc, render.Style{}, func() {})
	h := &harness{t: t, v: NewViewer(doc, r), now: time.Unix(1000, 0)}
	// Same order as closing a book in the app: background users first.
	defer func() { r.Close(); h.v.Close(); doc.Close() }()
	h.v.SetPosition(10, 0.55) // page 11, scrolled to the Pascal passage
	h.frame()

	if doc.PageCount() < 11 {
		t.Skip("this test needs the Memórias Póstumas de Brás Cubas PDF used in development")
	}
	l := h.v.TextLayout(10)
	s, e := find(l, "errata pensante")
	if l == nil || s < 0 {
		t.Skip("this test needs the Memórias Póstumas de Brás Cubas PDF used in development")
	}

	// 1. drag from the first to the last letter selects the phrase
	h.pointer(pointer.Press, h.screenPosAt(10, s, 0.2))
	h.pointer(pointer.Drag, h.screenPos(10, (s+e)/2))
	h.pointer(pointer.Drag, h.screenPos(10, e-1).Add(f32.Pt(3, 0)))
	h.pointer(pointer.Release, h.screenPos(10, e-1).Add(f32.Pt(3, 0)))
	page, ss, se, ok := h.v.Selection()
	if !ok || page != 10 || l.Text(ss, se) != "errata pensante" {
		t.Fatalf("drag selected %q on page %d (ok=%v)", l.Text(ss, se), page+1, ok)
	}
	evs := h.v.Events()
	if len(evs) != 1 || evs[0].Kind != EventSelected {
		t.Fatalf("events after drag: %+v", evs)
	}
	if h.v.SelectionBounds().Empty() {
		t.Error("selection bounds empty; the popup would have nowhere to go")
	}

	// 2. double-click the hyphenated word selects all of it
	ws, _ := find(l, "entra")
	h.now = h.now.Add(time.Second)
	h.v.SetPosition(10, 0)
	h.frame()
	p := h.screenPos(10, ws+1)
	for range 2 {
		h.pointer(pointer.Press, p)
		h.pointer(pointer.Release, p)
	}
	_, ss, se, ok = h.v.Selection()
	if !ok || l.Text(ss, se) != "entranhas" {
		t.Fatalf("double-click selected %q (ok=%v)", l.Text(ss, se), ok)
	}
	h.v.Events()

	// 3. a click on a highlight reports it
	hs, he := find(l, "errata pensante")
	var mark Mark
	mark.ID = 42
	mark.Color = color.NRGBA{255, 255, 0, 100}
	for _, rr := range l.Rects(hs, he) {
		mark.Rects = append(mark.Rects, rr)
	}
	h.v.SetMarks(map[int][]Mark{10: {mark}}, nil)
	h.now = h.now.Add(time.Second)
	h.v.SetPosition(10, 0.55)
	h.frame()
	p = h.screenPos(10, hs+3)
	h.pointer(pointer.Press, p)
	h.pointer(pointer.Release, p)
	evs = h.v.Events()
	if len(evs) != 1 || evs[0].Kind != EventMarkClicked || evs[0].ID != 42 {
		t.Fatalf("events after clicking highlight: %+v", evs)
	}
	if h.v.MarkBounds(42).Empty() {
		t.Error("highlight bounds not recorded")
	}

	// 4. dragging on the empty page margin pans instead of selecting
	before := h.v.scrollY()
	m := f32.Pt(float32(h.v.pageRect(10).Min.X+5), 400)
	h.pointer(pointer.Press, m)
	h.pointer(pointer.Drag, m.Add(f32.Pt(0, -120)))
	h.pointer(pointer.Release, m.Add(f32.Pt(0, -120)))
	if after := h.v.scrollY(); after-before < 100 {
		t.Errorf("margin drag should pan ~120px, moved %.0f", after-before)
	}
}

// TestPreviewPass: a page with no image yet is first rendered at low
// resolution, before any sharp render, and shown scaled up.
func TestPreviewPass(t *testing.T) {
	v := &Viewer{pxPerPt: 2, pagePx: []float64{2, 2, 2, 2, 2}, tops: make([]float64, 5)}
	none := func(int) bool { return false }
	got := v.wantKeys(1, 2, none)
	key := func(p, dpi int) render.Key { return render.Key{Page: p, DPI: dpi} }
	want := []render.Key{key(1, 36), key(2, 36), key(1, 144), key(2, 144), key(3, 144), key(4, 144), key(0, 144)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("nothing cached: %v, want %v", got, want)
	}
	page1 := func(p int) bool { return p == 1 }
	if got := v.wantKeys(1, 2, page1); got[0] != key(2, 36) || got[1] != key(1, 144) {
		t.Errorf("page 1 cached: %v, want a preview for page 2 only", got)
	}

	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	r := render.New(doc, render.Style{}, func() { ready <- struct{}{} }) // holds the worker until read
	h := &harness{t: t, v: NewViewer(doc, r), now: time.Unix(1000, 0)}
	defer func() {
		go func() {
			for range ready {
			}
		}()
		r.Close()
		h.v.Close()
		doc.Close()
		close(ready)
	}()
	h.frame()
	<-ready
	p := h.v.CurrentPage()
	e, exact := r.Best(p, h.v.pageDPI(p))
	if e == nil || exact || e.DPI != previewDPI(h.v.pageDPI(p)) {
		t.Fatalf("first image of page %d: %+v (exact %v), want the %d dpi preview", p+1, e, exact, previewDPI(h.v.pageDPI(p)))
	}
}
