package ui

// Keys on the library screen: the arrows move a focus ring over the book
// covers, Enter opens the book in focus, Esc clears the search.

import (
	"image"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/sneto/reader/internal/library"
)

// gridKeys is where the cover grid was last drawn, for moving the focus.
type gridKeys struct {
	cols      int          // covers per row
	head      int          // list items above the first row of covers
	list      *widget.List // the list the covers are in
	wantFocus int64        // book to focus once its card is drawn
}

// keyCards is the books whose covers are on screen, in grid order: the
// title matches while searching, else the grid; none in Highlights.
func (v *libraryView) keyCards() []library.Book {
	switch {
	case v.searchText != "":
		return v.titleHits
	case v.view == viewHighlights || v.view == viewReview:
		return nil
	}
	return v.books
}

// focusedCard is the index in books of the cover with keyboard focus, or -1.
func (v *libraryView) focusedCard(gtx layout.Context, books []library.Book) int {
	for i, b := range books {
		if c := v.cards[b.ID]; c != nil && gtx.Focused(&c.click) {
			return i
		}
	}
	return -1
}

// handleGridKeys moves the focus over the covers with the arrows. The
// focused cover's Clickable opens it on Enter (Return); keypad Enter too.
func (v *libraryView) handleGridKeys(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameEnter},
		)
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press || v.a.editorFocused(gtx) || v.a.chrome.help {
			continue
		}
		books := v.keyCards()
		if len(books) == 0 {
			continue
		}
		i := v.focusedCard(gtx, books)
		if e.Name == key.NameEnter {
			if i >= 0 {
				v.card(books[i].ID).click.Click()
			}
			continue
		}
		v.moveFocus(books, gridStep(e.Name, i, max(1, v.keys.cols), len(books)))
	}
}

// gridStep is the cover the arrow key name leads to from i (-1: none yet,
// so the first). It stays inside the grid.
func gridStep(name key.Name, i, cols, n int) int {
	if i < 0 {
		return 0
	}
	switch name {
	case key.NameLeftArrow:
		i--
	case key.NameRightArrow:
		i++
	case key.NameUpArrow:
		if i-cols >= 0 {
			i -= cols
		}
	case key.NameDownArrow:
		if i+cols < n {
			i += cols
		} else if i/cols < (n-1)/cols {
			i = n - 1 // the last row is short: its last cover
		}
	}
	return min(max(i, 0), n-1)
}

// moveFocus scrolls cover i into view and focuses it once drawn.
func (v *libraryView) moveFocus(books []library.Book, i int) {
	g := &v.keys
	g.wantFocus = books[i].ID
	if g.list == nil {
		return
	}
	row := g.head + i/max(1, g.cols)
	p := &g.list.Position
	switch {
	case row < p.First || (row == p.First && p.Offset > 0):
		p.First, p.Offset = row, 0
	case p.Count > 0 && row >= p.First+p.Count-1:
		p.First, p.Offset = max(0, row-max(1, p.Count-2)), 0
	}
}

// focusCard focuses a cover asked for by moveFocus; call it where the
// card is drawn.
func (v *libraryView) focusCard(gtx layout.Context, b library.Book, c *card) {
	if v.keys.wantFocus == b.ID {
		v.keys.wantFocus = 0
		gtx.Execute(key.FocusCmd{Tag: &c.click})
	}
}

// escape clears the search, or takes the focus off a field or a cover.
// It reports whether it did anything.
func (v *libraryView) escape(gtx layout.Context) bool {
	if v.searchEd.Len() > 0 || v.searchText != "" {
		v.searchEd.SetText("")
		v.searchText, v.searchDue = "", time.Time{}
		v.runSearch()
		gtx.Execute(key.FocusCmd{})
		return true
	}
	if gtx.Focused(&v.searchEd) || v.focusedCard(gtx, v.keyCards()) >= 0 {
		gtx.Execute(key.FocusCmd{})
		return true
	}
	return false
}

// coverFocusRing marks the cover in focus. It is drawn inside the cover's
// edge (the card clips anything outside it), with a light inner line so
// it shows on dark covers too.
func coverFocusRing(gtx layout.Context, c *widget.Clickable, size image.Point, radius int, pal palette) {
	if !gtx.Focused(c) {
		return
	}
	w := gtx.Dp(3)
	r := image.Rectangle{Max: size}
	paint.FillShape(gtx.Ops, pal.accent, clip.Stroke{Path: clip.UniformRRect(r.Inset(w/2), radius).Path(gtx.Ops), Width: float32(w)}.Op())
	in := r.Inset(w)
	paint.FillShape(gtx.Ops, pal.surface, clip.Stroke{Path: clip.UniformRRect(in, max(0, radius-w)).Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
}
