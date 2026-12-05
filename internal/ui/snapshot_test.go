package ui

import (
	"gioui.org/f32"
	"gioui.org/io/pointer"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/state"
)

// TestSnapshots renders the main screens without a window and saves them
// as PNGs, for looking at the design:
//
//	SNAPSHOT_DIR=/tmp/shots READER_TEST_PDF=book.pdf go test ./internal/ui -run Snapshots
const snapW, snapH = 1100, 760

// newSnapRig sets up an App with a fresh library and state in a temporary
// directory, drawn into a headless window. shot(name, frames) runs frames
// and saves the last one as SNAPSHOT_DIR/name.png.
func newSnapRig(t *testing.T) (a *App, shot func(string, int), waitLibrary func(), router *input.Router, book string) {
	t.Helper()
	out := os.Getenv("SNAPSHOT_DIR")
	book = os.Getenv("READER_TEST_PDF")
	if out == "" || book == "" {
		t.Skip("SNAPSHOT_DIR and READER_TEST_PDF not set")
	}
	const W, H = snapW, snapH
	win, err := headless.NewWindow(W, H)
	if err != nil {
		t.Skip("no headless GPU:", err)
	}
	t.Cleanup(win.Release)

	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	store, _ := state.Load(filepath.Join(dir, "state.json"))
	db, err := library.Open(filepath.Join(dir, "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	a = &App{noMotion: true, th: newTheme(), store: store, db: db, prefs: state.Prefs{SpeechRate: 1},
		openCh: make(chan string, 1), msgCh: make(chan string, 4)}
	a.lib = librarian.New(db, func() {})
	a.libView = newLibraryView(a)
	t.Cleanup(func() { a.closeBookWait(); a.lib.Close(); db.Close() })

	router = new(input.Router)
	var ops op.Ops
	shot = func(name string, frames int) {
		t.Helper()
		for i := 0; i < frames; i++ {
			ops.Reset()
			gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(W, H)),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source(), Now: time.Now()}
			a.frame(gtx)
			router.Frame(&ops)
			if err := win.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			time.Sleep(40 * time.Millisecond)
		}
		img := image.NewRGBA(image.Rect(0, 0, W, H))
		if err := win.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, img)
	}
	waitLibrary = func() {
		for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if !a.lib.Status().Busy {
				return
			}
		}
	}
	return a, shot, waitLibrary, router, book
}

func TestSnapshots(t *testing.T) {
	a, shot, waitLibrary, router, book := newSnapRig(t)
	const W, H = snapW, snapH
	out := os.Getenv("SNAPSHOT_DIR")

	// Read a bit (so there is progress), then go back to the library.
	a.openAt(book, 41)
	a.prefs.Theme = int(imgproc.ThemeLight)
	shot("tmp", 3)
	a.closeBook()
	waitLibrary()
	a.libView.dirty = true
	shot("1-library", 25)

	a.setTheme(imgproc.ThemeSepia)
	a.openAt(book, 41)
	a.chrome.lastMove = time.Now()
	shot("2-reader-sepia", 20)

	a.chrome.trackHov, a.chrome.trackX = true, a.chrome.trackW*2/5
	a.chrome.lastMove = time.Now()
	shot("2b-track-hover", 4)
	a.chrome.trackHov = false

	// a few words selected the way a double-click does
	if v := a.book.viewer; v != nil {
		p := v.CurrentPage()
		if l := v.TextLayout(p); l != nil {
			var words [][2]int
			for k := 0; k < len(l.Chars); {
				s, e := l.WordAt(k)
				if e-s >= 4 {
					words = append(words, [2]int{s, e})
				}
				k = max(e, k+1)
			}
			if len(words) > 20 {
				v.selPage, v.selA, v.selF, v.hasSel = p, words[12][0], words[12][1], true
				// a saved highlight too
				v.SetMarks(map[int][]Mark{p: {{ID: 1, Rects: l.Rects(words[20][0], words[20][1]), Color: color.NRGBA{250, 210, 60, 110}}}}, nil)
			}
		}
	}
	a.chrome.lastMove = time.Now()
	shot("2d-word-selected", 12)
	a.book.viewer.hasSel = false
	a.book.viewer.SetMarks(nil, nil)

	// rest the pointer on the search button until its tooltip shows
	router.Queue(pointer.Event{Kind: pointer.Move, Position: f32.Pt(W-189, 24), Source: pointer.Mouse})
	a.chrome.lastMove = time.Now()
	shot("2c-tooltip", 16)
	router.Queue(pointer.Event{Kind: pointer.Move, Position: f32.Pt(W/2, H/2), Source: pointer.Mouse})
	shot("tmp", 2)

	a.chrome.panel = panelText
	a.chrome.lastMove = time.Now()
	a.noMotion = false
	shot("3a-text-panel-opening", 2) // mid-animation
	a.noMotion = true
	shot("3-text-panel", 8)

	a.setTheme(imgproc.ThemeDark)
	a.chrome.panel = panelMore
	a.chrome.lastMove = time.Now()
	shot("4-more-menu-dark", 15)

	a.chrome.panel = panelNone
	a.toggleReflow()
	for deadline := time.Now().Add(20 * time.Second); a.book.reflow.building && time.Now().Before(deadline); {
		a.pollReflow()
		time.Sleep(20 * time.Millisecond)
	}
	a.chrome.lastMove = time.Now().Add(-time.Minute)
	a.chrome.pointerY = H / 2
	shot("5-immersive-reflow", 20)

	a.chrome.panel = panelText
	a.chrome.lastMove = time.Now()
	shot("5b-text-panel-reflow", 6)
	a.chrome.panel = panelNone

	// contents open in reflow (with the scan notice for scanned books)
	a.prefs.TOCOpen = true
	a.chrome.lastMove = time.Now()
	shot("5c-reflow-contents", 10)
	a.prefs.TOCOpen = false

	a.chrome.help = true
	shot("6-shortcuts", 6)
	a.chrome.help = false

	a.closeBook()
	a.setTheme(imgproc.ThemeLight)
	a.libView.view = viewHighlights
	a.libView.dirty = true
	shot("7-highlights-empty", 6)

	a.setTheme(imgproc.ThemeDark)
	a.libView.view = viewAll
	a.libView.dirty = true
	shot("8-library-dark", 10)
	os.Remove(filepath.Join(out, "tmp.png"))
}
