package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/state"
)

// appHarness runs the whole App (as in the real window) with simulated input.
type appHarness struct {
	t      *testing.T
	a      *App
	router input.Router
	ops    op.Ops
	now    time.Time
	size   image.Point
}

func newAppHarness(t *testing.T) *appHarness {
	t.Helper()
	book := testBook(t, 45)
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	store, _ := state.Load(filepath.Join(dir, "state.json"))
	db, err := library.Open(filepath.Join(dir, "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{th: newTheme(), store: store, db: db, prefs: state.Prefs{SpeechRate: 1},
		openCh: make(chan string, 1), msgCh: make(chan string, 4)}
	a.lib = librarian.New(db, func() {})
	a.libView = newLibraryView(a)
	t.Cleanup(func() { a.closeBookWait(); a.lib.Close(); db.Close() })
	h := &appHarness{t: t, a: a, now: time.Now(), size: image.Pt(1000, 760)}
	a.openAt(book, 20)
	for range 5 {
		h.frame()
	}
	return h
}

func (h *appHarness) frame() {
	h.now = h.now.Add(16 * time.Millisecond)
	h.ops.Reset()
	gtx := layout.Context{Ops: &h.ops, Constraints: layout.Exact(h.size),
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: h.router.Source(), Now: h.now}
	h.a.frame(gtx)
	h.router.Frame(&h.ops)
}

func (h *appHarness) click(p f32.Point) {
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		h.router.Queue(pointer.Event{Kind: k, Position: p, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse, Time: time.Duration(h.now.UnixNano())})
		h.frame()
	}
	h.frame()
}

// TestClickOutsidePanelOnlyCloses: with the "Aa" panel or the "more" menu
// open, a click on the page closes it and must not move the reading
// position or do anything else.
func TestClickOutsidePanelOnlyCloses(t *testing.T) {
	for _, panel := range []int{panelText, panelMore} {
		h := newAppHarness(t)
		a := h.a
		page, frac := a.book.viewer.Position()
		a.chrome.panel = panel
		h.frame()
		for _, p := range []f32.Point{{X: 200, Y: 300}, {X: 500, Y: 600}, {X: 150, Y: 120}} {
			a.chrome.panel = panel
			a.chrome.lastMove = h.now
			h.frame()
			h.click(p)
			if a.chrome.panel != panelNone {
				t.Errorf("panel %d: click at %v did not close it", panel, p)
			}
			if p2, f2 := a.book.viewer.Position(); p2 != page || f2 != frac {
				t.Errorf("panel %d: click at %v moved the page from %d/%.3f to %d/%.3f", panel, p, page+1, frac, p2+1, f2)
				page, frac = p2, f2
			}
		}
	}
}

// testBook returns READER_TEST_PDF, skipping when unset or too short.
func testBook(t *testing.T, minPages int) string {
	t.Helper()
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	d, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.PageCount() < minPages {
		t.Skipf("needs a PDF with at least %d pages", minPages)
	}
	return path
}

func TestClickOutsideHelpOnlyCloses(t *testing.T) {
	h := newAppHarness(t)
	a := h.a
	page, frac := a.book.viewer.Position()
	a.chrome.help = true
	h.frame()
	h.click(f32.Pt(80, 400)) // outside the centered card
	if a.chrome.help {
		t.Error("click outside did not close the shortcuts card")
	}
	if p2, f2 := a.book.viewer.Position(); p2 != page || f2 != frac {
		t.Errorf("click moved the page from %d to %d", page+1, p2+1)
	}
}

// TestTagsAreDistinct guards the cause of the "click outside a panel jumps
// to page 1" bug: event tags must have distinct addresses.
func TestTagsAreDistinct(t *testing.T) {
	if unsafe.Sizeof(tag{}) == 0 {
		t.Fatal("tag must not be zero-size")
	}
	var c chromeUI
	seen := map[*tag]string{}
	for name, p := range map[string]*tag{"tracker": &c.tracker, "scrim": &c.scrimTag, "panel": &c.panelTag, "help": &c.helpTag, "track": &c.trackTag} {
		if other, dup := seen[p]; dup {
			t.Errorf("%s and %s share an address", name, other)
		}
		seen[p] = name
	}
}
