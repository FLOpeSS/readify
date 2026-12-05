package ui

// The library's Highlights view: every book's highlights, newest first or
// by book and chapter, with the Notes tab's filters plus one per book, and
// the note edited in place (no book is open here).

import (
	"fmt"
	"image"
	"path/filepath"
	"sort"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pdf"
)

const (
	hlNewest = iota // one list, newest first
	hlByBook        // grouped by book, then chapter, in page order
)

// hlView is the Highlights view's state (in homeUI).
type hlView struct {
	rows     []*hlRow // every highlight, newest first
	books    []*hlBook
	chapters map[string][]library.ExportChapter

	bar     noteFilterBar
	allBook widget.Clickable
	mode    int
	btnMode [2]widget.Clickable
	items   []hlItem
	acts    map[int64]*noteActs
	list    widget.List

	export hlExport

	editID            int64 // highlight whose note is being edited in place
	noteEd            widget.Editor
	btnSave, btnClose widget.Clickable
}

// hlBook is a book with highlights: its filter pill and heading.
type hlBook struct {
	path, title string
	labels      pdf.PageLabels // printed page numbers
	pill        widget.Clickable
	copy        widget.Clickable // Copy as Markdown, on its heading
	export      widget.Clickable
}

// hlItem is one line of the view: a book heading, a chapter heading or a
// highlight.
type hlItem struct {
	book *hlBook
	head string
	row  *hlRow
}

type hlRow struct {
	ann   library.Annotation
	title string
	page  string // as the book prints it
	click widget.Clickable
}

// sortNewestFirst orders highlights by when they were made, as the view
// says: recoloring or editing a note (which bumps Updated) must not move
// an old highlight to the top.
func sortNewestFirst(rows []*hlRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].ann, rows[j].ann
		if !a.Created.Equal(b.Created) {
			return a.Created.After(b.Created)
		}
		return a.ID > b.ID
	})
}

// reloadHighlights reads every highlight, the books' titles and their
// remembered chapters.
func (v *libraryView) reloadHighlights() {
	a := v.a
	h := &v.hl
	anns, err := a.db.AllHighlights()
	if err != nil {
		a.flash("Could not read highlights: " + err.Error())
	}
	h.rows = h.rows[:0]
	h.chapters = map[string][]library.ExportChapter{}
	byPath := map[string]*hlBook{}
	old := map[string]*hlBook{}
	for _, b := range h.books {
		old[b.path] = b
	}
	h.books = h.books[:0]
	for _, an := range anns {
		bk := byPath[an.Path]
		if bk == nil {
			bk = old[an.Path]
			if bk == nil {
				bk = &hlBook{path: an.Path, title: v.bookTitle(an.Path), labels: loadLabels(an.Path)}
			}
			byPath[an.Path] = bk
			h.books = append(h.books, bk) // ordered by their newest highlight
			h.chapters[an.Path], _ = a.db.Chapters(an.Path)
		}
		h.rows = append(h.rows, &hlRow{ann: an, title: bk.title, page: bk.labels.Name(an.Page)})
	}
	sortNewestFirst(h.rows)
	if h.bar.f.Path != "" && byPath[h.bar.f.Path] == nil {
		h.bar.f.Path = "" // that book's highlights are gone
	}
	v.buildHighlights()
}

// bookTitle is a book's display title, from the library or its file name.
func (v *libraryView) bookTitle(path string) string {
	if b, ok, _ := v.a.db.ByPath(path); ok {
		return librarian.CleanTitle(b.Title)
	}
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

// buildHighlights lays the filtered highlights out as lines.
func (v *libraryView) buildHighlights() {
	h := &v.hl
	h.items = h.items[:0]
	var rows []*hlRow
	for _, r := range h.rows {
		if h.bar.f.Match(r.ann) {
			rows = append(rows, r)
		}
	}
	if h.mode == hlNewest {
		for _, r := range rows {
			h.items = append(h.items, hlItem{row: r})
		}
		return
	}
	for _, bk := range h.books {
		var anns []library.Annotation
		of := map[int64]*hlRow{}
		for _, r := range rows {
			if r.ann.Path == bk.path {
				anns = append(anns, r.ann)
				of[r.ann.ID] = r
			}
		}
		if len(anns) == 0 {
			continue
		}
		sort.SliceStable(anns, func(i, j int) bool {
			if anns[i].Page != anns[j].Page {
				return anns[i].Page < anns[j].Page
			}
			return anns[i].Start < anns[j].Start
		})
		h.items = append(h.items, hlItem{book: bk})
		groups := library.GroupByChapter(anns, h.chapters[bk.path])
		for _, g := range groups {
			if g.Title != "" {
				h.items = append(h.items, hlItem{head: g.Title})
			} else if len(groups) > 1 {
				h.items = append(h.items, hlItem{head: "Opening pages"})
			}
			for _, an := range g.Notes {
				h.items = append(h.items, hlItem{row: of[an.ID]})
			}
		}
	}
}

// updateHighlights handles the view's filters, modes, rows and editor.
func (v *libraryView) updateHighlights(gtx layout.Context) {
	a := v.a
	h := &v.hl
	if h.acts == nil {
		h.acts = map[int64]*noteActs{}
	}
	changed := h.bar.update(gtx)
	if h.allBook.Clicked(gtx) {
		h.bar.f.Path, changed = "", true
	}
	for _, bk := range h.books {
		if bk.pill.Clicked(gtx) {
			if h.bar.f.Path == bk.path {
				h.bar.f.Path = "" // a second click shows every book again
			} else {
				h.bar.f.Path = bk.path
			}
			changed = true
		}
	}
	for i := range h.btnMode {
		if h.btnMode[i].Clicked(gtx) && h.mode != i {
			h.mode, changed = i, true
			h.list.Position = layout.Position{}
		}
	}
	for id, n := range h.acts {
		act, c := n.update(gtx)
		an, ok := v.hlAnn(id)
		if !ok {
			continue
		}
		switch act {
		case actRecolor:
			if err := a.db.UpdateAnnotation(id, an.Note, c); err != nil {
				a.flash("Could not change the color: " + err.Error())
			}
			v.dirty = true
		case actEdit:
			h.editID = id
			h.noteEd.SetText(an.Note)
			n := len([]rune(an.Note))
			h.noteEd.SetCaret(n, n)
			gtx.Execute(key.FocusCmd{Tag: &h.noteEd})
		case actDelete:
			delete(h.acts, id)
			if err := a.db.DeleteAnnotation(id); err != nil {
				a.flash("Could not delete: " + err.Error())
				break
			}
			v.dirty = true
			a.flashUndo("Highlight deleted", func() {
				if err := a.db.RestoreAnnotation(an); err != nil {
					a.flash("Could not restore: " + err.Error())
				}
				v.dirty = true
			})
		}
	}
	v.updateNoteEditor(gtx)
	v.updateExport(gtx)
	if changed {
		v.buildHighlights()
	}
	for _, r := range h.rows {
		if r.click.Clicked(gtx) {
			a.openAt(r.ann.Path, r.ann.Page)
			if a.book != nil {
				a.goToRange(r.ann.Page, r.ann.Start, r.ann.End)
			}
			return
		}
	}
}

// updateNoteEditor saves the note edited in place (Save, Ctrl+Enter) or
// closes it (Cancel, Esc).
func (v *libraryView) updateNoteEditor(gtx layout.Context) {
	h := &v.hl
	if h.editID == 0 {
		return
	}
	save := h.btnSave.Clicked(gtx)
	if h.btnClose.Clicked(gtx) {
		h.editID = 0
		return
	}
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &h.noteEd, Name: key.NameReturn, Required: ctrlMod},
			key.Filter{Focus: &h.noteEd, Name: key.NameEnter, Required: ctrlMod},
			key.Filter{Focus: &h.noteEd, Name: key.NameEscape},
		)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			if e.Name == key.NameEscape {
				h.editID = 0
				gtx.Execute(key.FocusCmd{})
				return
			}
			save = true
		}
	}
	if !save {
		return
	}
	if an, ok := v.hlAnn(h.editID); ok {
		if err := v.a.db.UpdateAnnotation(an.ID, strings.TrimSpace(h.noteEd.Text()), an.Color); err != nil {
			v.a.flash("Could not save note: " + err.Error())
		}
	}
	h.editID = 0
	gtx.Execute(key.FocusCmd{})
	v.dirty = true
}

// hlAnn finds a highlight shown in the view.
func (v *libraryView) hlAnn(id int64) (library.Annotation, bool) {
	for _, r := range v.hl.rows {
		if r.ann.ID == id {
			return r.ann, true
		}
	}
	return library.Annotation{}, false
}

// ---------------------------------------------------------------- layout

// layoutHighlights lists the highlights of every book under the filters.
func (v *libraryView) layoutHighlights(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	h := &v.hl
	h.list.Axis = layout.Vertical
	n := len(h.rows)
	head := 2 // title, filters
	if n == 0 {
		head = 1
	}
	count := head + len(h.items)
	if n == 0 || len(h.items) == 0 {
		count++ // the empty state
	}
	return material.List(a.th, &h.list).Layout(gtx, count, func(gtx layout.Context, i int) layout.Dimensions {
		switch {
		case i == 0:
			return v.layoutHighlightsTitle(gtx, pal)
		case n == 0:
			return a.emptyState(gtx, pal, icHighlight, "No highlights yet",
				"Select text while reading and pick a color. Every highlight and note you make shows up here, across all your books.")
		case i == 1:
			return v.layoutHighlightsFilters(gtx, pal)
		case len(h.items) == 0:
			return a.emptyState(gtx, pal, icSearch, "Nothing matches",
				"Try other words, or turn off a filter.")
		}
		it := h.items[i-head]
		switch {
		case it.book != nil:
			return v.layoutHlBookHeading(gtx, it.book, i == head, pal)
		case it.head != "":
			return layout.Inset{Left: 24, Right: 24, Top: 6, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, it.head)
				l.Color = pal.barMuted
				l.Font.Weight = font.Medium
				l.MaxLines = 1
				return l.Layout(gtx)
			})
		}
		return v.layoutHlRow(gtx, it.row, pal)
	})
}

func (v *libraryView) layoutHighlightsTitle(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	h := &v.hl
	n := len(h.rows)
	sub := countLine(n, "highlight across your books", "highlights across your books")
	switch {
	case n == 0:
		sub = "Passages you mark while reading"
	case h.bar.f.Active():
		shown := 0
		for _, it := range h.items {
			if it.row != nil {
				shown++
			}
		}
		sub = fmt.Sprintf("%d of %d highlights", shown, n)
	}
	return layout.Flex{Alignment: layout.End}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.pageTitle(gtx, pal, "Highlights", sub) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if n == 0 {
				return layout.Dimensions{}
			}
			return layout.Inset{Right: 24, Bottom: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.segmented(gtx, h.btnMode[:], []string{"Newest", "By book"}, h.mode, false, pal)
			})
		}),
	)
}

// layoutHighlightsFilters is the search box and color pills, then a pill
// per book.
func (v *libraryView) layoutHighlightsFilters(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	h := &v.hl
	return layout.Inset{Left: 24, Right: 24, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				bar := func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(560))
					return a.layoutFilterBar(gtx, &h.bar, "Search highlights and notes", pal)
				}
				if h.bar.f.Path == "" {
					return bar(gtx)
				}
				// filtered to one book: its notes can be copied or exported
				return layout.Flex{Alignment: layout.End}.Layout(gtx,
					layout.Flexed(1, bar),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return v.layoutExportButtons(gtx, &h.export.btnCopy, &h.export.btnExport, pal)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(h.books) < 2 {
					return layout.Dimensions{}
				}
				pills := []layout.Widget{a.pill(&h.allBook, "All books", h.bar.f.Path == "", pal)}
				for _, bk := range h.books {
					pills = append(pills, a.pill(&bk.pill, ellipsize(bk.title, 32), h.bar.f.Path == bk.path, pal))
				}
				return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return flowWrap(gtx, gtx.Dp(6), pills)
				})
			}),
		)
	})
}

// layoutHlBookHeading is a book's title above its highlights (By book).
func (v *libraryView) layoutHlBookHeading(gtx layout.Context, bk *hlBook, first bool, pal palette) layout.Dimensions {
	var top unit.Dp = 18
	if first {
		top = 0
	}
	return layout.Inset{Left: 24, Right: 24, Top: top, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(v.a.th, tsSection, bk.title)
				l.Font.Typeface = bookFace
				l.Font.Weight = font.SemiBold
				l.Color = pal.barFg
				l.MaxLines = 1
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if v.hl.bar.f.Path != "" {
					return layout.Dimensions{} // the buttons sit by the filters
				}
				return layout.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.layoutExportButtons(gtx, &bk.copy, &bk.export, pal)
				})
			}),
		)
	})
}

// layoutHlRow is one highlight's card: quote, note (or its editor), and a
// line naming the book and page, with the row actions on hover.
func (v *libraryView) layoutHlRow(gtx layout.Context, r *hlRow, pal palette) layout.Dimensions {
	a := v.a
	h := &v.hl
	n := actsFor(h.acts, r.ann.ID)
	editing := h.editID == r.ann.ID
	show := !editing && (r.click.Hovered() || n.hovered() || n.confirming)
	return layout.Inset{Left: 24, Right: 24, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		card := func(gtx layout.Context) layout.Dimensions {
			return surfaceCard(gtx, pal, 10, elevFlat, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				d := layout.Inset{Top: 14, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.layoutHlCardBody(gtx, r, editing, pal)
				})
				if !editing {
					a.hoverFill(gtx, &r.click, image.Rectangle{Max: d.Size}, gtx.Dp(10), pal)
				}
				return d
			})
		}
		row := card
		if !editing { // the editor must not count as a click on the card
			row = func(gtx layout.Context) layout.Dimensions {
				return r.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					return card(gtx)
				})
			}
		}
		strip := func(gtx layout.Context) layout.Dimensions {
			return a.layoutNoteActions(gtx, n, r.ann, pal.surface, pal)
		}
		return v.overlayBottom(gtx, row, show, strip)
	})
}

// overlayBottom draws a card with its action strip over the right end of
// its last line.
func (v *libraryView) overlayBottom(gtx layout.Context, row layout.Widget, show bool, strip layout.Widget) layout.Dimensions {
	d := row(gtx)
	if !show {
		return d
	}
	m := op.Record(gtx.Ops)
	sd := strip(gtx)
	call := m.Stop()
	defer op.Offset(image.Pt(d.Size.X-sd.Size.X-gtx.Dp(10), d.Size.Y-sd.Size.Y-gtx.Dp(8))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return d
}

func (v *libraryView) layoutHlCardBody(gtx layout.Context, r *hlRow, editing bool, pal palette) layout.Dimensions {
	a := v.a
	h := &v.hl
	meta := fmt.Sprintf("%s · page %s", r.title, r.page)
	if h.mode == hlByBook {
		meta = "Page " + r.page
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Body1(a.th, r.ann.Text)
			l.Font.Typeface = reflowSerif
			l.Color = pal.barFg
			l.MaxLines = 4
			return l.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if editing {
				return layout.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.layoutInlineEditor(gtx, pal)
				})
			}
			if strings.TrimSpace(r.ann.Note) == "" {
				return layout.Dimensions{}
			}
			l := material.Body2(a.th, r.ann.Note)
			l.Color = pal.accent
			l.MaxLines = 4
			return layout.Inset{Top: 6}.Layout(gtx, l.Layout)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return minHeight(gtx, gtx.Dp(26), func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return colorDot(gtx, swatch(r.ann.Color), 8) }),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(a.th, meta)
							l.Color = pal.barMuted
							l.MaxLines = 1
							return l.Layout(gtx)
						}),
					)
				})
			})
		}),
	)
}

// layoutInlineEditor is the note being edited in a card.
func (v *libraryView) layoutInlineEditor(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	h := &v.hl
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return inputBox(gtx, pal, gtx.Focused(&h.noteEd), 8, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				gtx.Constraints.Min.Y = gtx.Dp(64)
				return layout.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					e := material.Editor(a.th, &h.noteEd, "Write your thoughts…")
					e.HintColor = pal.barMuted
					e.Color = pal.barFg
					return e.Layout(gtx)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Caption(a.th, "Ctrl+Enter to save · Esc to cancel")
						l.Color = pal.faint
						return l.Layout(gtx)
					}),
					layout.Rigid(a.flatButton(&h.btnClose, "Cancel", false, pal)),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(a.primaryButton(&h.btnSave, nil, "Save", pal)),
				)
			})
		}),
	)
}

// flowWrap lays widgets out left to right, wrapping onto new lines.
func flowWrap(gtx layout.Context, gap int, ws []layout.Widget) layout.Dimensions {
	maxW := gtx.Constraints.Max.X
	cg := gtx
	cg.Constraints.Min = image.Point{}
	x, y, lineH := 0, 0, 0
	for _, w := range ws {
		m := op.Record(gtx.Ops)
		d := w(cg)
		call := m.Stop()
		if x > 0 && x+d.Size.X > maxW {
			x, y, lineH = 0, y+lineH+gap, 0
		}
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
		x += d.Size.X + gap
		lineH = max(lineH, d.Size.Y)
	}
	return layout.Dimensions{Size: image.Pt(maxW, y+lineH)}
}

// ellipsize shortens s to n characters, ending in "…".
func ellipsize(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}
