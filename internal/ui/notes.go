package ui

// Lists of highlights: the Notes tab of an open book and the library's
// Highlights view share a filter bar (search, colors, "has note") and the
// actions on a row (recolor, edit the note, delete).

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"strings"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/sneto/reader/internal/library"
)

var (
	icEdit   = mustIcon(icons.EditorModeEdit)
	icDelete = mustIcon(icons.ActionDelete)
	icCopy   = mustIcon(icons.ContentContentCopy)
)

// ---------------------------------------------------------------- filter bar

// noteFilterBar is the search box and pills above a list of highlights.
type noteFilterBar struct {
	search  widget.Editor
	colors  [5]widget.Clickable
	hasNote widget.Clickable
	f       library.NoteFilter
}

// update applies typing and clicks; it reports whether the filter changed.
func (fb *noteFilterBar) update(gtx layout.Context) bool {
	fb.search.SingleLine = true
	changed := false
	for {
		ev, ok := fb.search.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			fb.f.Query = fb.search.Text()
			changed = true
		}
	}
	for i, c := range annotColors {
		if fb.colors[i].Clicked(gtx) {
			fb.f.Colors ^= 1 << uint(c)
			changed = true
		}
	}
	if fb.hasNote.Clicked(gtx) {
		fb.f.NoteOnly = !fb.f.NoteOnly
		changed = true
	}
	return changed
}

// layoutFilterBar draws the search box, then the color dots and the
// "Has note" pill on one line.
func (a *App) layoutFilterBar(gtx layout.Context, fb *noteFilterBar, hint string, pal palette) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return inputBox(gtx, pal, gtx.Focused(&fb.search), 8, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: 7, Bottom: 7, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							s := gtx.Dp(16)
							gtx.Constraints = layout.Exact(image.Pt(s, s))
							return icSearch.Layout(gtx, pal.barMuted)
						}),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							e := material.Editor(a.th, &fb.search, hint)
							e.HintColor = pal.barMuted
							e.Color = pal.barFg
							return e.Layout(gtx)
						}),
					)
				})
			})
		}),
		layout.Rigid(layout.Spacer{Height: 6}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var kids []layout.FlexChild
			for i, c := range annotColors {
				i, c := i, c
				kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					on := fb.f.Colors&(1<<uint(c)) != 0
					return a.colorToggle(gtx, &fb.colors[i], swatch(c), on, fb.f.Colors != 0, pal)
				}))
			}
			kids = append(kids,
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(a.pill(&fb.hasNote, "Has note", fb.f.NoteOnly, pal)),
			)
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
		}),
	)
}

// colorToggle is a color dot that filters by that color. While some colors
// are chosen (any), the others fade so the filter reads at a glance.
func (a *App) colorToggle(gtx layout.Context, c *widget.Clickable, col color.NRGBA, on, any bool, pal palette) layout.Dimensions {
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		sz, d := gtx.Dp(26), gtx.Dp(14)
		rect := image.Rect(0, 0, sz, sz)
		a.hoverFill(gtx, c, rect, sz/2, pal)
		if any && !on {
			col.A = 70
		}
		o := (sz - d) / 2
		dot := image.Rect(o, o, o+d, o+d)
		paint.FillShape(gtx.Ops, col, clip.Ellipse(dot).Op(gtx.Ops))
		if on {
			ring := gtx.Dp(2)
			paint.FillShape(gtx.Ops, pal.barFg, clip.Stroke{Path: clip.Ellipse(dot.Inset(-ring)).Path(gtx.Ops), Width: float32(ring)}.Op())
		}
		pointer.CursorPointer.Add(gtx.Ops)
		focusRing(gtx, c, rect.Size(), sz/2, pal)
		return layout.Dimensions{Size: rect.Size()}
	})
}

// pill is a small rounded toggle: a hairline when off, the accent's soft
// fill when on.
func (a *App) pill(c *widget.Clickable, label string, on bool, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			d := layout.Inset{Top: 4, Bottom: 4, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, label)
				l.Color = pal.barMuted
				l.MaxLines = 1
				if on {
					l.Color = pal.accent
					l.Font.Weight = font.Medium
				}
				return l.Layout(gtx)
			})
			call := m.Stop()
			r := d.Size.Y / 2
			rect := image.Rectangle{Max: d.Size}
			if on {
				paint.FillShape(gtx.Ops, pal.accentSoft, clip.UniformRRect(rect, r).Op(gtx.Ops))
			} else {
				paint.FillShape(gtx.Ops, pal.line, clip.Stroke{Path: clip.UniformRRect(rect, r).Path(gtx.Ops), Width: 1}.Op())
				a.hoverFill(gtx, c, rect, r, pal)
			}
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, d.Size, r, pal)
			return d
		})
	}
}

// ---------------------------------------------------------------- row actions

type noteAct int

const (
	actNone noteAct = iota
	actRecolor
	actEdit
	actDelete
)

// noteActs are the buttons on one highlight's row. Delete asks once more
// in place ("Keep" / "Delete"), since there is no undo.
type noteActs struct {
	colors        [5]widget.Clickable
	edit, del     widget.Clickable
	confirm, keep widget.Clickable
	confirming    bool
}

// update returns the action clicked, if any, and the color for recolor.
func (n *noteActs) update(gtx layout.Context) (noteAct, library.Color) {
	for i, c := range annotColors {
		if n.colors[i].Clicked(gtx) {
			return actRecolor, c
		}
	}
	if n.edit.Clicked(gtx) {
		return actEdit, 0
	}
	if n.del.Clicked(gtx) {
		n.confirming = true
	}
	if n.keep.Clicked(gtx) {
		n.confirming = false
	}
	if n.confirm.Clicked(gtx) {
		n.confirming = false
		return actDelete, 0
	}
	return actNone, 0
}

func (n *noteActs) hovered() bool {
	for i := range n.colors {
		if n.colors[i].Hovered() {
			return true
		}
	}
	return n.edit.Hovered() || n.del.Hovered() || n.confirm.Hovered() || n.keep.Hovered()
}

// actsFor returns the row actions of a highlight, made on first use.
func actsFor(m map[int64]*noteActs, id int64) *noteActs {
	n := m[id]
	if n == nil {
		n = &noteActs{}
		m[id] = n
	}
	return n
}

// layoutNoteActions is the strip of row actions: the five colors (the
// current one ringed), edit note and delete; or the delete confirmation.
func (a *App) layoutNoteActions(gtx layout.Context, n *noteActs, an library.Annotation, bg color.NRGBA, pal palette) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 4, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if n.confirming {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, "Delete?")
					l.Color = pal.faint
					return layout.Inset{Left: 6, Right: 2}.Layout(gtx, l.Layout)
				}),
				layout.Rigid(a.miniButton(&n.keep, "Keep", pal.barMuted, pal)),
				layout.Rigid(a.miniButton(&n.confirm, "Delete", rgb(0xd04a4a), pal)),
			)
		}
		var kids []layout.FlexChild
		if an.Kind == library.AnnotHighlight {
			for i, c := range annotColors {
				i, c := i, c
				kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.colorToggle(gtx, &n.colors[i], swatch(c), an.Color == c, false, pal)
				}))
			}
			kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.miniIcon(gtx, &n.edit, icEdit, pal)
			}))
		}
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.miniIcon(gtx, &n.del, icDelete, pal)
		}))
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
	})
	call := m.Stop()
	r := d.Size.Y / 2
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: d.Size}, r).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return d
}

// miniIcon is a 26 dp icon button for row actions.
func (a *App) miniIcon(gtx layout.Context, c *widget.Clickable, ic *widget.Icon, pal palette) layout.Dimensions {
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		sz, is := gtx.Dp(26), gtx.Dp(16)
		rect := image.Rect(0, 0, sz, sz)
		a.hoverFill(gtx, c, rect, gtx.Dp(6), pal)
		o := (sz - is) / 2
		st := op.Offset(image.Pt(o, o)).Push(gtx.Ops)
		ig := gtx
		ig.Constraints = layout.Exact(image.Pt(is, is))
		ic.Layout(ig, pal.barMuted)
		st.Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		focusRing(gtx, c, rect.Size(), gtx.Dp(6), pal)
		return layout.Dimensions{Size: rect.Size()}
	})
}

// miniButton is a small text button for row actions.
func (a *App) miniButton(c *widget.Clickable, label string, col color.NRGBA, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			d := layout.Inset{Top: 5, Bottom: 5, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, label)
				l.Color = col
				l.Font.Weight = font.Medium
				return l.Layout(gtx)
			})
			call := m.Stop()
			a.hoverFill(gtx, c, image.Rectangle{Max: d.Size}, gtx.Dp(6), pal)
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, d.Size, gtx.Dp(6), pal)
			return d
		})
	}
}

// overlayActions lays out a row whose action strip sits over its top
// right corner. The strip is drawn beside the row's click area, not inside
// it, so its buttons don't also count as a click on the row.
func (a *App) overlayActions(gtx layout.Context, row layout.Widget, show bool, inset image.Point, strip layout.Widget) layout.Dimensions {
	d := row(gtx)
	if !show {
		return d
	}
	m := op.Record(gtx.Ops)
	sd := strip(gtx)
	call := m.Stop()
	defer op.Offset(image.Pt(d.Size.X-sd.Size.X-inset.X, inset.Y)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return d
}

// ---------------------------------------------------------------- Notes tab

// notesTab is the Notes tab's own state (in annotUI).
type notesTab struct {
	bar       noteFilterBar
	btnCopyMD widget.Clickable // Copy as Markdown
	acts      map[int64]*noteActs
	items     []noteItem
	built     notesKey
	rowOf     map[int64]*annotRow
}

// noteItem is one line of the Notes tab: a chapter heading or a note.
type noteItem struct {
	head string // heading text; "" for a note
	id   int64
}

// notesKey is what the Notes tab's items were built from.
type notesKey struct {
	first    *library.Annotation
	n        int
	chapters int
	f        library.NoteFilter
}

// chapterList is the open book's contents (its outline, or the chapters
// found in its headings) as export chapters.
func (b *book) chapterList() []library.ExportChapter {
	var out []library.ExportChapter
	for _, it := range b.contents() {
		if it.Page >= 0 {
			out = append(out, library.ExportChapter{Title: it.Title, Page: it.Page, Depth: it.Depth})
		}
	}
	return out
}

// rememberChapters stores the open book's chapters, so the library can
// group its highlights by chapter without opening it.
func (a *App) rememberChapters() {
	b := a.book
	if chs := b.chapterList(); len(chs) > 0 {
		if err := a.db.SaveChapters(b.doc.Path, chs); err != nil {
			log.Printf("library: %v", err)
		}
	}
}

// notesEditorFocused reports whether a field of the notes lists has
// keyboard focus (so the reader's letter keys leave it alone).
func (a *App) notesEditorFocused(gtx layout.Context) bool {
	v := a.libView
	if gtx.Focused(&v.hl.bar.search) || gtx.Focused(&v.hl.noteEd) {
		return true
	}
	return a.book != nil && gtx.Focused(&a.book.ann.notes.bar.search)
}

// notesItems returns the Notes tab's lines, rebuilt when the notes, the
// chapters or the filter change.
func (a *App) notesItems() []noteItem {
	b := a.book
	u := &b.ann
	t := &u.notes
	k := notesKey{n: len(u.annots), chapters: len(b.contents()), f: t.bar.f}
	if len(u.annots) > 0 {
		k.first = &u.annots[0]
	}
	if k == t.built && t.rowOf != nil {
		return t.items
	}
	t.built = k
	t.rowOf = map[int64]*annotRow{}
	for _, r := range u.rows {
		t.rowOf[r.id] = r
	}
	t.items = t.items[:0]
	groups := library.GroupByChapter(t.bar.f.Filter(u.annots), b.chapterList())
	for _, g := range groups {
		if len(groups) > 1 || g.Title != "" {
			head := g.Title
			if head == "" {
				head = "Opening pages"
			}
			t.items = append(t.items, noteItem{head: head})
		}
		for _, an := range g.Notes {
			t.items = append(t.items, noteItem{id: an.ID})
		}
	}
	return t.items
}

// updateNotesTab applies the filter and the row actions.
func (a *App) updateNotesTab(gtx layout.Context) {
	b := a.book
	t := &b.ann.notes
	if t.acts == nil {
		t.acts = map[int64]*noteActs{}
	}
	t.bar.update(gtx)
	for id, n := range t.acts {
		act, c := n.update(gtx)
		an, ok := b.ann.byID[id]
		if !ok {
			delete(t.acts, id)
			continue
		}
		switch act {
		case actRecolor:
			a.recolor(an, c)
		case actEdit:
			a.openNote(gtx, id)
		case actDelete:
			a.deleteHighlight(id) // with Undo
			delete(t.acts, id)
		}
	}
}

// layoutNotesTab lists the book's highlights and bookmarks by chapter,
// under a search box and filters.
func (a *App) layoutNotesTab(gtx layout.Context, pal palette) layout.Dimensions {
	a.updateNotesTab(gtx)
	b := a.book
	u := &b.ann
	t := &u.notes
	items := a.notesItems()
	shown := 0
	for _, it := range items {
		if it.head == "" {
			shown++
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 16, Right: 8, Top: 4, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Caption(a.th, a.notesCount(shown))
						l.Color = pal.barMuted
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(u.annots) == 0 {
							return layout.Dimensions{}
						}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(a.iconButton(&t.btnCopyMD, icCopy, false, pal)),
							layout.Rigid(a.iconButton(&u.btnExport, icExport, false, pal)),
						)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(u.annots) == 0 {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 12, Right: 12, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.layoutFilterBar(gtx, &t.bar, "Search notes…", pal)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(a.th, &u.notesList).Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
				it := items[i]
				if it.head != "" {
					return a.layoutNotesHeading(gtx, it.head, i == 0, pal)
				}
				r := t.rowOf[it.id]
				if r == nil {
					return layout.Dimensions{}
				}
				return a.layoutNoteRow(gtx, r, pal)
			})
		}),
	)
}

// notesCount is the line above the Notes tab's list.
func (a *App) notesCount(shown int) string {
	u := &a.book.ann
	h, bm := 0, 0
	for _, an := range u.annots {
		if an.Kind == library.AnnotBookmark {
			bm++
		} else {
			h++
		}
	}
	switch {
	case h+bm == 0:
		return "Select text to highlight it.\nCtrl+B bookmarks a page."
	case u.notes.bar.f.Active():
		return fmt.Sprintf("%d of %d shown", shown, h+bm)
	}
	return fmt.Sprintf("%d highlights · %d bookmarks", h, bm)
}

// layoutNotesHeading is a chapter's name above its notes.
func (a *App) layoutNotesHeading(gtx layout.Context, title string, first bool, pal palette) layout.Dimensions {
	var top unit.Dp = 14
	if first {
		top = 4
	}
	return layout.Inset{Left: 16, Right: 12, Top: top, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Body2(a.th, title)
		l.Font.Typeface = bookFace
		l.Font.Weight = font.SemiBold
		l.Color = pal.barFg
		l.MaxLines = 1
		return l.Layout(gtx)
	})
}

func (a *App) layoutNoteRow(gtx layout.Context, r *annotRow, pal palette) layout.Dimensions {
	t := &a.book.ann.notes
	an := a.book.ann.byID[r.id]
	n := actsFor(t.acts, r.id)
	show := r.click.Hovered() || n.hovered() || n.confirming
	return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		row := func(gtx layout.Context) layout.Dimensions {
			return r.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				m := op.Record(gtx.Ops)
				dims := layout.Inset{Top: 6, Bottom: 8, Left: 14, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							label := "Page " + a.pageName(an.Page)
							if an.Kind == library.AnnotBookmark {
								label = "Bookmark · " + label
							}
							l := material.Caption(a.th, label)
							l.Color = pal.barMuted
							return minHeight(gtx, gtx.Dp(26), l.Layout)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if an.Text == "" {
								return layout.Dimensions{}
							}
							l := material.Body2(a.th, an.Text)
							l.MaxLines = 4
							l.Color = pal.barFg
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if strings.TrimSpace(an.Note) == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								l := material.Body2(a.th, an.Note)
								l.MaxLines = 6
								l.Color = pal.accent
								return l.Layout(gtx)
							})
						}),
					)
				})
				call := m.Stop()
				a.hoverFill(gtx, &r.click, image.Rectangle{Max: dims.Size}, gtx.Dp(6), pal)
				dot := pal.accent
				if an.Kind == library.AnnotHighlight {
					dot = swatch(an.Color)
				}
				d := gtx.Dp(7)
				o := op.Offset(image.Pt(gtx.Dp(3), gtx.Dp(16))).Push(gtx.Ops)
				paint.FillShape(gtx.Ops, dot, clip.Ellipse(image.Rect(0, 0, d, d)).Op(gtx.Ops))
				o.Pop()
				call.Add(gtx.Ops)
				return dims
			})
		}
		strip := func(gtx layout.Context) layout.Dimensions {
			return a.layoutNoteActions(gtx, n, an, pal.sidebar, pal)
		}
		return a.overlayActions(gtx, row, show, image.Pt(gtx.Dp(4), 0), strip)
	})
}

// minHeight lays out w vertically centered in at least h pixels.
func minHeight(gtx layout.Context, h int, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	if d.Size.Y >= h {
		call.Add(gtx.Ops)
		return d
	}
	off := (h - d.Size.Y) / 2
	st := op.Offset(image.Pt(0, off)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	d.Baseline += h - d.Size.Y - off
	d.Size.Y = h
	return d
}
