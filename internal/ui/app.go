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
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/font/gofont"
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
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
	"github.com/sneto/reader/internal/state"
)

const (
	ctrlMod  = key.ModShortcut
	shiftMod = key.ModShift
	appName  = "Reader"
)

// book is an open document and everything tied to it.
type book struct {
	doc    *pdf.Document
	r      *render.Renderer
	viewer *Viewer
	title  string

	id      int64 // library ID
	ann     annotUI
	comfort comfortUI
	ocr     ocrUI
	reflow  reflowUI
	bgWG    sync.WaitGroup // background work that reads the document

	tab       int // sidebar: 0 contents, 1 search
	btnTabs   [3]widget.Clickable
	tocList   widget.List
	tocClicks []widget.Clickable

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
	w     *app.Window
	th    *material.Theme
	store *state.Store
	prefs state.Prefs

	closing sync.WaitGroup // books being closed in the background
	ocrJob  *ocrJob        // text recognition in progress (at most one)
	reopen  string         // book to reopen from its new OCR copy when the user is not editing
	db      *library.DB
	lib     *librarian.Librarian
	libView *libraryView

	book *book

	openCh   chan string
	msgCh    chan string // messages from background goroutines
	choosing bool
	errMsg   string
	errUntil time.Time

	fullscreen bool
	dirtyAt    time.Time // zero = nothing to save
	lastTitle  string

	// widgets
	btnOpen, btnTOC, btnZoomOut, btnZoomIn, btnFit, btnCrop, btnTheme, btnClose, btnBookmark, btnBack, btnListen, btnRuler, btnReflow widget.Clickable
	pageEd                                                                                                                            widget.Editor
}

// Run opens the window and blocks until it is closed.
func Run(initialPath string) error {
	a := &App{
		w:      new(app.Window),
		openCh: make(chan string, 1),
		msgCh:  make(chan string, 4),
	}
	a.w.Option(app.Title(appName), app.Size(unit.Dp(1100), unit.Dp(900)), app.MinSize(unit.Dp(480), unit.Dp(360)))
	a.th = material.NewTheme()
	a.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	a.th.TextSize = unit.Sp(14)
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
	a.lib = librarian.New(db, a.w.Invalidate)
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

func (a *App) theme() imgproc.Theme { return imgproc.Theme(a.prefs.Theme) }

func (a *App) flash(msg string) {
	a.errMsg = msg
	a.errUntil = time.Now().Add(6 * time.Second)
	a.w.Invalidate()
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
		isCopy = false
		doc, err = pdf.Open(path)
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
	b := &book{doc: doc, title: librarian.BookTitle(doc.Title, path)}
	if lb, err := a.lib.AddOpen(path, doc); err == nil {
		b.id = lb.ID
		b.title = lb.Title
		_ = a.db.TouchOpened(lb.ID, time.Now())
	} else {
		log.Printf("library: %v", err)
	}
	b.r = render.New(doc, style, a.w.Invalidate)
	b.viewer = NewViewer(doc, b.r)
	b.viewer.SetPosition(saved.Page, saved.Offset)
	if page >= 0 {
		b.viewer.GoToPage(page)
	}
	if saved.Zoom > 0 {
		b.viewer.FitWidth = false
		b.viewer.Zoom = saved.Zoom
	}
	b.tocList.Axis = layout.Vertical
	b.hitsList.Axis = layout.Vertical
	b.searchEd = widget.Editor{SingleLine: true}
	b.ann.notesList.Axis = layout.Vertical
	b.ann.exportCh = make(chan string, 1)
	b.tocClicks = make([]widget.Clickable, len(doc.Outline()))

	b.cropCh = make(chan [2]pdf.Crop, 1)
	go func(ch chan<- [2]pdf.Crop) {
		ch <- render.AnalyzeMargins(doc)
		a.w.Invalidate()
	}(b.cropCh)

	a.book = b
	if saved.Reflow {
		a.toggleReflow() // reopen in reflow mode, at the saved place
		b.reflow.restore = &layout.Position{First: saved.ReflowAt, Offset: saved.ReflowOff}
	}
	b.ocr.isCopy = isCopy
	a.checkScanned()
	a.loadAnnots()
	a.markDirty()
	a.saveNow() // records LastOpened so it shows in "Recent"
}

func (a *App) closeBook() {
	if a.book == nil {
		return
	}
	a.saveNow()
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
		b.reflow.target = p
		if !b.reflow.building {
			a.reflowScrollTo(p)
		}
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
			Offset:     clampF(frac, -1, 1),
			Zoom:       zoom,
			Crop:       b.r.Style().Crop,
			Reflow:     b.reflow.on,
			ReflowAt:   b.reflow.list.Position.First,
			ReflowOff:  b.reflow.list.Position.Offset,
			PageCount:  b.doc.PageCount(),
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
		a.w.Invalidate()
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

type palette struct {
	bar, barFg, barMuted, accent, sidebar, hover color.NRGBA
}

func (a *App) palette() palette {
	switch a.theme() {
	case imgproc.ThemeDark:
		return palette{rgb(0x1e1e1e), rgb(0xdddddd), rgb(0x8a8a8a), rgb(0x6ea8fe), rgb(0x191919), color.NRGBA{255, 255, 255, 22}}
	case imgproc.ThemeSepia:
		return palette{rgb(0xefe6d2), rgb(0x3b2e1e), rgb(0x8a7a62), rgb(0x9c5b1e), rgb(0xe8dec8), color.NRGBA{60, 40, 10, 22}}
	default:
		return palette{rgb(0xf7f7f7), rgb(0x222222), rgb(0x777777), rgb(0x2f6fdb), rgb(0xf0f0f0), color.NRGBA{0, 0, 0, 18}}
	}
}

func (a *App) frame(gtx layout.Context) {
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
		a.w.Option(app.Title(title))
	}

	if a.book == nil {
		a.libView.Layout(gtx, pal)
	} else {
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.layoutToolbar(gtx, pal) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !a.prefs.TOCOpen {
							return layout.Dimensions{}
						}
						return a.layoutSidebar(gtx, pal)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if a.book.reflow.on {
							dims := a.layoutReflow(gtx, pal)
							a.layoutOCRBanner(gtx, pal)
							a.layoutReadingBar(gtx, pal)
							return dims
						}
						t := a.theme()
						dims := a.book.viewer.Layout(gtx, t.Background(), t.Paper(), pal.accent)
						a.layoutOCRBanner(gtx, pal)
						a.layoutAnnotOverlays(gtx, pal)
						a.layoutLinkPreview(gtx, pal)
						a.layoutReadingBar(gtx, pal)
						a.layoutDefinition(gtx, pal)
						return dims
					}),
				)
			}),
		)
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
		// While a text field has focus, Ctrl+C/Ctrl+B belong to it too.
		if ctrl && (e.Name == "C" || e.Name == "B") && a.editorFocused(gtx) {
			continue
		}
		if !ctrl && (gtx.Focused(&a.pageEd) || (a.book != nil && gtx.Focused(&a.book.searchEd)) || gtx.Focused(&a.libView.searchEd) || gtx.Focused(&a.libView.newCollEd) || (a.book != nil && gtx.Focused(&a.book.ann.noteEd))) {
			// Typing in the page box: keys belong to the editor, not the book.
			if e.Name == key.NameEscape {
				gtx.Execute(key.FocusCmd{})
				if a.book != nil {
					a.book.ann.noteFor = 0 // Esc in the note editor cancels it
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
		case e.Name == key.NameEscape:
			if b := a.book; b != nil && b.comfort.defWord != "" {
				a.closeDefinition()
			} else if b != nil && (b.ann.popup != popupNone || b.viewer.hasSel) {
				b.ann.popup = popupNone
				b.viewer.ClearSelection()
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
			v.GoToPage(v.CurrentPage() + 1)
		case key.NameLeftArrow:
			v.GoToPage(v.CurrentPage() - 1)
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
	b := a.book
	return b != nil && (gtx.Focused(&b.searchEd) || gtx.Focused(&b.ann.noteEd))
}

func (a *App) cycleTheme() {
	a.prefs.Theme = int(a.theme().Next())
	if a.book != nil {
		a.setStyle(func(s *render.Style) { s.Theme = a.theme() })
		a.loadAnnots() // highlight colors depend on the theme
	}
	a.markDirty()
}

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
		v := b.viewer
		if a.btnClose.Clicked(gtx) {
			a.closeBook()
			return
		}
		if a.btnTOC.Clicked(gtx) {
			a.prefs.TOCOpen = !a.prefs.TOCOpen
			a.markDirty()
			refocus = true
		}
		if a.btnZoomIn.Clicked(gtx) {
			v.ZoomBy(1.15)
			refocus = true
		}
		if a.btnZoomOut.Clicked(gtx) {
			v.ZoomBy(1 / 1.15)
			refocus = true
		}
		if a.btnFit.Clicked(gtx) {
			v.SetFitWidth()
			refocus = true
		}
		if a.btnCrop.Clicked(gtx) {
			a.setStyle(func(s *render.Style) { s.Crop = !s.Crop })
			refocus = true
		}
		if a.btnTheme.Clicked(gtx) {
			a.cycleTheme()
			refocus = true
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
		a.handleReflowClicks(gtx)
		if a.btnReflow.Clicked(gtx) {
			a.toggleReflow()
			refocus = true
		}
		a.pollReading()
		a.pollDefinition()
		a.handleViewerEvents()
		a.handleAnnotClicks(gtx)
		a.handleReadingClicks(gtx)
		if b.comfort.btnDefine.Clicked(gtx) {
			if w := a.selectionWord(); w != "" {
				a.define(w, v.SelectionBounds())
			}
			b.ann.popup = popupNone
		}
		if a.btnBack.Clicked(gtx) {
			v.Back()
			refocus = true
		}
		if a.btnListen.Clicked(gtx) {
			a.toggleReading()
			refocus = true
		}
		if a.btnRuler.Clicked(gtx) {
			v.Ruler = !v.Ruler
			refocus = true
		}
		if a.btnBookmark.Clicked(gtx) {
			a.toggleBookmark()
			refocus = true
		}
		for _, h := range b.hits {
			if h.click.Clicked(gtx) {
				a.goToPage(h.hit.Page)
				refocus = true
			}
		}
		for i := range b.tocClicks {
			if b.tocClicks[i].Clicked(gtx) {
				if p := b.doc.Outline()[i].Page; p >= 0 {
					a.goToPage(p)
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
				if n, err := strconv.Atoi(strings.TrimSpace(s.Text)); err == nil {
					a.goToPage(n - 1)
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

func (a *App) layoutToolbar(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	v := b.viewer
	h := gtx.Dp(44)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	paint.FillShape(gtx.Ops, pal.bar, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
	paint.FillShape(gtx.Ops, pal.hover, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())

	if !gtx.Focused(&a.pageEd) {
		cur := strconv.Itoa(v.CurrentPage() + 1)
		if a.pageEd.Text() != cur {
			a.pageEd.SetText(cur)
		}
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// Flex hands its minimum height to every child, which would stretch
		// labels to the full bar height and pin their text to the top.
		// Lay the row out at natural height and center it vertically.
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return a.toolbarRow(gtx, pal)
		})
	})
}

func (a *App) toolbarRow(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	v := b.viewer
	st := b.r.Style()
	sp := layout.Rigid(layout.Spacer{Width: 4}.Layout)
	sep := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(1, gtx.Dp(22))
			paint.FillShape(gtx.Ops, pal.barMuted, clip.Rect{Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		})
	})
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(a.flatButton(&a.btnClose, "‹ Books", false, pal)),
		sp,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(v.back) == 0 {
				return layout.Dimensions{}
			}
			return a.flatButton(&a.btnBack, "← Back", false, pal)(gtx)
		}),
		layout.Rigid(a.flatButton(&a.btnOpen, "Open", false, pal)),
		sp,
		layout.Rigid(a.flatButton(&a.btnTOC, "Contents", a.prefs.TOCOpen, pal)),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, b.title)
				l.MaxLines = 1
				l.Color = pal.barMuted
				l.Alignment = text.Middle
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return l.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = gtx.Dp(44), gtx.Dp(44)
			gtx.Constraints.Min.Y = 0
			e := material.Editor(a.th, &a.pageEd, "")
			e.TextSize = unit.Sp(14)
			return e.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(a.th, fmt.Sprintf(" / %d", b.doc.PageCount()))
			l.Color = pal.barMuted
			return l.Layout(gtx)
		}),
		sep,
		a.pageOnly(a.flatButton(&a.btnZoomOut, "−", false, pal)),
		a.pageOnly(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Dp(48)
			l := material.Body2(a.th, fmt.Sprintf("%d%%", int(v.EffectiveZoom()*100+0.5)))
			l.Alignment = text.Middle
			return l.Layout(gtx)
		}),
		a.pageOnly(a.flatButton(&a.btnZoomIn, "+", false, pal)),
		sp,
		a.pageOnly(a.flatButton(&a.btnFit, "Fit", v.FitWidth, pal)),
		sep,
		layout.Rigid(a.flatButton(&a.btnReflow, "Reflow", b.reflow.on, pal)),
		layout.Rigid(a.flatButton(&a.btnListen, "Listen", b.comfort.narr != nil && b.comfort.narr.Playing(), pal)),
		a.pageOnly(a.flatButton(&a.btnRuler, "Ruler", v.Ruler, pal)),
		layout.Rigid(a.flatButton(&a.btnBookmark, "Bookmark", a.pageBookmarked(), pal)),
		sp,
		a.pageOnly(a.flatButton(&a.btnCrop, "Crop", st.Crop, pal)),
		sp,
		layout.Rigid(a.flatButton(&a.btnTheme, a.theme().String(), false, pal)),
	)
}

// flatButton is a compact text button; active ones are highlighted.
func (a *App) flatButton(c *widget.Clickable, label string, active bool, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{} // size to content so the toolbar can center it
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, label)
				if active {
					l.Color = pal.accent
				}
				return l.Layout(gtx)
			})
			call := m.Stop()
			if c.Hovered() || active {
				paint.FillShape(gtx.Ops, pal.hover, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(6)).Op(gtx.Ops))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			return dims
		})
	}
}

func (a *App) layoutTOC(gtx layout.Context, pal palette) layout.Dimensions { // body of the Contents tab
	b := a.book
	w := gtx.Dp(290)
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	size := image.Pt(w, gtx.Constraints.Max.Y)
	paint.FillShape(gtx.Ops, pal.sidebar, clip.Rect{Max: size}.Op())
	paint.FillShape(gtx.Ops, pal.hover, clip.Rect{Min: image.Pt(w-1, 0), Max: size}.Op())

	items := b.doc.Outline()
	if len(items) == 0 {
		layout.UniformInset(16).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(a.th, "This PDF has no table of contents.")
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
	material.List(a.th, &b.tocList).Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		it := items[i]
		c := &b.tocClicks[i]
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 5, Bottom: 5, Left: unit.Dp(12 + 14*min(it.Depth, 6)), Right: 10}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							l := material.Body2(a.th, it.Title)
							l.MaxLines = 2
							if i == active {
								l.Color = pal.accent
							}
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if it.Page < 0 {
								return layout.Dimensions{}
							}
							l := material.Caption(a.th, "  "+strconv.Itoa(it.Page+1))
							l.Color = pal.barMuted
							return l.Layout(gtx)
						}),
					)
				})
			call := m.Stop()
			if c.Hovered() || i == active {
				paint.FillShape(gtx.Ops, pal.hover, clip.Rect{Max: dims.Size}.Op())
			}
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			return dims
		})
	})
	return layout.Dimensions{Size: size}
}

func (a *App) layoutFlash(gtx layout.Context, pal palette) {
	if a.errMsg == "" {
		return
	}
	if gtx.Now.After(a.errUntil) {
		a.errMsg = ""
		return
	}
	gtx.Execute(op.InvalidateCmd{At: a.errUntil})
	layout.S.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(20).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, a.errMsg)
				l.Color = rgb(0xffffff)
				return l.Layout(gtx)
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
