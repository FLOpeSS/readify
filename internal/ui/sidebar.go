package ui

import (
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// layoutSidebar is the reader's left panel with two tabs: the table of
// contents and search inside the open book.
func (a *App) layoutSidebar(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	w := gtx.Dp(290)
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	size := image.Pt(w, gtx.Constraints.Max.Y)
	paint.FillShape(gtx.Ops, pal.sidebar, clip.Rect{Max: size}.Op())
	paint.FillShape(gtx.Ops, pal.hover, clip.Rect{Min: image.Pt(w-1, 0), Max: size}.Op())

	a.updateBookSearch(gtx)

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 8, Left: 8, Right: 8, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(a.flatButton(&b.btnTabs[0], "Contents", b.tab == 0, pal)),
					layout.Rigid(a.flatButton(&b.btnTabs[1], "Search", b.tab == 1, pal)),
					layout.Rigid(a.flatButton(&b.btnTabs[2], "Notes", b.tab == 2, pal)),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch b.tab {
			case 0:
				return a.layoutTOC(gtx, pal)
			case 2:
				return a.layoutNotesTab(gtx, pal)
			}
			return a.layoutBookSearch(gtx, pal)
		}),
	)
	return layout.Dimensions{Size: size}
}

func (a *App) updateBookSearch(gtx layout.Context) {
	b := a.book
	for {
		ev, ok := b.searchEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			b.searchDue = gtx.Now.Add(150 * time.Millisecond)
		}
	}
	// A search typed before the book was indexed runs again once it is.
	if b.searchDue.IsZero() && b.searched != "" && !b.searchedIndexed && a.bookIndexed() {
		b.searchDue = gtx.Now
		b.searched = ""
	}
	if b.searchDue.IsZero() {
		return
	}
	if gtx.Now.Before(b.searchDue) {
		gtx.Execute(op.InvalidateCmd{At: b.searchDue})
		return
	}
	b.searchDue = time.Time{}
	q := strings.TrimSpace(b.searchEd.Text())
	if q == b.searched && b.hits != nil {
		return
	}
	b.searched = q
	b.searchedIndexed = a.bookIndexed()
	b.hits = b.hits[:0]
	if q == "" || b.id == 0 {
		return
	}
	hits, err := a.db.SearchBook(b.id, q, 500)
	if err != nil {
		a.flash("Search failed: " + err.Error())
		return
	}
	for _, h := range hits {
		b.hits = append(b.hits, &hitRow{hit: h})
	}
	b.hitsList.Position = layout.Position{}
}

// bookIndexed reports whether the open book's text is searchable. It is
// cheap to call every frame: the database is consulted only after the
// librarian reports progress, and a true answer is cached.
func (a *App) bookIndexed() bool {
	b := a.book
	if b == nil || b.id == 0 {
		return false
	}
	// Only ask the database again when the librarian reports a change
	// (it bumps the generation when a book finishes indexing).
	if g := a.lib.Generation(); !b.indexed && g != b.indexedGen {
		b.indexedGen = g
		lb, err := a.db.Get(b.id)
		b.indexed = err == nil && !lb.IndexedAt.IsZero()
	}
	return b.indexed
}

func (a *App) layoutBookSearch(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 12, Right: 12, Top: 4, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				m := op.Record(gtx.Ops)
				dims := layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					e := material.Editor(a.th, &b.searchEd, "Search this book…")
					e.HintColor = pal.barMuted
					return e.Layout(gtx)
				})
				call := m.Stop()
				paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(6)).Op(gtx.Ops))
				call.Add(gtx.Ops)
				return dims
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			msg := ""
			switch {
			case b.searched == "":
				msg = "Words are found regardless of accents and case. Use \"quotes\" for an exact phrase."
			case !a.bookIndexed():
				msg = "This book is still being indexed; results will appear in a moment."
			case len(b.hits) == 0:
				msg = "No matches."
			case len(b.hits) == 500:
				msg = "500+ matches"
			default:
				msg = fmt.Sprintf("%d pages match", len(b.hits))
			}
			return layout.Inset{Left: 16, Right: 12, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, msg)
				l.Color = pal.barMuted
				return l.Layout(gtx)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			cur := b.viewer.CurrentPage()
			return material.List(a.th, &b.hitsList).Layout(gtx, len(b.hits), func(gtx layout.Context, i int) layout.Dimensions {
				h := b.hits[i]
				if h.hit.Page == cur {
					m := op.Record(gtx.Ops)
					d := layoutHitRow(gtx, a, pal, h, false)
					call := m.Stop()
					bar := image.Rect(gtx.Dp(4), gtx.Dp(6), gtx.Dp(7), d.Size.Y-gtx.Dp(6))
					paint.FillShape(gtx.Ops, pal.accent, clip.Rect(bar).Op())
					call.Add(gtx.Ops)
					return d
				}
				return layoutHitRow(gtx, a, pal, h, false)
			})
		}),
	)
}
