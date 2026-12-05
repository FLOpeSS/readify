package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/ocr"
	"github.com/sneto/reader/internal/reflow"
)

// ocrJob is a running OCR of one book. Only one runs at a time; it keeps
// running when the book is closed.
type ocrJob struct {
	path    string // original file
	bookID  int64
	title   string
	started time.Time
	cancel  context.CancelFunc
	done    chan error
	pages   int          // in the book
	pagesOK atomic.Int32 // pages recognized so far
}

// ocrUI is the per-book scan state.
type ocrUI struct {
	isCopy    bool     // the document shown is the searchable copy
	scanned   bool     // the book looks scanned (and has no copy)
	ocrText   bool     // a scan whose text came from an earlier OCR (may be poor)
	noticeOff bool     // the ocrText notice was dismissed for this book
	installed bool     // OCR tools and a language pack are available
	langs     []string // Tesseract languages to use (found off the UI thread)
	checkCh   chan scanCheck
	btnOCR    widget.Clickable
	btnHint   widget.Clickable
	btnStop   widget.Clickable
	btnRedo   widget.Clickable
	btnPages  widget.Clickable
	btnClose  widget.Clickable
	bannerTag tag
	bannerH   int // px the banner took below the top bar when last shown (with its margin)
}

type scanCheck struct {
	scanned, ocrText, installed bool
	langs                       []string
}

// openSource returns the file to open for path: its searchable copy when
// one exists.
func openSource(path string) (string, bool) {
	if p, ok := ocr.CopyFor(path); ok {
		return p, true
	}
	return path, false
}

// checkScanned starts the background check whether the open book is a
// scan. It uses the document, so closeBook waits for it (bgWG).
func (a *App) checkScanned() {
	b := a.book
	if b.ocr.isCopy {
		return
	}
	b.ocr.checkCh = make(chan scanCheck, 1)
	ch, doc, inv := b.ocr.checkCh, b.doc, a.invalidate
	b.bgWG.Add(1)
	go func() {
		defer b.bgWG.Done()
		r := scanCheck{scanned: ocr.NeedsOCR(doc)}
		if !r.scanned {
			r.ocrText = ocr.ScannedWithText(doc)
		}
		if r.scanned || r.ocrText {
			langs, err := ocr.Languages() // runs tesseract once, off the UI thread
			r.installed, r.langs = err == nil, langs
		}
		ch <- r
		inv()
	}()
}

// startOCR makes a searchable copy; redo reads a scan's text again,
// replacing the text layer it came with.
func (a *App) startOCR(redo bool) {
	b := a.book
	if a.ocrJob != nil {
		a.flash("Text recognition is already running for “" + a.ocrJob.title + "”.")
		return
	}
	langs := b.ocr.langs
	if len(langs) == 0 {
		a.flash(ocr.ErrNotInstalled.Error())
		return
	}
	st, err := os.Stat(b.doc.Path)
	if err != nil {
		a.flash(err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &ocrJob{path: b.doc.Path, bookID: b.id, title: b.title, started: time.Now(), cancel: cancel, done: make(chan error, 1), pages: b.doc.PageCount()}
	a.ocrJob = job
	dst := ocr.CopyPath(job.path, st.Size(), st.ModTime())
	inv := a.invalidate
	go func() {
		run := ocr.Run
		if redo {
			run = ocr.Redo
		}
		err := run(ctx, job.path, dst, langs, func(n int) { job.pagesOK.Store(int32(n)) })
		if err == nil {
			ocr.PruneOld(job.path, dst) // copies of older versions of this file
			// The book now opens from the copy, with new text: its analysis
			// is made again.
			reflow.DropCache(dst)
			reflow.DropCache(job.path)
		}
		job.done <- err
		inv()
	}()
	inv() // start the elapsed-time ticker
}

// waitOCR waits (bounded) for a cancelled job to clean up its processes.
func (a *App) waitOCR(limit time.Duration) {
	if j := a.ocrJob; j != nil {
		select {
		case <-j.done:
		case <-time.After(limit):
		}
	}
}

// reopenFromCopy reopens the open book from its new searchable copy, at
// the same place, once the user isn't in the middle of writing a note.
func (a *App) reopenFromCopy() {
	b := a.book
	if a.reopen == "" || b == nil || b.doc.Path != a.reopen {
		a.reopen = ""
		return
	}
	if b.ann.noteFor != 0 {
		return // try again after the note is saved or cancelled
	}
	path := a.reopen
	a.reopen = ""
	page, frac := b.viewer.Position()
	a.closeBook() // saves position, notes and reflow mode
	a.openAt(path, -1)
	if a.book != nil {
		a.book.viewer.SetPosition(page, frac)
	}
}

// pollOCR finishes a completed job: the book is reopened from its
// searchable copy (at the same place) and re-indexed.
func (a *App) pollOCR(gtx layout.Context) {
	if b := a.book; b != nil && b.ocr.checkCh != nil {
		select {
		case r := <-b.ocr.checkCh:
			b.ocr.scanned, b.ocr.ocrText, b.ocr.installed, b.ocr.langs = r.scanned, r.ocrText, r.installed, r.langs
			if r.ocrText {
				b.viewer.Scanned = true // snap highlights to the printed words
			}
			b.ocr.checkCh = nil
		default:
		}
	}
	if a.reopen != "" {
		a.reopenFromCopy()
	}
	job := a.ocrJob
	if job == nil {
		return
	}
	select {
	case err := <-job.done:
		a.ocrJob = nil
		switch {
		case errors.Is(err, context.Canceled):
			a.flash("Text recognition cancelled.")
		case err != nil:
			a.flash("Text recognition failed: " + err.Error())
		default:
			if job.bookID != 0 {
				a.lib.Reindex(job.bookID)
			}
			a.reopen = job.path
			a.reopenFromCopy()
			a.flash("Text recognized in “" + job.title + "”: search, Reflow and read aloud use the new text.")
		}
	default:
		// tick the elapsed time
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
	}
}

func (a *App) cancelOCR() {
	if a.ocrJob != nil {
		a.ocrJob.cancel()
	}
}

func (a *App) handleOCRClicks(gtx layout.Context) {
	u := &a.book.ocr
	if u.btnOCR.Clicked(gtx) {
		a.startOCR(false)
	}
	if u.btnRedo.Clicked(gtx) {
		a.startOCR(true)
	}
	if u.btnPages.Clicked(gtx) && a.book.reflow.on {
		a.toggleReflow()
	}
	if u.btnClose.Clicked(gtx) {
		u.noticeOff = true
		a.markDirty()
	}
	if u.btnStop.Clicked(gtx) {
		a.cancelOCR()
	}
	if u.btnHint.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(ocr.InstallHint))})
		a.flash("Copied: " + ocr.InstallHint)
	}
}

// ocrBanner reports whether the scan banner shows, and why: text
// recognition running for this book, or (in Reflow) the old-OCR notice.
func (a *App) ocrBanner() (running, poorText, show bool) {
	b := a.book
	u := &b.ocr
	running = a.ocrJob != nil && a.ocrJob.path == b.doc.Path
	// The old-OCR notice shows in Reflow, where its mistakes are on screen;
	// page mode shows the pages themselves.
	poorText = u.ocrText && !u.isCopy && !u.noticeOff && b.reflow.on
	return running, poorText, running || u.scanned || poorText
}

// noteInText reports whether the banner is the old-OCR notice in Reflow,
// which sits in the text above where reading started rather than over it.
func (a *App) noteInText() bool {
	running, poorText, _ := a.ocrBanner()
	return poorText && !running
}

// ocrBannerCovers reports whether the banner takes room below the top bar
// now (Reflow keeps its text clear of it).
func (a *App) ocrBannerCovers() bool {
	if _, _, show := a.ocrBanner(); !show {
		return false
	}
	if !a.noteInText() {
		return true
	}
	u := &a.book.reflow
	if u.noteFresh {
		return true
	}
	top, ok := reflowBlockTop(u.list.Position, u.heights, u.noteAt)
	return ok && top > a.book.ocr.bannerH // still on screen below the bar
}

// layoutOCRBanner shows the scan notice or the OCR progress at the top of
// the page area.
func (a *App) layoutOCRBanner(gtx layout.Context, pal palette) {
	b := a.book
	u := &b.ocr
	job := a.ocrJob
	running, poorText, show := a.ocrBanner()
	if !show {
		return
	}
	installed := u.installed

	m := op.Record(gtx.Ops)
	pg := gtx
	pg.Constraints.Min = image.Point{}
	pg.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(24), gtx.Dp(760))
	dims := layout.UniformInset(10).Layout(pg, func(gtx layout.Context) layout.Dimensions {
		var msg string
		var buttons []layout.FlexChild
		switch {
		case running:
			msg = "Recognizing the text of this scan… " + ocrProgress(time.Since(job.started), int(job.pagesOK.Load()), job.pages)
			buttons = append(buttons, layout.Rigid(a.flatButton(&u.btnStop, "Cancel", false, pal)))
		case poorText:
			msg = "This text was read from scanned pages when the PDF was made, and it has mistakes. Page view shows the pages as printed."
			if installed {
				buttons = append(buttons, layout.Rigid(a.flatButton(&u.btnRedo, "Read the text again", true, pal)))
			} else {
				buttons = append(buttons, layout.Rigid(a.flatButton(&u.btnHint, "Copy OCR install command", false, pal)))
			}
			buttons = append(buttons,
				layout.Rigid(a.flatButton(&u.btnPages, "Page view", false, pal)),
				layout.Rigid(a.iconButton(&u.btnClose, icClose, false, pal)))
		case !installed:
			msg = "This book is a scan, so its text can't be searched, selected or read aloud. Text recognition needs: " + ocr.InstallHint
			buttons = append(buttons, layout.Rigid(a.flatButton(&u.btnHint, "Copy command", false, pal)))
		default:
			msg = "This book is a scan, so its text can't be searched, selected or read aloud."
			buttons = append(buttons, layout.Rigid(a.flatButton(&u.btnOCR, "Make searchable", true, pal)))
		}
		children := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			s := gtx.Dp(20)
			gtx.Constraints = layout.Exact(image.Pt(s, s))
			d := icScan.Layout(gtx, pal.accent)
			d.Size.X += gtx.Dp(10)
			return d
		}), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(a.th, msg)
			l.Color = pal.barFg
			return l.Layout(gtx)
		}), layout.Rigid(layout.Spacer{Width: 10}.Layout)}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, append(children, buttons...)...)
	})
	call := m.Stop()
	u.bannerH = gtx.Dp(12) + dims.Size.Y
	at := image.Pt((gtx.Constraints.Max.X-dims.Size.X)/2, gtx.Dp(topBarH+12))
	if a.noteInText() {
		// above the paragraph reading started at, moving with the text
		r := &b.reflow
		r.noteFresh = false
		top, ok := reflowBlockTop(r.list.Position, r.heights, r.noteAt)
		if !ok || top < gtx.Dp(topBarH) {
			return // scrolled away (or off below)
		}
		at.Y = top - dims.Size.Y
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	r := gtx.Dp(12)
	elevate(gtx, pal, image.Rectangle{Max: dims.Size}, r, elevCard)
	paint.FillShape(gtx.Ops, pal.line, clip.UniformRRect(image.Rectangle{Max: dims.Size}.Inset(-1), r+1).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Op(gtx.Ops))
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.bannerTag)
	area.Pop()
	call.Add(gtx.Ops)
}

// ocrProgress tells how far text recognition is: "page 120 of 554 · about
// 9 min left". Until enough pages are done to know the rate, it shows the
// time so far instead of a guess.
func ocrProgress(elapsed time.Duration, done, total int) string {
	el := elapsed.Round(time.Second)
	clock := fmt.Sprintf("%d:%02d", int(el.Minutes()), int(el.Seconds())%60)
	switch {
	case done <= 0 || total <= 0:
		return clock
	case done >= total:
		return fmt.Sprintf("page %d of %d · finishing", total, total)
	case done < max(5, total/50): // the first pages finish together
		return fmt.Sprintf("page %d of %d · %s", done, total, clock)
	}
	left := elapsed * time.Duration(total-done) / time.Duration(done)
	return fmt.Sprintf("page %d of %d · %s", done, total, timeLeft(left))
}

// timeLeft is a rough remaining time: "about 9 min left".
func timeLeft(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute) // rounded up
	switch {
	case d < time.Minute:
		return "less than a minute left"
	case m < 60:
		return fmt.Sprintf("about %d min left", m)
	case m%60 == 0:
		return fmt.Sprintf("about %d h left", m/60)
	}
	return fmt.Sprintf("about %d h %d min left", m/60, m%60)
}
