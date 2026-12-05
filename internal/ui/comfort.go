package ui

import (
	"context"
	"fmt"
	"image"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/dict"
	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/speech"
	"github.com/sneto/reader/internal/textproc"
)

// comfortUI is the per-book state of links, read-aloud and lookups.
type comfortUI struct {
	lang     string // detected book language ("" until known)
	langDone bool

	// link previews
	previewMu  sync.Mutex
	previews   map[previewKey]*previewImg
	previewTag tag
	previewWG  sync.WaitGroup // preview renders in flight (they use the document)
	hoverSeen  pdf.Link       // link the preview timer is running for
	hoverAt    time.Time      // when the pointer arrived on it

	// read-aloud
	narr                                                          *speech.Narrator
	src                                                           *bookSpeech
	sentCh                                                        chan speech.Ref
	stopCh                                                        chan error
	paused                                                        bool       // stopped by the user, can resume at cur
	cur                                                           speech.Ref // last sentence started
	active                                                        bool       // controls bar visible
	follow                                                        bool       // scroll to keep the sentence visible
	btnPrev, btnPlay, btnNext, btnSlower, btnFaster, btnCloseNarr widget.Clickable
	barTag                                                        tag

	// dictionary
	btnDefine  widget.Clickable
	defWord    string
	defAnchor  image.Rectangle
	defBusy    bool
	defEntries []dict.Entry
	defSource  string
	defErr     string
	defCh      chan defResult
	defList    widget.List
	defTag     tag
	defCancel  context.CancelFunc
}

type previewKey struct {
	page int
	y    int // y in 1/100 of the page
}

type previewImg struct {
	op    paint.ImageOp
	size  image.Point
	ready bool
}

type defResult struct {
	word    string
	entries []dict.Entry
	source  string
	err     error
}

// dictionaries are loaded once per process (StarDict indexes are lazy).
var (
	dictOnce sync.Once
	dicts    []dict.Dictionary
)

func loadDicts() []dict.Dictionary {
	dictOnce.Do(func() {
		offline, _ := dict.LoadStarDicts(dict.StarDictDirs())
		dicts = append(offline, &dict.Wiktionary{})
	})
	return dicts
}

// bookLang detects the book's language from a few pages of text, once.
func (a *App) bookLang() string {
	c := &a.book.comfort
	if c.langDone {
		return c.lang
	}
	c.langDone = true
	v := a.book.viewer
	var sample strings.Builder
	start := max(0, v.CurrentPage()-1)
	for p := start; p < min(start+4, a.book.doc.PageCount()) && sample.Len() < 6000; p++ {
		if l := v.TextLayout(p); l != nil {
			sample.WriteString(l.Text(0, len(l.Chars)))
			sample.WriteByte(' ')
		}
	}
	c.lang = textproc.DetectLanguage(sample.String())
	return c.lang
}

// invalidate asks for a new frame (safe without a window, as in tests).
func (a *App) invalidate() {
	if a.w != nil {
		a.w.Invalidate()
	}
}

// ---------------------------------------------------------------- links

func (a *App) openLink(l pdf.Link) {
	b := a.book
	if l.Internal() {
		b.viewer.JumpTo(l.Page, l.Y)
		return
	}
	u, err := url.Parse(l.URI)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto") {
		a.flash("Not opening this link: " + l.URI)
		return
	}
	a.flash("Opening " + u.Host + " in your browser…")
	go func() {
		if err := exec.Command("xdg-open", l.URI).Run(); err != nil {
			a.msgCh <- "Could not open the link: " + err.Error()
			a.invalidate()
		}
	}()
}

// preview returns the rendered destination of an internal link, starting
// the render in the background on first request.
func (a *App) preview(l pdf.Link) (*previewImg, bool) {
	c := &a.book.comfort
	y := l.Y
	if y < 0 {
		y = 0
	}
	key := previewKey{l.Page, int(y * 100)}
	c.previewMu.Lock()
	defer c.previewMu.Unlock()
	if c.previews == nil {
		c.previews = map[previewKey]*previewImg{}
	}
	if p := c.previews[key]; p != nil {
		return p, p.ready
	}
	p := &previewImg{}
	c.previews[key] = p
	doc, theme, w := a.book.doc, a.theme(), a.w
	st := a.book.r.Style()
	c.previewWG.Add(1)
	go func() {
		defer c.previewWG.Done()
		crop := st.PageCrop(l.Page)
		if crop == (pdf.Crop{}) {
			crop = pdf.Crop{X0: 0, Y0: 0, X1: 1, Y1: 1}
		}
		y0 := max(crop.Y0, y-0.02)
		y1 := min(crop.Y1, y0+0.3)
		region := pdf.Crop{X0: crop.X0, Y0: y0, X1: crop.X1, Y1: y1}
		size := doc.PageSize(l.Page)
		dpi := 440 / (size.W * (crop.X1 - crop.X0)) * 72
		img, err := doc.Render(l.Page, dpi, region)
		if err != nil {
			return
		}
		imgproc.ApplyTheme(img, theme)
		c.previewMu.Lock()
		p.op, p.size, p.ready = paint.NewImageOp(img), img.Bounds().Size(), true
		c.previewMu.Unlock()
		w.Invalidate()
	}()
	return p, false
}

// layoutLinkPreview shows where a hovered link leads.
func (a *App) layoutLinkPreview(gtx layout.Context, pal palette) {
	b := a.book
	c := &b.comfort
	l, at, _, ok := b.viewer.HoverLink()
	if !ok || b.ann.popup != popupNone || c.defWord != "" {
		c.hoverSeen = pdf.Link{}
		return
	}
	// Show the preview only after the pointer rests on the link a moment.
	const delay = 350 * time.Millisecond
	if c.hoverSeen != l {
		c.hoverSeen, c.hoverAt = l, gtx.Now
	}
	if due := c.hoverAt.Add(delay); gtx.Now.Before(due) {
		gtx.Execute(op.InvalidateCmd{At: due})
		return
	}

	m := op.Record(gtx.Ops)
	pg := gtx
	pg.Constraints.Min = image.Point{}
	pg.Constraints.Max.X = min(gtx.Dp(460), gtx.Constraints.Max.X-gtx.Dp(16))
	dims := layout.UniformInset(8).Layout(pg, func(gtx layout.Context) layout.Dimensions {
		if !l.Internal() {
			lbl := material.Body2(a.th, l.URI)
			lbl.Color = pal.barFg
			lbl.MaxLines = 2
			return lbl.Layout(gtx)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Caption(a.th, fmt.Sprintf("Page %d · click to go there, Alt+← to come back", l.Page+1))
				lbl.Color = pal.barMuted
				return layout.Inset{Bottom: 6}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				p, ready := a.preview(l)
				w := gtx.Constraints.Max.X
				if !ready {
					sz := image.Pt(w, w/3)
					paint.FillShape(gtx.Ops, a.theme().Paper(), clip.Rect{Max: sz}.Op())
					return layout.Dimensions{Size: sz}
				}
				s := float32(w) / float32(p.size.X)
				sz := image.Pt(w, int(float32(p.size.Y)*s))
				defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
				t := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(s, s))).Push(gtx.Ops)
				p.op.Add(gtx.Ops)
				paint.PaintOp{}.Add(gtx.Ops)
				t.Pop()
				return layout.Dimensions{Size: sz}
			}),
		)
	})
	call := m.Stop()

	pos := at.Add(image.Pt(-dims.Size.X/3, gtx.Dp(22)))
	if pos.Y+dims.Size.Y > gtx.Constraints.Max.Y-8 {
		pos.Y = at.Y - dims.Size.Y - gtx.Dp(12)
	}
	pos.X = clampInt(pos.X, 8, gtx.Constraints.Max.X-dims.Size.X-8)
	pos.Y = clampInt(pos.Y, 8, gtx.Constraints.Max.Y-dims.Size.Y-8)
	defer op.Offset(pos).Push(gtx.Ops).Pop()
	elevate(gtx, pal, image.Rectangle{Max: dims.Size}, gtx.Dp(8), elevPopover)
	paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
	// The preview is informational: let pointer events pass through it.
	pass := pointer.PassOp{}.Push(gtx.Ops)
	call.Add(gtx.Ops)
	pass.Pop()
}

// ---------------------------------------------------------------- read-aloud

// bookSpeech feeds sentences of the open book to the narrator. It is used
// from the narrator's goroutine.
type bookSpeech struct {
	v     *Viewer
	pages int
	mu    sync.Mutex
	sents map[int][]textproc.Sentence
	runes map[int][]rune
}

func (s *bookSpeech) page(p int) ([]rune, []textproc.Sentence) {
	s.mu.Lock()
	if r, ok := s.runes[p]; ok {
		sents := s.sents[p]
		s.mu.Unlock()
		return r, sents
	}
	s.mu.Unlock()
	// Extract outside the lock: it may wait for PDFium.
	r := s.raw(p)
	// Don't read running headers and page numbers aloud: blank them out
	// (with spaces, so character positions stay valid for highlighting).
	spoken := append([]rune(nil), r...)
	if end, key := headerLine(r); key != "" {
		if _, prev := headerLine(s.raw(p - 1)); prev == key {
			blank(spoken, 0, end)
		} else if _, next := headerLine(s.raw(p + 1)); next == key {
			blank(spoken, 0, end)
		}
	}
	blankPageNumbers(spoken, p+1)
	sents := textproc.Sentences(spoken)
	s.mu.Lock()
	if s.sents == nil || len(s.sents) > 20 {
		s.sents, s.runes = map[int][]textproc.Sentence{}, map[int][]rune{}
	}
	s.runes[p], s.sents[p] = r, sents
	s.mu.Unlock()
	return r, sents
}

// raw returns the characters of page p (nil outside the book).
func (s *bookSpeech) raw(p int) []rune {
	if p < 0 || p >= s.pages {
		return nil
	}
	l := s.v.TextLayout(p)
	if l == nil {
		return nil
	}
	r := make([]rune, len(l.Chars))
	for i, c := range l.Chars {
		r[i] = c.R
	}
	return r
}

// headerLine returns where the first line of a page ends and a key that is
// equal for running headers repeated on neighboring pages ("" when the
// line doesn't look like a header).
func headerLine(r []rune) (end int, key string) {
	end = len(r)
	for i, c := range r {
		if c == '\n' {
			end = i + 1
			break
		}
	}
	if end > 120 || end == len(r) {
		return 0, ""
	}
	var b strings.Builder
	for _, c := range r[:end] {
		if unicode.IsLetter(c) {
			b.WriteRune(unicode.ToLower(c))
		}
	}
	if b.Len() < 4 {
		return 0, ""
	}
	return end, b.String()
}

// blankPageNumbers blanks the page number at the start or end of the page
// text: a number that is alone on its line, or equal to the page's own
// number. Numbers that are part of the text ("3 de julho", "em 1984") stay.
func blankPageNumbers(r []rune, pageNum int) {
	isNum := func(i, j int) bool {
		if i >= j || j-i > 4 {
			return false
		}
		for _, c := range r[i:j] {
			if !unicode.IsDigit(c) {
				return false
			}
		}
		if string(r[i:j]) == strconv.Itoa(pageNum) {
			return true
		}
		// Alone on its line, and short: 4-digit numbers alone on a line are
		// more often years ("1984") than page numbers, and real 4-digit
		// page numbers are caught by the comparison above.
		if j-i > 3 {
			return false
		}
		before, after := i-1, j
		for before >= 0 && (r[before] == ' ' || r[before] == '\t') {
			before--
		}
		for after < len(r) && (r[after] == ' ' || r[after] == '\t') {
			after++
		}
		lineStart := before < 0 || r[before] == '\n' || r[before] == '\r'
		lineEnd := after >= len(r) || r[after] == '\n' || r[after] == '\r'
		return lineStart && lineEnd
	}
	// leading: skip blanks, take the digits, require whitespace after
	i := 0
	for i < len(r) && unicode.IsSpace(r[i]) {
		i++
	}
	j := i
	for j < len(r) && unicode.IsDigit(r[j]) {
		j++
	}
	if j < len(r) && unicode.IsSpace(r[j]) && isNum(i, j) {
		blank(r, i, j)
	}
	// trailing
	e := len(r)
	for e > 0 && unicode.IsSpace(r[e-1]) {
		e--
	}
	b := e
	for b > 0 && unicode.IsDigit(r[b-1]) {
		b--
	}
	if (b == 0 || unicode.IsSpace(r[b-1])) && isNum(b, e) {
		blank(r, b, e)
	}
}

func blank(r []rune, i, j int) {
	for k := i; k < j && k < len(r); k++ {
		r[k] = ' '
	}
}

func (s *bookSpeech) Text(ref speech.Ref) string {
	r, _ := s.page(ref.Page)
	if ref.End > len(r) {
		return ""
	}
	return textproc.Clean(r, ref.Start, ref.End)
}

func (s *bookSpeech) Next(ref speech.Ref) (speech.Ref, bool) {
	_, sents := s.page(ref.Page)
	for _, x := range sents {
		if x.Start >= ref.End {
			return speech.Ref{Page: ref.Page, Start: x.Start, End: x.End}, true
		}
	}
	for p := ref.Page + 1; p < s.pages && p < ref.Page+300; p++ { // skip pages without text
		if _, sents := s.page(p); len(sents) > 0 {
			return speech.Ref{Page: p, Start: sents[0].Start, End: sents[0].End}, true
		}
	}
	return speech.Ref{}, false
}

// Prev returns the sentence before ref.
func (s *bookSpeech) Prev(ref speech.Ref) (speech.Ref, bool) {
	_, sents := s.page(ref.Page)
	for i := len(sents) - 1; i >= 0; i-- {
		if sents[i].End <= ref.Start {
			return speech.Ref{Page: ref.Page, Start: sents[i].Start, End: sents[i].End}, true
		}
	}
	for p := ref.Page - 1; p >= 0 && p > ref.Page-300; p-- {
		if _, sents := s.page(p); len(sents) > 0 {
			x := sents[len(sents)-1]
			return speech.Ref{Page: p, Start: x.Start, End: x.End}, true
		}
	}
	return speech.Ref{}, false
}

// firstFrom returns the first sentence that starts at or after char k of
// page p (or later pages).
func (s *bookSpeech) firstFrom(p, k int) (speech.Ref, bool) {
	_, sents := s.page(p)
	for _, x := range sents {
		if x.End > k {
			return speech.Ref{Page: p, Start: x.Start, End: x.End}, true
		}
	}
	return s.Next(speech.Ref{Page: p, Start: 1 << 30, End: 1 << 30})
}

func (a *App) narrator() *speech.Narrator {
	b := a.book
	c := &b.comfort
	if c.narr != nil {
		return c.narr
	}
	eng, err := speech.DefaultEngine(textproc.VoiceFor)
	if err != nil {
		a.flash(err.Error())
		return nil
	}
	c.sentCh = make(chan speech.Ref, 8)
	c.stopCh = make(chan error, 1)
	c.src = &bookSpeech{v: b.viewer, pages: b.doc.PageCount()}
	c.narr = &speech.Narrator{Engine: eng, Lang: a.bookLang()}
	c.narr.SetRate(a.prefs.SpeechRate)
	sentCh, stopCh, w := c.sentCh, c.stopCh, a.w
	c.narr.OnSentence = func(r speech.Ref) {
		select {
		case sentCh <- r:
		default:
		}
		w.Invalidate()
	}
	c.narr.OnStop = func(err error) {
		select {
		case stopCh <- err:
		default:
		}
		w.Invalidate()
	}
	return c.narr
}

// startReading reads from the selection, or from the top of the view.
func (a *App) startReading() {
	b := a.book
	n := a.narrator()
	if n == nil {
		return
	}
	c := &b.comfort
	v := b.viewer
	var from speech.Ref
	var ok bool
	if rs := a.selectionRanges(); len(rs) > 0 {
		from, ok = c.src.firstFrom(rs[0].Page, rs[0].Start)
		a.clearSelection()
	} else if c.paused {
		from, ok = c.cur, true
	} else if blk, has := a.reflowTopBlock(); b.reflow.on && has && len(blk.Spans) > 0 {
		// reflow: the first paragraph on screen, not the top of its page
		from, ok = c.src.firstFrom(blk.Spans[0].Page, blk.Spans[0].Start)
	} else {
		page := v.CurrentPage()
		k := 0
		if l := v.TextLayout(page); l != nil {
			_, _, y, _ := v.toPage(f32.Pt(float32(v.viewSize.X)/2, 0), v.r.Style(), page)
			for i, ch := range l.Chars {
				if !ch.Box.Empty() && ch.Box.Y0 >= y {
					k = i
					break
				}
			}
		}
		from, ok = c.src.firstFrom(page, k)
	}
	if !ok {
		a.flash("No text to read here.")
		return
	}
	c.paused, c.active, c.follow, c.cur = false, true, true, from
	a.startNarrator(from)
}

// startNarrator (re)starts reading at r. Stop inside Start delivers the old
// run's OnStop before returning, so draining afterwards leaves no stale
// "stopped" message that would hide the controls of the new run.
func (a *App) startNarrator(r speech.Ref) {
	c := &a.book.comfort
	c.narr.Stop()
	for len(c.stopCh) > 0 {
		<-c.stopCh
	}
	c.narr.Start(c.src, r)
}

func (a *App) pauseReading() {
	c := &a.book.comfort
	if c.narr != nil && c.narr.Playing() {
		c.narr.Stop()
		c.paused = true
	}
}

func (a *App) toggleReading() {
	c := &a.book.comfort
	if c.narr != nil && c.narr.Playing() {
		a.pauseReading()
	} else {
		a.startReading()
	}
}

func (a *App) stepReading(dir int) {
	c := &a.book.comfort
	if c.src == nil {
		return
	}
	var r speech.Ref
	var ok bool
	if dir > 0 {
		r, ok = c.src.Next(c.cur)
	} else {
		r, ok = c.src.Prev(c.cur)
	}
	if !ok {
		return
	}
	c.cur, c.paused, c.follow = r, false, true
	a.startNarrator(r)
}

func (a *App) setRate(r float64) {
	c := &a.book.comfort
	a.prefs.SpeechRate = min(max(r, 0.5), 3)
	a.markDirty()
	if c.narr != nil {
		c.narr.SetRate(a.prefs.SpeechRate)
	}
}

func (a *App) closeReading() {
	c := &a.book.comfort
	if c.narr != nil {
		c.narr.Stop()
	}
	c.active, c.paused = false, false
	a.book.viewer.SetSpeaking(false, 0, 0, 0)
}

// pollReading applies narrator events on the UI goroutine.
func (a *App) pollReading() {
	c := &a.book.comfort
	if c.sentCh == nil {
		return
	}
	for {
		select {
		case r := <-c.sentCh:
			c.cur = r
			a.book.viewer.SetSpeaking(true, r.Page, r.Start, r.End)
			if c.follow {
				a.book.viewer.ShowRange(r.Page, r.Start, r.End)
				a.reflowFollow(r.Page, r.Start)
			}
			continue
		case err := <-c.stopCh:
			if err != nil {
				a.flash("Read aloud stopped: " + err.Error())
				c.paused = true // the controls stay so the user can retry
			}
			if !c.paused && err == nil {
				// reached the end of the book
				c.active = false
				a.book.viewer.SetSpeaking(false, 0, 0, 0)
			}
			continue
		default:
		}
		return
	}
}

// reflowFollow keeps the sentence being read on screen in reflow mode:
// when its paragraph is above the screen or at its bottom edge, the text
// scrolls to put that paragraph at the top.
func (a *App) reflowFollow(page, k int) {
	u := &a.book.reflow
	if !u.on || u.building {
		return
	}
	i := reflowBlockOf(u.blocks, page, k)
	if i < 0 {
		return
	}
	pos := u.list.Position
	if i < pos.First || i > pos.First+max(0, pos.Count-2) {
		a.reflowShow(i)
	}
}

func (a *App) handleReadingClicks(gtx layout.Context) {
	c := &a.book.comfort
	if c.btnPlay.Clicked(gtx) {
		a.toggleReading()
	}
	if c.btnPrev.Clicked(gtx) {
		a.stepReading(-1)
	}
	if c.btnNext.Clicked(gtx) {
		a.stepReading(1)
	}
	if c.btnSlower.Clicked(gtx) {
		a.setRate(a.prefs.SpeechRate - 0.1)
	}
	if c.btnFaster.Clicked(gtx) {
		a.setRate(a.prefs.SpeechRate + 0.1)
	}
	if c.btnCloseNarr.Clicked(gtx) {
		a.closeReading()
	}
}

// layoutReadingBar is the floating read-aloud control bar.
func (a *App) layoutReadingBar(gtx layout.Context, pal palette) {
	c := &a.book.comfort
	if !c.active {
		return
	}
	playing := c.narr != nil && c.narr.Playing()
	m := op.Record(gtx.Ops)
	pg := gtx
	pg.Constraints.Min = image.Point{}
	dims := layout.UniformInset(6).Layout(pg, func(gtx layout.Context) layout.Dimensions {
		play := icPlay
		if playing {
			play = icPause
		}
		engine := ""
		if c.narr != nil {
			engine = c.narr.Engine.Name()
		}
		// Media icons from the app's icon set: "✕" has no glyph in the
		// bundled fonts (it drew an empty box) and ⏮/⏭ came from the
		// emoji font as filled squares unlike every other control.
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(a.iconButton(&c.btnPrev, icPrev, false, pal)),
			layout.Rigid(a.iconButton(&c.btnPlay, play, true, pal)),
			layout.Rigid(a.iconButton(&c.btnNext, icNext, false, pal)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(a.flatButton(&c.btnSlower, "−", false, pal)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, fmt.Sprintf("%.1f×", a.prefs.SpeechRate))
				l.Color = pal.barFg
				return l.Layout(gtx)
			}),
			layout.Rigid(a.flatButton(&c.btnFaster, "+", false, pal)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, engine)
				l.Color = pal.barMuted
				return l.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Width: 4}.Layout),
			layout.Rigid(a.iconButton(&c.btnCloseNarr, icClose, false, pal)),
		)
	})
	call := m.Stop()
	at := image.Pt((gtx.Constraints.Max.X-dims.Size.X)/2, gtx.Constraints.Max.Y-dims.Size.Y-gtx.Dp(bottomBarH+16))
	defer op.Offset(at).Push(gtx.Ops).Pop()
	r := gtx.Dp(12)
	elevate(gtx, pal, image.Rectangle{Max: dims.Size}, r, elevPopover)
	paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Op(gtx.Ops))
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.barTag)
	area.Pop()
	call.Add(gtx.Ops)
}

// ---------------------------------------------------------------- dictionary

// selectionWord returns the selected text when it is short enough to look up.
func (a *App) selectionWord() string {
	t := strings.TrimSpace(a.selectionText())
	if t == "" || len(strings.Fields(t)) > 3 || len([]rune(t)) > 60 {
		return ""
	}
	return t
}

func (a *App) define(word string, anchor image.Rectangle) {
	b := a.book
	c := &b.comfort
	if c.defCancel != nil {
		c.defCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	c.defCancel = cancel
	c.defWord, c.defAnchor, c.defBusy = word, anchor, true
	c.defEntries, c.defSource, c.defErr = nil, "", ""
	c.defList.Axis = layout.Vertical
	// A fresh channel per lookup: a cancelled older lookup can never fill
	// the buffer the newer result needs.
	c.defCh = make(chan defResult, 1)
	lang := a.bookLang()
	ch, invalidate, ds := c.defCh, a.invalidate, loadDicts()
	go func() {
		entries, source, err := dict.Lookup(ctx, ds, word, lang)
		ch <- defResult{word, entries, source, err} // buffered, never blocks
		invalidate()
	}()
}

func (a *App) closeDefinition() {
	c := &a.book.comfort
	if c.defCancel != nil {
		c.defCancel()
		c.defCancel = nil
	}
	c.defWord = ""
}

func (a *App) pollDefinition() {
	c := &a.book.comfort
	if c.defCh == nil {
		return
	}
	select {
	case r := <-c.defCh:
		if r.word != c.defWord {
			return // an older lookup
		}
		c.defBusy = false
		c.defEntries, c.defSource = r.entries, r.source
		if r.err != nil {
			c.defErr = r.err.Error()
		}
	default:
	}
}

func (a *App) layoutDefinition(gtx layout.Context, pal palette) {
	c := &a.book.comfort
	if c.defWord == "" {
		return
	}
	// click outside closes
	scrim := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.defTag)
	scrim.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.defTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			a.closeDefinition()
			return
		}
	}

	w := min(gtx.Dp(420), gtx.Constraints.Max.X-gtx.Dp(24))
	maxH := min(gtx.Dp(360), gtx.Constraints.Max.Y-gtx.Dp(24))
	m := op.Record(gtx.Ops)
	cg := gtx
	cg.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, maxH)}
	dims := layout.UniformInset(14).Layout(cg, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.H6(a.th, c.defWord)
				l.Color = pal.barFg
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				msg := ""
				switch {
				case c.defBusy:
					msg = "Looking up…"
				case c.defErr != "" && len(c.defEntries) == 0:
					msg = "Lookup failed: " + c.defErr
				case len(c.defEntries) == 0:
					msg = "No definition found."
				default:
					msg = "From " + c.defSource
				}
				l := material.Caption(a.th, msg)
				l.Color = pal.barMuted
				return layout.Inset{Bottom: 8}.Layout(gtx, l.Layout)
			}),
			// Rigid: the card is as tall as its definitions (up to maxH,
			// then the list scrolls), not always maxH.
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return material.List(a.th, &c.defList).Layout(gtx, len(c.defEntries), func(gtx layout.Context, i int) layout.Dimensions {
					e := c.defEntries[i]
					var children []layout.FlexChild
					label := e.PartOfSpeech
					if e.Language != "" && !strings.EqualFold(e.LangCode, a.bookLang()) {
						// a definition from another language than the book's
						label = strings.TrimPrefix(e.Language+" · "+label, " · ")
					}
					if label != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(a.th, strings.ToUpper(label))
							l.Color = pal.accent
							return layout.Inset{Top: 4, Bottom: 2}.Layout(gtx, l.Layout)
						}))
					}
					for j, d := range e.Definitions {
						j, d := j, d
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Body2(a.th, fmt.Sprintf("%d. %s", j+1, d))
							l.Color = pal.barFg
							return layout.Inset{Bottom: 3}.Layout(gtx, l.Layout)
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			}),
		)
	})
	call := m.Stop()

	at := image.Pt(c.defAnchor.Min.X, c.defAnchor.Max.Y+gtx.Dp(10))
	if at.Y+dims.Size.Y > gtx.Constraints.Max.Y-8 {
		at.Y = c.defAnchor.Min.Y - dims.Size.Y - gtx.Dp(10)
	}
	at.X = clampInt(at.X, 8, gtx.Constraints.Max.X-dims.Size.X-8)
	at.Y = clampInt(at.Y, 8, gtx.Constraints.Max.Y-dims.Size.Y-8)
	defer op.Offset(at).Push(gtx.Ops).Pop()
	r := gtx.Dp(10)
	elevate(gtx, pal, image.Rectangle{Max: dims.Size}, r, elevPopover)
	paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Op(gtx.Ops))
	card := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &c.defList) // clicks on the card don't close it
	card.Pop()
	call.Add(gtx.Ops)
}
