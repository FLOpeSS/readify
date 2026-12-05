package ui

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/covers"
	"github.com/sneto/reader/internal/library"
)

// ---------------------------------------------------------------- covers

// coverCache decodes cover thumbnails in the background and keeps them
// as GPU-ready image ops.
type coverCache struct {
	mu       sync.Mutex
	entries  map[string]*coverEntry
	requests chan string
	onReady  func()
}

type coverEntry struct {
	op      paint.ImageOp
	size    image.Point
	tint    color.NRGBA // the cover's own color, for washes behind it
	ok      bool
	loading bool
	missing bool
}

func newCoverCache(onReady func()) *coverCache {
	c := &coverCache{entries: map[string]*coverEntry{}, requests: make(chan string, 256), onReady: onReady}
	for range 2 {
		go c.loader()
	}
	return c
}

func (c *coverCache) loader() {
	for path := range c.requests {
		img, err := covers.Load(path)
		c.mu.Lock()
		e := c.entries[path]
		e.loading = false
		if err != nil {
			e.missing = true
		} else {
			e.op = paint.NewImageOp(img)
			e.size = img.Bounds().Size()
			e.tint = coverTint(img)
			e.ok = true
		}
		c.mu.Unlock()
		if err == nil {
			c.onReady()
		}
	}
}

// get returns the cover for the given cache path, starting a load if needed.
func (c *coverCache) get(path string) (*coverEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[path]
	if e == nil {
		e = &coverEntry{loading: true}
		c.entries[path] = e
		select {
		case c.requests <- path:
		default:
			delete(c.entries, path) // queue full; retry next frame
			return nil, false
		}
	}
	if !e.ok {
		return nil, false
	}
	return e, true
}

// coverTint is the average color of a cover, brought to a mid lightness
// and a gentle saturation so a black or washed-out cover still gives a
// usable tint.
func coverTint(img image.Image) color.NRGBA {
	b := img.Bounds()
	step := max(1, min(b.Dx(), b.Dy())/40)
	var r, g, bl, n float64
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			fr, fg, fb := float64(cr)/0xffff, float64(cg)/0xffff, float64(cb)/0xffff
			// weigh colorful pixels more than black, white and grey ones
			w := 0.15 + math.Max(fr, math.Max(fg, fb)) - math.Min(fr, math.Min(fg, fb))
			r, g, bl, n = r+fr*w, g+fg*w, bl+fb*w, n+w
		}
	}
	if n == 0 {
		return color.NRGBA{128, 128, 128, 255}
	}
	h, sat, _ := rgbToHSL(r/n, g/n, bl/n)
	sat = math.Min(0.55, math.Max(0.25, sat))
	cr, cg, cb := hslToRGB(h, sat, 0.5)
	return color.NRGBA{uint8(cr*255 + 0.5), uint8(cg*255 + 0.5), uint8(cb*255 + 0.5), 255}
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	d := mx - mn
	if d == 0 {
		return 0, 0, l
	}
	s = d / (1 - math.Abs(2*l-1))
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, l
}

func hslToRGB(h, s, l float64) (r, g, b float64) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return r + m, g + m, b + m
}

// retryMissing forgets covers that did not exist yet (the librarian may
// have generated them since).
func (c *coverCache) retryMissing() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.entries {
		if e.missing {
			delete(c.entries, k)
		}
	}
}

// ---------------------------------------------------------------- view

type card struct {
	click widget.Clickable
	menu  tag // tag for right-click
}

type collRow struct {
	id    int64
	click widget.Clickable
	del   widget.Clickable
}

type folderRow struct {
	path string
	del  widget.Clickable
}

type hitRow struct {
	hit   library.Hit
	click widget.Clickable
	count int // matches on the page (0 = not counted yet, -1 = none found)
}

type menuRow struct {
	collID int64 // 0 = "remove from library"
	click  widget.Clickable
}

// libraryView is the start screen: collections, cover grid and search.
type libraryView struct {
	a      *App
	covers *coverCache
	homeUI

	loadedGen  uint64
	dirty      bool      // reload now (user action)
	reloadDue  time.Time // reload soon (background changes, coalesced)
	addingDir  bool
	lastQuery  string
	menuMember map[int64]bool

	sort     library.Sort
	coll     int64 // selected collection, 0 = all
	books    []library.Book
	missing  map[int64]bool
	cards    map[int64]*card
	colls    []library.Collection
	collRows []*collRow
	folders  []folderRow

	searchEd    widget.Editor
	searchText  string
	searchDue   time.Time
	titleHits   []library.Book
	textHits    []*hitRow
	searchError string

	newCollEd  widget.Editor
	addingColl bool
	btnAll     widget.Clickable
	btnNewColl widget.Clickable
	btnAddDir  widget.Clickable
	btnSort    [3]widget.Clickable

	grid    widget.List
	side    widget.List
	results widget.List

	// right-click menu
	menuBook  int64
	menuAt    image.Point
	menuRows  []*menuRow
	menuScrim tag
	tracker   tag         // pass-through pointer tracker
	pointerAt image.Point // last pointer position in window coordinates

	dirCh chan string
}

func newLibraryView(a *App) *libraryView {
	v := &libraryView{
		a:       a,
		covers:  newCoverCache(a.invalidate),
		cards:   map[int64]*card{},
		missing: map[int64]bool{},
		dirty:   true,
		dirCh:   make(chan string, 1),
	}
	v.searchEd = widget.Editor{SingleLine: true}
	v.newCollEd = widget.Editor{SingleLine: true, Submit: true}
	v.grid.Axis = layout.Vertical
	v.side.Axis = layout.Vertical
	v.results.Axis = layout.Vertical
	return v
}

func (v *libraryView) reload() {
	db := v.a.db
	books, err := db.Books(library.Query{Collection: v.coll, Sort: v.sort})
	if err != nil {
		log.Printf("library: %v", err)
	}
	v.books = books
	v.missing = map[int64]bool{}
	for _, b := range books {
		if _, err := os.Stat(b.Path); err != nil {
			v.missing[b.ID] = true
		}
	}
	v.colls, _ = db.Collections()
	v.collRows = v.collRows[:0]
	for _, c := range v.colls {
		v.collRows = append(v.collRows, &collRow{id: c.ID})
	}
	if v.coll != 0 && !v.hasColl(v.coll) {
		v.coll = 0
	}
	dirs, _ := db.Folders()
	v.folders = v.folders[:0]
	for _, d := range dirs {
		v.folders = append(v.folders, folderRow{path: d})
	}
	v.reloadHome()
	v.covers.retryMissing()
	v.runSearch()
	v.dirty = false
}

func (v *libraryView) hasColl(id int64) bool {
	for _, c := range v.colls {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (v *libraryView) runSearch() {
	q := strings.TrimSpace(v.searchText)
	v.titleHits, v.textHits, v.searchError = nil, nil, ""
	if q == "" {
		v.lastQuery = ""
		return
	}
	var err error
	v.titleHits, err = v.a.db.Books(library.Query{Text: q, Sort: library.SortTitle})
	if err != nil {
		v.searchError = err.Error()
	}
	hits, err := v.a.db.Search(q, 200)
	if err != nil {
		v.searchError = err.Error()
	}
	for _, h := range hits {
		v.textHits = append(v.textHits, &hitRow{hit: h})
	}
	// Jump to the top for a new query, but keep the scroll position when
	// results merely refresh (e.g. more books got indexed).
	if q != v.lastQuery {
		v.lastQuery = q
		v.results.Position = layout.Position{}
	}
}

func (v *libraryView) card(id int64) *card {
	c := v.cards[id]
	if c == nil {
		c = &card{}
		v.cards[id] = c
	}
	return c
}

func (v *libraryView) chooseFolder() {
	go func() {
		out, err := exec.Command("zenity", "--file-selection", "--directory", "--title=Add a folder of books").Output()
		if err != nil {
			v.dirCh <- ""
		} else {
			v.dirCh <- strings.TrimSpace(string(out))
		}
		v.a.invalidate()
	}()
}

// update handles events; call before Layout.
func (v *libraryView) update(gtx layout.Context) {
	a := v.a
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &v.tracker, Kinds: pointer.Move | pointer.Press | pointer.Drag})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			v.pointerAt = e.Position.Round()
		}
	}
	// Background changes (covers, imports, indexing) can arrive many times
	// a second during a big import; batch them into one reload.
	if g := a.lib.Generation(); g != v.loadedGen {
		v.loadedGen = g
		if v.reloadDue.IsZero() {
			v.reloadDue = gtx.Now.Add(400 * time.Millisecond)
		}
	}
	select {
	case d := <-v.dirCh:
		v.addingDir = false
		if d != "" {
			if err := a.db.AddFolder(d); err != nil {
				a.flash("Could not add folder: " + err.Error())
			} else {
				a.lib.Rescan()
				v.dirty = true
			}
		}
	default:
	}

	// search box: debounce typing, so each keystroke doesn't query.
	for {
		ev, ok := v.searchEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			v.searchDue = gtx.Now.Add(180 * time.Millisecond)
		}
	}
	if !v.searchDue.IsZero() {
		if gtx.Now.Before(v.searchDue) {
			gtx.Execute(op.InvalidateCmd{At: v.searchDue})
		} else {
			v.searchDue = time.Time{}
			v.searchText = v.searchEd.Text()
			v.runSearch()
		}
	}

	if v.btnAll.Clicked(gtx) {
		v.coll, v.view = 0, viewAll
		v.dirty = true
	}
	for i := range v.btnSort {
		if v.btnSort[i].Clicked(gtx) {
			v.sort = library.Sort(i)
			v.dirty = true
		}
	}
	for _, r := range v.collRows {
		if r.click.Clicked(gtx) {
			v.coll, v.view = r.id, viewCollection
			v.dirty = true
		}
		if r.del.Clicked(gtx) {
			if err := a.db.DeleteCollection(r.id); err != nil {
				a.flash(err.Error())
			}
			v.dirty = true
		}
	}
	if v.btnNewColl.Clicked(gtx) {
		v.addingColl = true
		v.newCollEd.SetText("")
		gtx.Execute(keyFocus(&v.newCollEd))
	}
	for {
		ev, ok := v.newCollEd.Update(gtx)
		if !ok {
			break
		}
		if s, ok := ev.(widget.SubmitEvent); ok {
			if name := strings.TrimSpace(s.Text); name != "" {
				if id, err := a.db.CreateCollection(name); err != nil {
					a.flash(err.Error())
				} else {
					v.coll = id
				}
			}
			v.addingColl = false
			v.dirty = true
		}
	}
	for i := range v.folders {
		if v.folders[i].del.Clicked(gtx) {
			if err := a.db.RemoveFolder(v.folders[i].path); err != nil {
				a.flash(err.Error())
			}
			v.dirty = true
		}
	}
	if v.btnAddDir.Clicked(gtx) && !v.addingDir {
		v.addingDir = true
		v.chooseFolder()
	}

	open := func(b library.Book, page int) {
		if v.missing[b.ID] {
			a.flash("File not found: " + b.Path)
			return
		}
		a.openAt(b.Path, page)
	}
	for _, b := range v.books {
		c := v.card(b.ID)
		if c.click.Clicked(gtx) {
			open(b, -1)
		}
		v.handleCardMenu(gtx, b.ID, c)
	}
	for _, b := range v.titleHits {
		c := v.card(b.ID)
		if c.click.Clicked(gtx) {
			open(b, -1)
		}
		v.handleCardMenu(gtx, b.ID, c)
	}
	for _, h := range v.textHits {
		if h.click.Clicked(gtx) {
			a.openAt(h.hit.Path, h.hit.Page)
		}
	}

	// context menu
	for _, r := range v.menuRows {
		if !r.click.Clicked(gtx) {
			continue
		}
		if r.collID == 0 {
			if err := a.db.Remove(v.menuBook); err != nil {
				a.flash(err.Error())
			}
		} else if v.menuMember[r.collID] {
			_ = a.db.RemoveFromCollection(v.menuBook, r.collID)
		} else {
			_ = a.db.AddToCollection(v.menuBook, r.collID)
		}
		v.menuBook = 0
		v.dirty = true
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &v.menuScrim, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			v.menuBook = 0
		}
	}

	if !v.reloadDue.IsZero() {
		if gtx.Now.Before(v.reloadDue) {
			gtx.Execute(op.InvalidateCmd{At: v.reloadDue})
		} else {
			v.dirty = true
		}
	}
	if v.dirty {
		v.reloadDue = time.Time{}
		v.reload()
	}
}

func (v *libraryView) handleCardMenu(gtx layout.Context, id int64, c *card) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.menu, Kinds: pointer.Press})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok || !e.Buttons.Contain(pointer.ButtonSecondary) {
			continue
		}
		v.menuBook = id
		// Snapshot memberships once instead of querying every frame.
		v.menuMember = map[int64]bool{}
		ids, _ := v.a.db.BookCollections(id)
		for _, cid := range ids {
			v.menuMember[cid] = true
		}
		v.menuRows = v.menuRows[:0]
		for _, col := range v.colls {
			v.menuRows = append(v.menuRows, &menuRow{collID: col.ID})
		}
		v.menuRows = append(v.menuRows, &menuRow{collID: 0})
		v.menuAt = v.pointerAt
		v.menuSpent = ""
		if b, err := v.a.db.Get(id); err == nil {
			v.menuSpent = v.bookSpent(b.Path)
		}
	}
}

// ---------------------------------------------------------------- layout

func (v *libraryView) layoutCover(gtx layout.Context, pal palette, b library.Book, size image.Point, hovered bool) layout.Dimensions {
	r := gtx.Dp(6)
	elevate(gtx, pal, image.Rectangle{Max: size}, r, elevCard)
	// A faint inside edge keeps light covers from melting into the page.
	defer func() {
		edge := color.NRGBA{A: 26}
		if pal.bg.R < 0x40 {
			edge = color.NRGBA{255, 255, 255, 26}
		}
		paint.FillShape(gtx.Ops, edge, clip.Stroke{Path: clip.UniformRRect(image.Rectangle{Max: size}, r).Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	}()
	defer clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops).Pop()
	e, ok := v.covers.get(covers.Path(b.Path, b.Size, b.ModTime))
	if !ok {
		// Placeholder: colored by title, with the title written on it.
		paint.Fill(gtx.Ops, placeholderColor(b.Title))
		layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Body1(v.a.th, b.Title)
			l.Color = color.NRGBA{255, 255, 255, 230}
			l.MaxLines = 6
			return l.Layout(gtx)
		})
		return layout.Dimensions{Size: size}
	}
	// Fill the card (crop like CSS object-fit: cover).
	s := max(float32(size.X)/float32(e.size.X), float32(size.Y)/float32(e.size.Y))
	off := image.Pt((size.X-int(float32(e.size.X)*s))/2, 0)
	t := op.Affine(f32Affine(off, s)).Push(gtx.Ops)
	e.op.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	t.Pop()
	if v.missing[b.ID] {
		paint.Fill(gtx.Ops, color.NRGBA{A: 140})
	}
	return layout.Dimensions{Size: size}
}

func (v *libraryView) layoutResults(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	cols := v.columns(gtx)
	titleRows := (len(v.titleHits) + cols - 1) / cols

	// Rows: [heading] [title rows...] [heading] [text hits...]
	type row func(gtx layout.Context) layout.Dimensions
	var rows []row
	heading := func(s string) row {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 20, Top: 8, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Subtitle1(a.th, s)
				l.Color = pal.barMuted
				return l.Layout(gtx)
			})
		}
	}
	if v.searchError != "" {
		rows = append(rows, heading("Search failed: "+v.searchError))
	}
	if len(v.titleHits) > 0 {
		rows = append(rows, heading(fmt.Sprintf("Books (%d)", len(v.titleHits))))
		v.keys.cols, v.keys.head, v.keys.list = cols, len(rows), &v.results
		for r := 0; r < titleRows; r++ {
			r := r
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 20, Right: 20, Bottom: cardGap}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					var children []layout.FlexChild
					for c := 0; c < cols; c++ {
						i := r*cols + c
						if i >= len(v.titleHits) {
							break
						}
						if c > 0 {
							children = append(children, layout.Rigid(layout.Spacer{Width: cardGap}.Layout))
						}
						b := v.titleHits[i]
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.layoutCard(gtx, pal, b) }))
					}
					return layout.Flex{}.Layout(gtx, children...)
				})
			})
		}
	}
	switch {
	case len(v.textHits) > 0:
		n := fmt.Sprint(len(v.textHits))
		if len(v.textHits) == 200 {
			n = "200+"
		}
		rows = append(rows, heading("Found in the text ("+n+")"))
		for _, h := range v.textHits {
			h := h
			rows = append(rows, func(gtx layout.Context) layout.Dimensions { return v.layoutHit(gtx, pal, h, true) })
		}
	case len(v.titleHits) == 0:
		msg := "Nothing found."
		if st := a.lib.Status(); st.Busy && st.Phase == "Indexing" {
			msg += " Some books are still being indexed."
		}
		rows = append(rows, heading(msg))
	}
	return material.List(a.th, &v.results).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

// layoutHit draws one full-text result: book and page, then the snippet
// with the matched words highlighted.
func (v *libraryView) layoutHit(gtx layout.Context, pal palette, h *hitRow, showTitle bool) layout.Dimensions {
	return layoutHitRow(gtx, v.a, pal, h, showTitle)
}

func layoutHitRow(gtx layout.Context, a *App, pal palette, h *hitRow, showTitle bool) layout.Dimensions {
	return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return h.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 8, Bottom: 8, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						label := fmt.Sprintf("Page %d", h.hit.Page+1)
						if showTitle {
							label = h.hit.Title + " · " + label
						}
						if h.count > 1 {
							label += fmt.Sprintf(" · %d", h.count)
						}
						l := material.Caption(a.th, label)
						l.Color = pal.accent
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: 2}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSnippet(gtx, a.th, h.hit.Snippet, h.hit.Ranges, pal)
					}),
				)
			})
			call := m.Stop()
			a.hoverFill(gtx, &h.click, image.Rectangle{Max: dims.Size}, gtx.Dp(6), pal)
			call.Add(gtx.Ops)
			return dims
		})
	})
}

// layoutSnippet lays out text word by word, wrapping lines, and paints a
// highlight behind the byte ranges in hl.
func layoutSnippet(gtx layout.Context, th *material.Theme, s string, hl [][2]int, pal palette) layout.Dimensions {
	type piece struct {
		text string
		hi   bool
	}
	// Split into highlighted / plain segments, then into words (keeping the
	// trailing space with each word so spacing survives wrapping).
	var pieces []piece
	pos := 0
	addPlain := func(t string) {
		for t != "" {
			i := strings.IndexByte(t, ' ')
			if i < 0 {
				pieces = append(pieces, piece{t, false})
				return
			}
			pieces = append(pieces, piece{t[:i+1], false})
			t = t[i+1:]
		}
	}
	for _, r := range hl {
		start, end := max(r[0], pos), min(r[1], len(s))
		if start >= end {
			continue
		}
		addPlain(s[pos:start])
		pieces = append(pieces, piece{s[start:end], true})
		pos = end
	}
	addPlain(s[pos:])

	maxW := gtx.Constraints.Max.X
	x, y, lineH := 0, 0, 0
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	for _, p := range pieces {
		m := op.Record(gtx.Ops)
		l := material.Body2(th, p.text)
		l.Color = pal.barFg
		l.MaxLines = 1
		if p.hi {
			l.Font.Weight = 600 // semibold
		}
		d := l.Layout(cgtx)
		call := m.Stop()
		if x > 0 && x+d.Size.X > maxW {
			x, y = 0, y+lineH
			lineH = 0
		}
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		if p.hi {
			bg := pal.accent
			bg.A = 60
			w := d.Size.X
			if strings.HasSuffix(p.text, " ") {
				w -= gtx.Sp(4)
			}
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rect(-1, 0, w+1, d.Size.Y), gtx.Dp(3)).Op(gtx.Ops))
		}
		call.Add(gtx.Ops)
		st.Pop()
		x += d.Size.X
		lineH = max(lineH, d.Size.Y)
	}
	return layout.Dimensions{Size: image.Pt(maxW, y+lineH)}
}

func (v *libraryView) layoutMenu(gtx layout.Context, pal palette) {
	if v.menuBook == 0 {
		return
	}
	a := v.a
	// Scrim catches clicks outside the menu.
	scrim := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &v.menuScrim)
	scrim.Pop()

	member := v.menuMember
	names := map[int64]string{}
	for _, c := range v.colls {
		names[c.ID] = c.Name
	}

	m := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints = layout.Exact(image.Pt(gtx.Dp(240), gtx.Constraints.Max.Y))
	mgtx.Constraints.Min.Y = 0
	dims := layout.UniformInset(6).Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
		var children []layout.FlexChild
		if v.menuSpent != "" { // the book's own line, above what can be done with it
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, v.menuSpent)
					l.Color = pal.barMuted
					return l.Layout(gtx)
				})
			}))
		}
		if len(v.colls) == 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, "Create a collection in the sidebar to organize books.")
					l.Color = pal.barMuted
					return l.Layout(gtx)
				})
			}))
		}
		for _, r := range v.menuRows {
			label := "Remove from library"
			if r.collID != 0 {
				mark := "   "
				if member[r.collID] {
					mark = "✓  "
				}
				label = mark + names[r.collID]
			}
			children = append(children, layout.Rigid(v.menuItem(&r.click, label, pal)))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := m.Stop()

	at := v.menuAt
	at.X = min(at.X, gtx.Constraints.Max.X-dims.Size.X-8)
	at.Y = min(at.Y, gtx.Constraints.Max.Y-dims.Size.Y-8)
	defer op.Offset(at).Push(gtx.Ops).Pop()
	// Block clicks on the menu background from reaching the scrim.
	bg := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &v.menuRows)
	bg.Pop()
	defer v.a.appear(gtx, &v.menuAt, image.Point{})()
	r := gtx.Dp(10)
	rect := image.Rectangle{Max: dims.Size}
	elevate(gtx, pal, rect, r, elevPopover)
	paint.FillShape(gtx.Ops, pal.line, clip.UniformRRect(rect.Inset(-1), r+1).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(rect, r).Op(gtx.Ops))
	call.Add(gtx.Ops)
}

func (v *libraryView) menuItem(c *widget.Clickable, label string, pal palette) layout.Widget {
	a := v.a
	return func(gtx layout.Context) layout.Dimensions {
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, label)
				l.Color = pal.barFg
				l.MaxLines = 1
				return l.Layout(gtx)
			})
			call := m.Stop()
			a.hoverFill(gtx, c, image.Rectangle{Max: dims.Size}, gtx.Dp(5), pal)
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			return dims
		})
	}
}

// ---------------------------------------------------------------- helpers

func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		p = "~" + strings.TrimPrefix(p, home)
	}
	if len(p) > 28 {
		p = "…" + p[len(p)-27:]
	}
	return p
}

func placeholderColor(title string) color.NRGBA {
	palettes := []color.NRGBA{
		{0x5b, 0x6c, 0x8f, 255}, {0x8f, 0x5b, 0x6c, 255}, {0x5b, 0x8f, 0x7a, 255},
		{0x8a, 0x75, 0x4e, 255}, {0x6e, 0x5b, 0x8f, 255}, {0x4e, 0x7f, 0x8a, 255},
	}
	h := 0
	for _, r := range title {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return palettes[h%len(palettes)]
}

func f32Affine(off image.Point, s float32) f32.Affine2D {
	return f32.AffineId().Scale(f32.Point{}, f32.Pt(s, s)).Offset(f32.Pt(float32(off.X), float32(off.Y)))
}

func keyFocus(tag event.Tag) key.FocusCmd { return key.FocusCmd{Tag: tag} }
