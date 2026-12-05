package ui

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pdf"
)

var annotColors = []library.Color{library.ColorYellow, library.ColorGreen, library.ColorBlue, library.ColorPink, library.ColorPurple}

// swatch returns the solid color of an annotation color.
func swatch(c library.Color) color.NRGBA {
	switch c {
	case library.ColorGreen:
		return rgb(0x5cc96b)
	case library.ColorBlue:
		return rgb(0x5aa9f0)
	case library.ColorPink:
		return rgb(0xf06ba8)
	case library.ColorPurple:
		return rgb(0xa77cf0)
	default:
		return rgb(0xf5c936)
	}
}

// markColor is the translucent color painted over text. Gio blends in
// linear light, which lifts dark ink much more than an sRGB blend would:
// at the old 41% a yellow mark left black text at 2.9:1. These opacities
// keep the text under every color at 4.5:1 or better in each theme (see
// TestMarkContrast); a solid underline in the same color (drawOverlays)
// keeps pale marks easy to see.
func markColor(c library.Color, t imgproc.Theme) color.NRGBA {
	col := swatch(c)
	switch t {
	case imgproc.ThemeLight:
		col.A = 64 // 25%
	default:
		col.A = 41 // 16%: sepia ink is lighter, and dark marks lift the ground toward the ink
	}
	return col
}

type popupKind int

const (
	popupNone popupKind = iota
	popupSelection
	popupMark
)

// annotUI is the per-book annotation state.
type annotUI struct {
	annots  []library.Annotation
	byID    map[int64]library.Annotation
	popup   popupKind
	popupID int64 // highlight for popupMark

	swatches                 [5]widget.Clickable
	btnNote, btnCopy, btnDel widget.Clickable
	popupTag                 tag

	// note editor
	noteFor            int64
	noteEd             widget.Editor
	btnSave, btnCancel widget.Clickable
	noteTag            tag

	// notes tab
	rows      []*annotRow
	notesList widget.List
	btnExport widget.Clickable
	exportCh  chan string
	exporting bool
	exportNow bool // export requested from the menu
}

type annotRow struct {
	id    int64
	click widget.Clickable
}

func (a *App) loadAnnots() {
	b := a.book
	anns, err := a.db.Annotations(b.doc.Path)
	if err != nil {
		a.flash("Could not load notes: " + err.Error())
		return
	}
	b.ann.annots = anns
	b.ann.byID = map[int64]library.Annotation{}
	b.ann.rows = b.ann.rows[:0]
	marks := map[int][]Mark{}
	bookmarks := map[int]bool{}
	for _, an := range anns {
		b.ann.byID[an.ID] = an
		b.ann.rows = append(b.ann.rows, &annotRow{id: an.ID})
		if an.Kind == library.AnnotBookmark {
			bookmarks[an.Page] = true
			continue
		}
		m := Mark{ID: an.ID, Color: markColor(an.Color, a.theme()), HasNote: strings.TrimSpace(an.Note) != ""}
		for _, r := range an.Rects {
			m.Rects = append(m.Rects, pdf.Rect{X0: r.X0, Y0: r.Y0, X1: r.X1, Y1: r.Y1})
		}
		marks[an.Page] = append(marks[an.Page], m)
	}
	b.viewer.SetMarks(marks, bookmarks)
}

// handleViewerEvents turns clicks and selections in the page into popups.
func (a *App) handleViewerEvents() {
	b := a.book
	for _, e := range b.viewer.Events() {
		switch e.Kind {
		case EventSelected:
			b.ann.popup = popupSelection
		case EventMarkClicked:
			b.ann.popup, b.ann.popupID = popupMark, e.ID
		case EventClicked:
			b.ann.popup = popupNone
		case EventLinkClicked:
			b.ann.popup = popupNone
			a.openLink(e.Link)
		}
	}
}

func (a *App) copyText(gtx layout.Context, s string) {
	if s == "" {
		return
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})
	a.flash("Copied")
}

func (a *App) selectionText() string {
	v := a.book.viewer
	page, s, e, ok := v.Selection()
	if !ok {
		return ""
	}
	if l := v.TextLayout(page); l != nil {
		return l.Text(s, e)
	}
	return ""
}

// highlightSelection stores the current selection as a highlight.
func (a *App) highlightSelection(c library.Color) (int64, bool) {
	b := a.book
	v := b.viewer
	page, s, e, ok := v.Selection()
	if !ok {
		return 0, false
	}
	l := v.TextLayout(page)
	if l == nil {
		return 0, false
	}
	an := library.Annotation{
		Path: b.doc.Path, Kind: library.AnnotHighlight, Page: page,
		Start: s, End: e, Text: l.Text(s, e), Color: c,
	}
	for _, r := range l.Rects(s, e) {
		// Text can bleed past the page edge; storage requires 0..1.
		c := library.Rect{X0: clampF(r.X0, 0, 1), Y0: clampF(r.Y0, 0, 1), X1: clampF(r.X1, 0, 1), Y1: clampF(r.Y1, 0, 1)}
		if c.X1 > c.X0 && c.Y1 > c.Y0 {
			an.Rects = append(an.Rects, c)
		}
	}
	if len(an.Rects) == 0 {
		return 0, false
	}
	id, err := a.db.AddAnnotation(an)
	if err != nil {
		a.flash("Could not save highlight: " + err.Error())
		return 0, false
	}
	v.ClearSelection()
	a.loadAnnots()
	return id, true
}

func (a *App) toggleBookmark() {
	b := a.book
	page := b.viewer.CurrentPage()
	for _, an := range b.ann.annots {
		if an.Kind == library.AnnotBookmark && an.Page == page {
			if err := a.db.DeleteAnnotation(an.ID); err != nil {
				a.flash(err.Error())
			}
			a.loadAnnots()
			return
		}
	}
	if _, err := a.db.AddAnnotation(library.Annotation{
		Path: b.doc.Path, Kind: library.AnnotBookmark, Page: page, Start: -1, End: -1,
	}); err != nil {
		a.flash("Could not add bookmark: " + err.Error())
	}
	a.loadAnnots()
}

func (a *App) pageBookmarked() bool {
	b := a.book
	page := b.viewer.CurrentPage()
	for _, an := range b.ann.annots {
		if an.Kind == library.AnnotBookmark && an.Page == page {
			return true
		}
	}
	return false
}

func (a *App) openNote(gtx layout.Context, id int64) {
	b := a.book
	b.ann.noteFor = id
	b.ann.noteEd.SetText(b.ann.byID[id].Note)
	b.ann.noteEd.SetCaret(len([]rune(b.ann.noteEd.Text())), len([]rune(b.ann.noteEd.Text())))
	b.ann.popup = popupNone
	gtx.Execute(key.FocusCmd{Tag: &b.ann.noteEd})
}

func (a *App) saveNote() {
	b := a.book
	an, ok := b.ann.byID[b.ann.noteFor]
	b.ann.noteFor = 0
	if !ok {
		return
	}
	if err := a.db.UpdateAnnotation(an.ID, strings.TrimSpace(b.ann.noteEd.Text()), an.Color); err != nil {
		a.flash("Could not save note: " + err.Error())
	}
	a.loadAnnots()
}

// handleAnnotClicks processes popup, note editor and notes-tab input.
func (a *App) handleAnnotClicks(gtx layout.Context) {
	b := a.book
	u := &b.ann
	for i, c := range annotColors {
		if !u.swatches[i].Clicked(gtx) {
			continue
		}
		switch u.popup {
		case popupSelection:
			a.highlightSelection(c)
		case popupMark:
			an := u.byID[u.popupID]
			_ = a.db.UpdateAnnotation(an.ID, an.Note, c)
			a.loadAnnots()
		}
		u.popup = popupNone
	}
	if u.btnNote.Clicked(gtx) {
		switch u.popup {
		case popupSelection:
			if id, ok := a.highlightSelection(library.ColorYellow); ok {
				a.openNote(gtx, id)
			}
		case popupMark:
			a.openNote(gtx, u.popupID)
		}
	}
	if u.btnCopy.Clicked(gtx) {
		if u.popup == popupSelection {
			a.copyText(gtx, a.selectionText())
		} else {
			a.copyText(gtx, u.byID[u.popupID].Text)
		}
		u.popup = popupNone
	}
	if u.btnDel.Clicked(gtx) && u.popup == popupMark {
		if err := a.db.DeleteAnnotation(u.popupID); err != nil {
			a.flash(err.Error())
		}
		u.popup = popupNone
		a.loadAnnots()
	}
	if u.btnSave.Clicked(gtx) {
		a.saveNote()
	}
	if u.btnCancel.Clicked(gtx) {
		u.noteFor = 0
	}
	// Ctrl+Enter saves, Escape cancels while editing a note.
	for u.noteFor != 0 {
		ev, ok := gtx.Event(
			key.Filter{Focus: &u.noteEd, Name: key.NameReturn, Required: ctrlMod},
			key.Filter{Focus: &u.noteEd, Name: key.NameEnter, Required: ctrlMod}, // keypad Enter
			key.Filter{Focus: &u.noteEd, Name: key.NameEscape},
		)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			if e.Name == key.NameEscape {
				u.noteFor = 0
			} else {
				a.saveNote()
			}
		}
	}
	for _, r := range u.rows {
		if r.click.Clicked(gtx) {
			if an, ok := u.byID[r.id]; ok {
				a.goToRange(an.Page, an.Start, an.End)
				if an.Kind == library.AnnotHighlight && !b.reflow.on { // no popups in reflow
					u.popup, u.popupID = popupMark, an.ID
				}
			}
		}
	}
	select {
	case p := <-u.exportCh:
		u.exporting = false
		if p != "" {
			a.export(p)
		}
	default:
	}
	// A request made while a save dialog is open is dropped, not kept for
	// later (it used to open a second dialog when the first closed).
	want := u.btnExport.Clicked(gtx) || u.exportNow
	u.exportNow = false
	if want && !u.exporting && len(u.annots) > 0 {
		u.exporting = true
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(`/\:*?"<>|`, r) {
				return '-'
			}
			return r
		}, b.title) + ".md"
		home, _ := os.UserHomeDir()
		go func(ch chan<- string) {
			out, err := exec.Command("zenity", "--file-selection", "--save", "--confirm-overwrite",
				"--title=Export notes", "--filename="+filepath.Join(home, name),
				"--file-filter=Markdown | *.md").Output()
			if errors.Is(err, exec.ErrNotFound) {
				// flash touches UI state; hand the message to the UI goroutine
				a.msgCh <- "No save dialog found: install zenity to export notes"
			}
			if err != nil {
				ch <- ""
			} else {
				ch <- strings.TrimSpace(string(out))
			}
			a.invalidate()
		}(u.exportCh)
	}
}

func (a *App) export(path string) {
	b := a.book
	var chapters []library.ExportChapter
	for _, it := range b.contents() { // the detected chapters too, as the Contents tab shows
		if it.Page >= 0 {
			chapters = append(chapters, library.ExportChapter{Title: it.Title, Page: it.Page, Depth: it.Depth})
		}
	}
	var buf bytes.Buffer
	if err := library.ExportMarkdownPages(&buf, b.title, b.author, chapters, b.ann.annots, a.pageName); err != nil {
		a.flash("Export failed: " + err.Error())
		return
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		a.flash("Export failed: " + err.Error())
		return
	}
	a.flash("Notes exported to " + shortPath(path))
}

// ---------------------------------------------------------------- layout

// layoutAnnotOverlays draws the popup and the note editor over the pages.
// It runs inside the viewer's area, so positions are viewer coordinates.
func (a *App) layoutAnnotOverlays(gtx layout.Context, pal palette) {
	b := a.book
	u := &b.ann
	if u.noteFor != 0 {
		a.layoutNoteEditor(gtx, pal)
		return
	}
	var anchor image.Rectangle
	switch u.popup {
	case popupSelection:
		anchor = b.viewer.SelectionBounds()
		if _, _, _, ok := b.viewer.Selection(); !ok {
			u.popup = popupNone
		}
	case popupMark:
		anchor = b.viewer.MarkBounds(u.popupID)
		if _, ok := u.byID[u.popupID]; !ok {
			u.popup = popupNone
		}
	}
	if u.popup == popupNone || anchor.Empty() {
		return
	}

	m := op.Record(gtx.Ops)
	pg := gtx
	pg.Constraints.Min = image.Point{}
	dims := layout.UniformInset(5).Layout(pg, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{}
		for i, c := range annotColors {
			i, c := i, c
			active := u.popup == popupMark && u.byID[u.popupID].Color == c
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.swatchButton(gtx, &u.swatches[i], swatch(c), active, pal)
			}))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sz := image.Pt(1, gtx.Dp(20))
				paint.FillShape(gtx.Ops, pal.barMuted, clip.Rect{Max: sz}.Op())
				return layout.Dimensions{Size: sz}
			})
		}))
		noteLabel := "Note"
		if u.popup == popupMark && strings.TrimSpace(u.byID[u.popupID].Note) != "" {
			noteLabel = "Edit note"
		}
		if u.popup == popupSelection && a.selectionWord() != "" {
			children = append(children, layout.Rigid(a.flatButton(&b.comfort.btnDefine, "Define", false, pal)))
		}
		children = append(children,
			layout.Rigid(a.flatButton(&u.btnNote, noteLabel, false, pal)),
			layout.Rigid(a.flatButton(&u.btnCopy, "Copy", false, pal)),
		)
		if u.popup == popupMark {
			children = append(children, layout.Rigid(a.flatButton(&u.btnDel, "Delete", false, pal)))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
	call := m.Stop()

	// Above the anchor when there is room, else below; kept inside the view.
	gap := gtx.Dp(8)
	at := image.Pt(anchor.Min.X+anchor.Dx()/2-dims.Size.X/2, anchor.Min.Y-dims.Size.Y-gap)
	if at.Y < gap {
		at.Y = anchor.Max.Y + gap
	}
	at.X = clampInt(at.X, gap, gtx.Constraints.Max.X-dims.Size.X-gap)
	at.Y = clampInt(at.Y, gap, gtx.Constraints.Max.Y-dims.Size.Y-gap)

	defer op.Offset(at).Push(gtx.Ops).Pop()
	r := gtx.Dp(10)
	elevate(gtx, pal, image.Rectangle{Max: dims.Size}, r, elevPopover)
	paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Op(gtx.Ops))
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.popupTag) // keep clicks on the popup off the page
	area.Pop()
	call.Add(gtx.Ops)
}

func (a *App) swatchButton(gtx layout.Context, c *widget.Clickable, col color.NRGBA, active bool, pal palette) layout.Dimensions {
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		sz := gtx.Dp(30)
		d := gtx.Dp(18)
		if c.Hovered() || active {
			paint.FillShape(gtx.Ops, pal.hover, clip.UniformRRect(image.Rect(0, 0, sz, sz), gtx.Dp(6)).Op(gtx.Ops))
		}
		o := (sz - d) / 2
		paint.FillShape(gtx.Ops, col, clip.Ellipse(image.Rect(o, o, o+d, o+d)).Op(gtx.Ops))
		if active {
			ring := gtx.Dp(2)
			paint.FillShape(gtx.Ops, pal.barFg, clip.Stroke{Path: clip.Ellipse(image.Rect(o-ring, o-ring, o+d+ring, o+d+ring)).Path(gtx.Ops), Width: float32(ring)}.Op())
		}
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(sz, sz)}
	})
}

func (a *App) layoutNoteEditor(gtx layout.Context, pal palette) {
	b := a.book
	u := &b.ann
	an := u.byID[u.noteFor]

	// dim the page and swallow clicks
	paint.FillShape(gtx.Ops, color.NRGBA{A: 90}, clip.Rect{Max: gtx.Constraints.Max}.Op())
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.noteTag)
	area.Pop()

	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w := min(gtx.Dp(520), gtx.Constraints.Max.X-gtx.Dp(32))
		gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
		gtx.Constraints.Min.Y = 0
		m := op.Record(gtx.Ops)
		dims := layout.UniformInset(18).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, "Note · page "+a.pageName(an.Page))
					l.Color = pal.barMuted
					return l.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							sz := image.Pt(gtx.Dp(3), gtx.Dp(40))
							paint.FillShape(gtx.Ops, swatch(an.Color), clip.Rect{Max: sz}.Op())
							return layout.Dimensions{Size: sz}
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								l := material.Body2(a.th, an.Text)
								l.MaxLines = 3
								l.Color = pal.barMuted
								return l.Layout(gtx)
							})
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					gtx.Constraints.Min.Y = gtx.Dp(120)
					gtx.Constraints.Max.Y = gtx.Dp(260)
					m := op.Record(gtx.Ops)
					d := layout.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						e := material.Editor(a.th, &u.noteEd, "Write your thoughts…")
						e.HintColor = pal.barMuted
						e.TextSize = tsLead
						return e.Layout(gtx)
					})
					call := m.Stop()
					paint.FillShape(gtx.Ops, pal.sidebar, clip.UniformRRect(image.Rectangle{Max: d.Size}, gtx.Dp(6)).Op(gtx.Ops))
					call.Add(gtx.Ops)
					return d
				}),
				layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(a.th, "Ctrl+Enter to save · Esc to cancel")
							l.Color = pal.barMuted
							return l.Layout(gtx)
						}),
						layout.Rigid(a.flatButton(&u.btnCancel, "Cancel", false, pal)),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btn := material.Button(a.th, &u.btnSave, "Save")
							btn.Background = pal.accent
							btn.Inset = layout.Inset{Top: 8, Bottom: 8, Left: 16, Right: 16}
							return btn.Layout(gtx)
						}),
					)
				}),
			)
		})
		call := m.Stop()
		elevate(gtx, pal, image.Rectangle{Max: dims.Size}, gtx.Dp(12), elevPopover)
		paint.FillShape(gtx.Ops, pal.bar, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(12)).Op(gtx.Ops))
		call.Add(gtx.Ops)
		return dims
	})
}

// layoutNotesTab lists the book's highlights and bookmarks.
func (a *App) layoutNotesTab(gtx layout.Context, pal palette) layout.Dimensions {
	b := a.book
	u := &b.ann
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 16, Right: 8, Top: 4, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						h, bm := 0, 0
						for _, an := range u.annots {
							if an.Kind == library.AnnotBookmark {
								bm++
							} else {
								h++
							}
						}
						msg := fmt.Sprintf("%d highlights · %d bookmarks", h, bm)
						if h+bm == 0 {
							msg = "Select text to highlight it.\nCtrl+B bookmarks a page."
						}
						l := material.Caption(a.th, msg)
						l.Color = pal.barMuted
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(u.annots) == 0 {
							return layout.Dimensions{}
						}
						return a.flatButton(&u.btnExport, "Export…", false, pal)(gtx)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(a.th, &u.notesList).Layout(gtx, len(u.rows), func(gtx layout.Context, i int) layout.Dimensions {
				return a.layoutNoteRow(gtx, u.rows[i], pal)
			})
		}),
	)
}

func (a *App) layoutNoteRow(gtx layout.Context, r *annotRow, pal palette) layout.Dimensions {
	an := a.book.ann.byID[r.id]
	return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return r.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 8, Bottom: 8, Left: 14, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						label := "Page " + a.pageName(an.Page)
						if an.Kind == library.AnnotBookmark {
							label = "Bookmark · " + label
						}
						l := material.Caption(a.th, label)
						l.Color = pal.barMuted
						return l.Layout(gtx)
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
			o := op.Offset(image.Pt(gtx.Dp(3), gtx.Dp(12))).Push(gtx.Ops)
			paint.FillShape(gtx.Ops, dot, clip.Ellipse(image.Rect(0, 0, d, d)).Op(gtx.Ops))
			o.Pop()
			call.Add(gtx.Ops)
			return dims
		})
	})
}
