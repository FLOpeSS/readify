// Package ui is the desktop interface of the reader, built with Gio.
package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"log"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pace"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
	"github.com/sneto/reader/internal/state"
)

const (
	ctrlMod  = key.ModShortcut
	shiftMod = key.ModShift
	appName  = "readify"
)

// book is an open document and everything tied to it.
type book struct {
	doc    *pdf.Document
	file   string // the file opened: a scan's searchable copy when it has one
	r      *render.Renderer
	viewer *Viewer
	title  string
	author string // from the PDF, or read from a "Title - Author" file name

	id      int64 // library ID
	ann     annotUI
	comfort comfortUI
	pace    pace.Tracker
	// generatedTOC holds chapters detected from headings, for PDFs without
	// a table of contents of their own.
	generatedTOC []pdf.OutlineItem
	ocr          ocrUI
	reflow       reflowUI
	bgWG         sync.WaitGroup // background work that reads the document

	tab       int // sidebar: 0 contents, 1 search
	btnTabs   [3]widget.Clickable
	tocList   widget.List
	tocClicks []widget.Clickable
	tocFrame  uint64 // last frame the contents were drawn (to scroll to the current chapter on opening)

	searchEd        widget.Editor
	searchDue       time.Time
	searched        string
	searchedIndexed bool // the last search ran on an indexed book
	indexed         bool
	indexedGen      uint64 // librarian generation when indexed was last checked
	hits            []*hitRow
	hitsList        widget.List
	cropCh          chan [2]pdf.Crop
	crops           [2]pdf.Crop
	cropsOK         bool
}

// App is the whole window.
type App struct {
	w *app.Window

	// motion (see motion.go); noMotion turns animations off
	anims    map[any]*appearState
	fades    map[*widget.Clickable]*fadeState
	frameN   uint64
	noMotion bool
	tip      tooltipState

	th    *material.Theme
	store *state.Store
	prefs state.Prefs

	closing sync.WaitGroup // books being closed in the background
	ocrJob  *ocrJob        // text recognition in progress (at most one)
	reopen  string         // book to reopen from its new OCR copy when the user is not editing
	db      *library.DB
	lib     *librarian.Librarian
	libView *libraryView

	book  *book
	clock readingClock // reading statistics of the open book

	openCh   chan string
	msgCh    chan string // messages from background goroutines
	choosing bool
	charW    map[charWKey]float64 // average character width per font and size (Reflow's column)
	spaces   map[charWKey]spaceSet // space and hyphen widths per font and size (justified Reflow)
	errMsg   string
	errUntil time.Time
	undo     func() // what the toast's Undo button (and Ctrl+Z) does
	btnUndo  widget.Clickable

	fullscreen bool
	dirtyAt    time.Time // zero = nothing to save
	lastTitle  string

	// widgets
	btnOpen widget.Clickable
	chrome  chromeUI
	pageEd  widget.Editor
}

// Run opens the window and blocks until it is closed.
func Run(initialPath string) error {
	a := &App{
		w:        new(app.Window),
		openCh:   make(chan string, 1),
		msgCh:    make(chan string, 4),
		noMotion: !desktopAnimations(),
	}
	a.w.Option(app.Title(appName), app.Size(unit.Dp(1100), unit.Dp(900)), app.MinSize(unit.Dp(480), unit.Dp(360)))
	a.th = newTheme()
	a.pageEd = widget.Editor{SingleLine: true, Submit: true, Alignment: text.End}

	store, err := state.Load(state.DefaultPath())
	if err != nil {
		a.flash("Could not read saved state: " + err.Error())
	}
	a.store = store
	a.prefs = store.Prefs()
	if a.prefs.SpeechRate == 0 {
		a.prefs.SpeechRate = 1
	}

	db, err := library.Open(library.DefaultPath())
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	a.db = db
	a.lib = librarian.New(db, a.invalidate)
	a.libView = newLibraryView(a)
	a.importOldRecent()

	if initialPath != "" {
		a.openAt(initialPath, -1)
	}

	var ops op.Ops
	for {
		switch e := a.w.Event().(type) {
		case app.DestroyEvent:
			a.cancelOCR()
			a.waitOCR(15 * time.Second)
			a.closeBookWait() // stop audio and close the file before exiting
			a.lib.Close()
			a.db.Close()
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.frame(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// newTheme is the widget theme: the UI font (Inter, falling back to the
// system's sans-serif and the bundled Go fonts) at 14sp.
func newTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(fontCollection()))
	th.TextSize = tsBody
	th.Face = uiFace
	return th
}

func (a *App) theme() imgproc.Theme { return imgproc.Theme(a.prefs.Theme) }

func (a *App) flash(msg string) {
	a.errMsg = msg
	a.errUntil = time.Now().Add(6 * time.Second)
	a.undo = nil
	a.invalidate()
}

// flashUndo shows msg with an Undo button; Ctrl+Z works while it shows.
func (a *App) flashUndo(msg string, undo func()) {
	a.flash(msg)
	a.undo = undo
}

func (a *App) runUndo() {
	f := a.undo
	a.undo, a.errMsg = nil, ""
	if f != nil {
		f()
	}
}

// ---------------------------------------------------------------- books

// importOldRecent adds books from the old recent list to an empty library.
// It runs in the background so a long list never delays the first frame;
// the library view refreshes as books arrive.
func (a *App) importOldRecent() {
	if books, err := a.db.Books(library.Query{}); err != nil || len(books) > 0 {
		return
	}
	recent := a.store.Recent(100)
	go func() {
		for _, r := range recent {
			if b, err := a.lib.AddFile(r.Path); err == nil && !r.LastOpened.IsZero() {
				_ = a.db.TouchOpened(b.ID, r.LastOpened)
			}
		}
	}()
}

// openAt opens a book. page < 0 resumes at the saved position.
func (a *App) openAt(path string, page int) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	// Scanned books open from their searchable (OCR) copy when there is
	// one; everything else (position, notes, library) uses the original.
	src, isCopy := openSource(path)
	doc, err := pdf.Open(src)
	if err != nil && isCopy {
		// A damaged searchable copy must never lock the book out.
		log.Printf("OCR copy %s unusable (%v); opening the original", src, err)
		src, isCopy = path, false
		doc, err = pdf.Open(src)
	}
	if err == nil && isCopy {
		doc.Path = path
	}
	if err != nil {
		if errors.Is(err, pdf.ErrPassword) {
			a.flash(filepath.Base(path) + ": password-protected PDFs are not supported yet")
		} else {
			a.flash(fmt.Sprintf("Could not open %s: %v", filepath.Base(path), err))
		}
		return
	}
	a.closeBook()

	saved, _ := a.store.Book(path)
	style := render.Style{Theme: a.theme(), Crop: saved.Crop}
	b := &book{doc: doc, file: src, title: librarian.BookTitle(doc.Title, path)}
	if lb, err := a.lib.AddOpen(path, doc); err == nil {
		b.id = lb.ID
		b.title = librarian.CleanTitle(lb.Title)
		_ = a.db.TouchOpened(lb.ID, time.Now())
	} else {
		log.Printf("library: %v", err)
	}
	b.author = strings.TrimSpace(doc.Author)
	if b.author == "" {
		b.title, b.author = librarian.SplitTitle(b.title)
	}
	b.r = render.New(doc, style, a.invalidate)
	b.viewer = NewViewer(doc, b.r)
	b.viewer.Invalidate = a.invalidate
	b.viewer.Scanned = isCopy // an OCR copy is a scan; others are checked in the background
	b.viewer.SetPosition(saved.Page, saved.Offset)
	if page >= 0 {
		b.viewer.GoToPage(page)
	}
	if saved.Zoom > 0 {
		b.viewer.FitWidth = false
		b.viewer.Zoom = saved.Zoom
	}
	b.viewer.Spread = saved.Spread
	a.useTypo(saved.Typo) // this book's Reflow text settings
	b.tocList.Axis = layout.Vertical
	b.hitsList.Axis = layout.Vertical
	b.searchEd = widget.Editor{SingleLine: true}
	b.ann.notesList.Axis = layout.Vertical
	b.ann.exportCh = make(chan string, 1)
	b.tocClicks = make([]widget.Clickable, len(doc.Outline()))
	b.pace.Restore(pace.State{SecondsPerPage: saved.PaceSPP, Samples: saved.PaceN})

	b.cropCh = make(chan [2]pdf.Crop, 1)
	go func(ch chan<- [2]pdf.Crop) {
		ch <- render.AnalyzeMargins(doc)
		a.invalidate()
	}(b.cropCh)

	a.book = b
	a.chrome.lastMove = time.Now() // show the bars at first; they fade once reading
	a.chrome.pointerY = -1         // pointer position unknown until it moves
	a.reflowDefaults()
	b.reflow.list.Axis = layout.Vertical
	a.buildReflow() // also finds chapters for books without a table of contents
	if saved.Reflow {
		a.toggleReflow() // reopen in reflow mode
		if page < 0 {
			// at the saved place; a requested page (a highlight, a search
			// hit) wins over it
			b.reflow.restore = &layout.Position{First: saved.ReflowAt, Offset: saved.ReflowOff}
		}
	}
	b.ocr.isCopy = isCopy
	saveLabels(path, doc.PageLabels()) // for the Highlights view
	b.ocr.noticeOff = saved.ScanNotice
	a.checkScanned()
	a.loadAnnots()
	a.markDirty()
	a.saveNow() // records LastOpened so it shows in "Recent"
}

func (a *App) closeBook() {
	if a.book == nil {
		return
	}
	if a.book.ann.noteFor != 0 {
		a.saveNote() // a note being typed is kept, not dropped (Ctrl+W, Ctrl+O, the library button, closing the window)
	}
	a.saveNow()
	a.stopReading(time.Now())
	a.rememberChapters()
	// Close the document only after both background users are done with it:
	// the render worker (Close waits for an in-flight render) and the margin
	// analysis (which always delivers one value on cropCh). Done off the UI
	// goroutine so a slow render never freezes the window.
	a.closing.Add(1)
	go func(b *book) {
		defer a.closing.Done()
		if b.comfort.narr != nil {
			b.comfort.narr.Close() // reads page text through the viewer
		}
		if b.comfort.defCancel != nil {
			b.comfort.defCancel()
		}
		if b.reflow.cancel != nil {
			b.reflow.cancel() // stop analyzing pages for reflow
		}
		b.comfort.previewWG.Wait() // link previews render from the document
		b.bgWG.Wait()              // e.g. the scan check
		b.r.Close()
		b.viewer.Close()
		<-b.cropCh
		b.doc.Close()
	}(a.book)
	a.book = nil
	a.chrome.panel, a.chrome.help = panelNone, false
	a.libView.dirty = true
}

// closeBookWait closes the book and waits until audio has stopped and the
// file is closed (used when the window closes, right before exiting).
func (a *App) closeBookWait() {
	a.closeBook()
	a.closing.Wait()
}

// goToPage shows page p in whichever mode is active (page view or reflow).
func (a *App) goToPage(p int) {
	b := a.book
	b.viewer.GoToPage(p)
	if b.reflow.on {
		b.reflow.target, b.reflow.chapter = p, false
		if !b.reflow.building {
			a.reflowScrollTo(p)
		}
	}
}

// goToChapter shows the chapter starting on page p: in reflow, its heading
// rather than the end of the chapter before it on the same page.
func (a *App) goToChapter(p int) {
	a.goToPage(p)
	if u := &a.book.reflow; u.on {
		u.chapter = true
		if !u.building {
			a.reflowShow(reflowChapterBlock(u.blocks, p))
			u.chapter = false
		}
	}
}

// goToRange shows chars [start,end) of page p, e.g. a highlight: in the
// page view scrolled to the words, in reflow at their paragraph.
func (a *App) goToRange(p, start, end int) {
	b := a.book
	u := &b.reflow
	if !u.on || u.building {
		a.goToPage(p)
		if start >= 0 && end > start {
			b.viewer.ShowRange(p, start, end)
		}
		return
	}
	b.viewer.GoToPage(p)
	if i := reflowBlockOf(u.blocks, p, start); i >= 0 {
		a.reflowShow(i)
	} else {
		a.reflowScrollTo(p)
	}
}

// pageOnly hides a toolbar control that only applies to the page view.
func (a *App) pageOnly(w layout.Widget) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		if a.book != nil && a.book.reflow.on {
			return layout.Dimensions{}
		}
		return w(gtx)
	})
}

func (a *App) markDirty() {
	if a.dirtyAt.IsZero() {
		a.dirtyAt = time.Now()
	}
}

func (a *App) saveNow() {
	a.dirtyAt = time.Time{}
	a.store.SetPrefs(a.prefs)
	if b := a.book; b != nil {
		page, frac := b.viewer.Position()
		zoom := 0.0
		if !b.viewer.FitWidth {
			zoom = b.viewer.Zoom
		}
		a.store.SetBook(b.doc.Path, state.BookState{
			Page:       page,
			Shown:      b.viewer.CurrentPage() + 1,
			Offset:     clampF(frac, -1, 1),
			Zoom:       zoom,
			Crop:       b.r.Style().Crop,
			Spread:     b.viewer.Spread,
			Reflow:     b.reflow.on,
			ReflowAt:   b.reflow.list.Position.First,
			PaceSPP:    b.pace.State().SecondsPerPage,
			PaceN:      b.pace.State().Samples,
			ReflowOff:  b.reflow.list.Position.Offset,
			PageCount:  b.doc.PageCount(),
			ScanNotice: b.ocr.noticeOff,
			Typo:       a.typo(),
			Title:      b.title,
			LastOpened: time.Now(),
		})
	}
	if err := a.store.Save(); err != nil {
		a.flash("Could not save reading position: " + err.Error())
	}
}

func (a *App) chooseFile() {
	if a.choosing {
		return
	}
	a.choosing = true
	go func() {
		out, err := exec.Command("zenity", "--file-selection", "--title=Open PDF",
			"--file-filter=PDF files | *.pdf *.PDF", "--file-filter=All files | *").Output()
		path := strings.TrimSpace(string(out))
		switch {
		case errors.Is(err, exec.ErrNotFound):
			// flash touches UI state; hand the message to the UI goroutine.
			a.msgCh <- "No file chooser found (install zenity), or pass a PDF path on the command line"
			path = ""
		case err != nil:
			path = "" // cancelled
		}
		a.openCh <- path
		a.invalidate()
	}()
}

func (a *App) setStyle(f func(*render.Style)) {
	b := a.book
	st := b.r.Style()
	f(&st)
	b.r.SetStyle(st)
	// Link previews were rendered with the old theme/crop.
	b.comfort.previewMu.Lock()
	b.comfort.previews = nil
	b.comfort.previewMu.Unlock()
	a.markDirty()
}

// ---------------------------------------------------------------- frame

func (a *App) frame(gtx layout.Context) {
	a.frameN++
	// Results from background work.
	select {
	case p := <-a.openCh:
		a.choosing = false
		if p != "" {
			a.openAt(p, -1)
		}
	default:
	}
	select {
	case m := <-a.msgCh:
		a.flash(m)
	default:
	}
	if b := a.book; b != nil && !b.cropsOK {
		select {
		case c := <-b.cropCh:
			b.crops, b.cropsOK = c, true
			b.cropCh <- c // keep it available for closeBook
			a.setStyle(func(s *render.Style) { s.Crops = c })
		default:
		}
	}

	a.pollOCR(gtx)

	pal := a.palette()
	a.th.Palette.Fg = pal.barFg
	a.th.Palette.Bg = pal.bar
	a.th.Palette.ContrastBg = pal.accent

	// Global shortcuts. The tag catches keys nobody else (e.g. the page box) wants.
	event.Op(gtx.Ops, a)
	a.handleKeys(gtx)
	a.handleClicks(gtx)

	title := appName
	if a.book != nil {
		title = a.book.title + " — " + appName
	}
	if title != a.lastTitle {
		a.lastTitle = title
		if a.w != nil {
			a.w.Option(app.Title(title))
		}
	}

	if a.book == nil {
		a.libView.Layout(gtx, pal)
	} else {
		a.layoutReader(gtx, pal)
		a.book.pace.Observe(a.book.viewer.CurrentPage(), gtx.Now)
		a.trackReading(gtx.Now)
		if a.book.viewer.TakeMoved() {
			a.markDirty()
		}
	}

	a.layoutFlash(gtx, pal)

	// Save the reading position shortly after the user stops moving.
	if !a.dirtyAt.IsZero() {
		due := a.dirtyAt.Add(1500 * time.Millisecond)
		if gtx.Now.After(due) {
			a.saveNow()
		} else {
			gtx.Execute(op.InvalidateCmd{At: due})
		}
	}
}

func (a *App) handleKeys(gtx layout.Context) {
	filters := []event.Filter{
		key.Filter{Name: "O", Required: ctrlMod},
		key.Filter{Name: "W", Required: ctrlMod},
		key.Filter{Name: key.NameF11},
		key.Filter{Name: key.NameEscape},
		key.Filter{Name: "?", Optional: shiftMod},
		key.Filter{Name: "/", Required: shiftMod}, // "?" on layouts that report the key
	}
	if a.book != nil {
		filters = append(filters,
			key.Filter{Name: "J"}, key.Filter{Name: "K"},
			key.Filter{Name: key.NameDownArrow}, key.Filter{Name: key.NameUpArrow},
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameSpace, Optional: shiftMod},
			key.Filter{Name: key.NamePageDown}, key.Filter{Name: key.NamePageUp},
			key.Filter{Name: key.NameHome}, key.Filter{Name: key.NameEnd},
			key.Filter{Name: "=", Required: ctrlMod, Optional: shiftMod},
			key.Filter{Name: "+", Required: ctrlMod, Optional: shiftMod},
			key.Filter{Name: "-", Required: ctrlMod},
			key.Filter{Name: "0", Required: ctrlMod},
			key.Filter{Name: "T"}, key.Filter{Name: "D"}, key.Filter{Name: "C"},
			key.Filter{Name: "G", Required: ctrlMod},
			key.Filter{Name: "F", Required: ctrlMod},
			key.Filter{Name: "B", Required: ctrlMod},
			key.Filter{Name: "L"}, key.Filter{Name: "R"}, key.Filter{Name: "V"},
			key.Filter{Name: key.NameLeftArrow, Required: key.ModAlt},
			key.Filter{Name: key.NameRightArrow, Required: key.ModAlt},
			key.Filter{Name: key.NameDeleteBackward},
			key.Filter{Name: "C", Required: ctrlMod},
			// highlighting: see highlightKey
			key.Filter{Name: "H"}, key.Filter{Name: "N"},
			key.Filter{Name: "1"}, key.Filter{Name: "2"}, key.Filter{Name: "3"}, key.Filter{Name: "4"}, key.Filter{Name: "5"},
			key.Filter{Name: key.NameDeleteForward},
			key.Filter{Name: "Z", Required: ctrlMod},
			key.Filter{Name: key.NameF3, Optional: shiftMod},
			key.Filter{Name: "S"},
			key.Filter{Name: "["}, key.Filter{Name: "]"}, // chapters
		)
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		ctrl := e.Modifiers.Contain(ctrlMod)
		// While the note editor is open, the reader's shortcuts wait: a
		// click on the toolbar can take focus from it, and the next letters
		// typed would change the theme, open the contents, start reading
		// aloud. Focus goes back to the note instead. Esc still cancels it;
		// Ctrl+W and Ctrl+O save it as they close the book.
		if b := a.book; b != nil && b.ann.noteFor != 0 {
			if e.Name == key.NameEscape {
				a.dismissNote()
				gtx.Execute(key.FocusCmd{})
				continue
			}
			if !(ctrl && (e.Name == "W" || e.Name == "O")) {
				gtx.Execute(key.FocusCmd{Tag: &b.ann.noteEd})
				continue
			}
		}
		// While a text field has focus, Ctrl+C/Ctrl+B/Ctrl+Z belong to it too.
		if ctrl && (e.Name == "C" || e.Name == "B" || e.Name == "Z") && a.editorFocused(gtx) {
			continue
		}
		if !ctrl && a.editorFocused(gtx) {
			// Typing in the page box: keys belong to the editor, not the book.
			if e.Name == key.NameF3 && a.book != nil && gtx.Focused(&a.book.searchEd) {
				a.stepMatch(map[bool]int{false: 1, true: -1}[e.Modifiers.Contain(shiftMod)])
				continue
			}
			if e.Name == key.NameEscape && a.book == nil && a.libView.escape(gtx) {
				continue // clears the library search
			}
			if e.Name == key.NameEscape {
				gtx.Execute(key.FocusCmd{})
				if a.book != nil && a.book.ann.noteFor != 0 {
					a.dismissNote() // Esc in the note editor saves a changed note
				}
			}
			continue
		}
		switch {
		case e.Name == "O" && ctrl:
			a.chooseFile()
		case e.Name == "W" && ctrl:
			a.closeBook()
		case e.Name == key.NameF11:
			a.toggleFullscreen()
		case e.Name == key.NameEscape && (a.chrome.help || a.chrome.panel != panelNone):
			a.chrome.help, a.chrome.panel = false, panelNone
		case e.Name == "?" || e.Name == "/":
			a.chrome.help = !a.chrome.help
		case e.Name == key.NameEscape && a.book == nil && a.libView.escape(gtx):
		case e.Name == key.NameEscape:
			if b := a.book; b != nil && b.comfort.defWord != "" {
				a.closeDefinition()
			} else if b != nil && (b.ann.popup != popupNone || a.hasSelection()) {
				b.ann.popup = popupNone
				a.clearSelection()
			} else if b != nil && b.viewer.FindShown() {
				b.viewer.ShowFind(false)
			} else if a.fullscreen {
				a.toggleFullscreen()
			}
		}
		b := a.book
		if b == nil {
			continue
		}
		v := b.viewer
		line := float64(gtx.Dp(56))
		alt := e.Modifiers.Contain(key.ModAlt)
		if e.Name == "V" {
			a.toggleReflow()
			continue
		}
		if a.highlightKey(gtx, e) {
			continue
		}
		if e.Name == "[" || e.Name == "]" {
			a.stepChapter(map[bool]int{true: 1, false: -1}[e.Name == "]"])
			continue
		}
		if b.reflow.on && a.reflowKey(e, gtx) {
			continue
		}
		if alt && e.Name == key.NameLeftArrow {
			v.Back()
			continue
		}
		if alt && e.Name == key.NameRightArrow {
			v.Forward()
			continue
		}
		switch e.Name {
		case "J", key.NameDownArrow:
			if v.Ruler {
				v.MoveRuler(1)
			} else {
				v.ScrollBy(0, line)
			}
		case "K", key.NameUpArrow:
			if v.Ruler {
				v.MoveRuler(-1)
			} else {
				v.ScrollBy(0, -line)
			}
		case key.NameDeleteBackward:
			v.Back()
		case key.NameF3:
			if e.Modifiers.Contain(shiftMod) {
				a.stepMatch(-1)
			} else {
				a.stepMatch(1)
			}
		case "L":
			a.toggleReading()
		case "R":
			v.Ruler = !v.Ruler
		case key.NameSpace:
			if e.Modifiers.Contain(shiftMod) {
				v.PageStep(-1)
			} else {
				v.PageStep(1)
			}
		case key.NamePageDown:
			v.PageStep(1)
		case key.NamePageUp:
			v.PageStep(-1)
		case key.NameRightArrow:
			v.StepPage(1)
		case key.NameLeftArrow:
			v.StepPage(-1)
		case "S":
			if !b.reflow.on {
				v.SetSpread(!v.Spread)
			}
		case key.NameHome:
			v.GoToPage(0)
		case key.NameEnd:
			v.GoToPage(b.doc.PageCount() - 1)
		case "=", "+":
			v.ZoomBy(1.15)
		case "-":
			v.ZoomBy(1 / 1.15)
		case "0":
			v.SetFitWidth()
		case "T":
			a.prefs.TOCOpen = !a.prefs.TOCOpen
			a.markDirty()
		case "D":
			a.cycleTheme()
		case "C":
			if ctrl {
				a.copyText(gtx, a.selectionText())
			} else {
				a.setStyle(func(s *render.Style) { s.Crop = !s.Crop })
			}
		case "B":
			if ctrl {
				a.toggleBookmark()
			}
		case "F":
			if ctrl {
				a.prefs.TOCOpen = true
				b.tab = 1
				gtx.Execute(key.FocusCmd{Tag: &b.searchEd})
			}
		case "G":
			gtx.Execute(key.FocusCmd{Tag: &a.pageEd})
			a.pageEd.SetText("")
		}
	}
}

// editorFocused reports whether any text field has keyboard focus.
func (a *App) editorFocused(gtx layout.Context) bool {
	if gtx.Focused(&a.pageEd) || gtx.Focused(&a.libView.searchEd) || gtx.Focused(&a.libView.newCollEd) {
		return true
	}
	if a.notesEditorFocused(gtx) {
		return true
	}
	b := a.book
	return b != nil && (gtx.Focused(&b.searchEd) || gtx.Focused(&b.ann.noteEd))
}

func (a *App) cycleTheme() { a.setTheme(a.theme().Next()) }

func (a *App) toggleFullscreen() {
	a.fullscreen = !a.fullscreen
	if a.fullscreen {
		a.w.Option(app.Fullscreen.Option())
	} else {
		a.w.Option(app.Windowed.Option())
	}
}

func (a *App) handleClicks(gtx layout.Context) {
	refocus := false
	if a.btnOpen.Clicked(gtx) {
		a.chooseFile()
		refocus = true
	}
	if b := a.book; b != nil {
		if a.handleChromeClicks(gtx) {
			refocus = true
			if a.book == nil {
				return // the book was closed
			}
		}
		for i := range b.btnTabs {
			if b.btnTabs[i].Clicked(gtx) {
				b.tab = i
				if i == 1 {
					gtx.Execute(key.FocusCmd{Tag: &b.searchEd})
				}
			}
		}
		a.handleOCRClicks(gtx)
		a.pollReflow()
		a.pollReading()
		a.pollDefinition()
		a.handleViewerEvents()
		a.handleAnnotClicks(gtx)
		a.handleReadingClicks(gtx)
		if b.comfort.btnDefine.Clicked(gtx) {
			if w := a.selectionWord(); w != "" {
				a.define(w, a.selectionBounds())
			}
			b.ann.popup = popupNone
		}
		for _, h := range b.hits {
			if h.click.Clicked(gtx) {
				a.showHit(h.hit.Page)
				refocus = true
			}
		}
		for i := range b.tocClicks {
			if b.tocClicks[i].Clicked(gtx) {
				if p := b.contents()[i].Page; p >= 0 {
					a.goToChapter(p)
				}
				refocus = true
			}
		}
		for {
			ev, ok := a.pageEd.Update(gtx)
			if !ok {
				break
			}
			if s, ok := ev.(widget.SubmitEvent); ok {
				// a printed page number ("xii", "41") or the page's place
				if p, ok := b.doc.PageLabels().Find(s.Text, b.doc.PageCount()); ok {
					a.goToPage(p)
				}
				refocus = true
			}
		}
	}
	if refocus {
		// Give keyboard focus back to the window so Space etc. scroll
		// instead of re-pressing the last clicked button.
		gtx.Execute(key.FocusCmd{})
	}
}

// ---------------------------------------------------------------- layout

func (a *App) layoutTOC(gtx layout.Context, pal palette) layout.Dimensions { // body of the Contents tab
	b := a.book
	w := gtx.Dp(290)
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	size := image.Pt(w, gtx.Constraints.Max.Y)
	items := b.contents()
	if len(items) == 0 {
		layout.UniformInset(16).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			msg := "Looking for chapters…"
			if !b.reflow.building {
				msg = "No chapters found. This PDF has no table of contents, and no chapter headings were detected."
			}
			l := material.Body2(a.th, msg)
			l.Color = pal.barMuted
			return l.Layout(gtx)
		})
		return layout.Dimensions{Size: size}
	}
	// Current section = last entry starting at or before the current page.
	cur := b.viewer.CurrentPage()
	active := -1
	for i, it := range items {
		if it.Page >= 0 && it.Page <= cur {
			active = i
		}
	}
	gtx.Constraints.Min = size
	// Opening the contents shows where you are, not the top of the list.
	if b.tocFrame+1 < a.frameN && active >= 0 {
		b.tocList.Position = layout.Position{First: max(0, active-4)}
	}
	b.tocFrame = a.frameN
	generated := len(b.doc.Outline()) == 0
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !generated {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 18, Right: 12, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, fmt.Sprintf("%d sections, found in the book's headings", len(items)))
				l.Color = pal.faint
				return l.Layout(gtx)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.layoutTOCList(gtx, pal, items, active) }),
	)
	return layout.Dimensions{Size: size}
}

// layoutTOCList draws the contents like a book's contents page: numbered
// chapters get a column of numbers and their name on one line; the
// current one is marked with a neutral fill and its number in the accent.
func (a *App) layoutTOCList(gtx layout.Context, pal palette, items []pdf.OutlineItem, active int) layout.Dimensions {
	b := a.book
	numbered := false
	for _, it := range items {
		if it.Num != "" {
			numbered = true
			break
		}
	}
	return material.List(a.th, &b.tocList).Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		it := items[i]
		if i >= len(b.tocClicks) {
			return layout.Dimensions{}
		}
		c := &b.tocClicks[i]
		on := i == active
		return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				m := op.Record(gtx.Ops)
				dims := layout.Inset{Top: 6, Bottom: 6, Left: unit.Dp(10 + 14*min(it.Depth, 6)), Right: 10}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if !numbered {
									return layout.Dimensions{}
								}
								w := gtx.Dp(30)
								gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
								l := material.Caption(a.th, it.Num)
								l.Color = pal.faint
								if on {
									l.Color = pal.accent
									l.Font.Weight = font.SemiBold
								}
								return l.Layout(gtx)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								title := it.Title
								if it.Name != "" {
									title = it.Name
								}
								l := material.Body2(a.th, title)
								l.Color = pal.barFg
								if it.Num == "" && numbered {
									l.Color = pal.barMuted // front and back matter
								}
								if on {
									l.Color = pal.barFg
									l.Font.Weight = font.Medium
								}
								l.MaxLines = 2
								if numbered {
									l.MaxLines = 1
								}
								return l.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if it.Page < 0 {
									return layout.Dimensions{}
								}
								l := material.Caption(a.th, "  "+a.pageName(it.Page))
								l.Color = pal.faint
								return l.Layout(gtx)
							}),
						)
					})
				call := m.Stop()
				r := gtx.Dp(8)
				if on {
					paint.FillShape(gtx.Ops, pal.selected, clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Op(gtx.Ops))
				} else {
					a.hoverFill(gtx, c, image.Rectangle{Max: dims.Size}, r, pal)
				}
				pointer.CursorPointer.Add(gtx.Ops)
				call.Add(gtx.Ops)
				focusRing(gtx, c, dims.Size, r, pal)
				return dims
			})
		})
	})
}

func (a *App) layoutFlash(gtx layout.Context, pal palette) {
	if a.errMsg == "" {
		return
	}
	if a.undo != nil && a.btnUndo.Clicked(gtx) {
		a.runUndo()
		return
	}
	if gtx.Now.After(a.errUntil) {
		a.errMsg, a.undo = "", nil
		return
	}
	gtx.Execute(op.InvalidateCmd{At: a.errUntil})
	layout.S.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(20).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				msg := func(gtx layout.Context) layout.Dimensions {
					l := material.Body2(a.th, a.errMsg)
					l.Color = rgb(0xffffff)
					return l.Layout(gtx)
				}
				if a.undo == nil {
					return msg(gtx)
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(msg),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.btnUndo.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							l := material.Body2(a.th, "Undo")
							l.Color = rgb(0xffd666)
							l.Font.Weight = font.Bold
							return l.Layout(gtx)
						})
					}),
				)
			})
			call := m.Stop()
			paint.FillShape(gtx.Ops, color.NRGBA{40, 40, 40, 235}, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
			call.Add(gtx.Ops)
			return dims
		})
	})
}

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}
}
