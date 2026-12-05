package ui

import (
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/sneto/reader/internal/library"
)

// lastColor is the color H and the popup's Note use: the last one picked.
func (a *App) lastColor() library.Color {
	c := library.Color(a.prefs.HighlightColor)
	for _, k := range annotColors {
		if k == c {
			return c
		}
	}
	return library.ColorYellow
}

// addHighlight saves chars [s, e) of a page as a highlight in color c.
// A range that overlaps highlights already on the page merges with them,
// as in Apple Books: a color picked on a word inside a highlight
// recolors it instead of stacking a second mark, and notes are kept.
func (a *App) addHighlight(page, s, e int, c library.Color) (int64, bool) {
	b := a.book
	l := b.viewer.TextLayout(page)
	if l == nil || e <= s {
		return 0, false
	}
	a.prefs.HighlightColor = int(c)
	a.markDirty()

	var over []library.Annotation
	for _, an := range b.ann.annots {
		if an.Kind == library.AnnotHighlight && an.Page == page && an.Start < e && s < an.End {
			over = append(over, an)
		}
	}
	if len(over) == 1 && over[0].Start <= s && e <= over[0].End {
		a.recolor(over[0], c)
		return over[0].ID, true
	}
	var notes []string
	for _, an := range over {
		s, e = min(s, an.Start), max(e, an.End)
		if n := strings.TrimSpace(an.Note); n != "" {
			notes = append(notes, n)
		}
	}
	an := library.Annotation{
		Path: b.doc.Path, Kind: library.AnnotHighlight, Page: page,
		Start: s, End: e, Text: l.Text(s, e), Color: c, Note: strings.Join(notes, "\n\n"),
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
	for _, o := range over {
		_ = a.db.DeleteAnnotation(o.ID)
	}
	a.loadAnnots()
	return id, true
}

func (a *App) recolor(an library.Annotation, c library.Color) {
	a.prefs.HighlightColor = int(c)
	a.markDirty()
	if err := a.db.UpdateAnnotation(an.ID, an.Note, c); err != nil {
		a.flash("Could not change the color: " + err.Error())
	}
	a.loadAnnots()
}

// deleteHighlight removes a highlight and offers to put it back.
func (a *App) deleteHighlight(id int64) {
	b := a.book
	an, ok := b.ann.byID[id]
	b.ann.popup = popupNone
	if !ok {
		return
	}
	if err := a.db.DeleteAnnotation(id); err != nil {
		a.flash("Could not delete: " + err.Error())
		return
	}
	a.loadAnnots()
	a.flashUndo("Highlight deleted", func() {
		if err := a.db.RestoreAnnotation(an); err != nil {
			a.flash("Could not restore: " + err.Error())
		}
		if a.book == b {
			a.loadAnnots()
		}
	})
}

// dismissNote closes the note editor as Esc does: a changed note is saved,
// as Apple Books and Kindle do when the editor is dismissed. Only Cancel
// discards.
func (a *App) dismissNote() {
	u := &a.book.ann
	if an, ok := u.byID[u.noteFor]; ok && strings.TrimSpace(u.noteEd.Text()) != strings.TrimSpace(an.Note) {
		a.saveNote()
		return
	}
	u.noteFor = 0
}

// colorKey maps the keys 1–5 to a highlight color index, or -1.
func colorKey(name key.Name) int {
	if len(name) == 1 && name[0] >= '1' && name[0] <= '5' {
		return int(name[0] - '1')
	}
	return -1
}

// highlightKey handles the highlighting keys, which act on the current
// selection or the highlight whose popup is open:
//
//	H    highlight in the last color     1–5  highlight or recolor
//	N    highlight and add a note        Del  delete the highlight
//	Ctrl+Z  undo a delete
func (a *App) highlightKey(gtx layout.Context, e key.Event) bool {
	b := a.book
	u := &b.ann
	if e.Modifiers.Contain(ctrlMod) {
		if e.Name == "Z" && a.undo != nil {
			a.runUndo()
			return true
		}
		return false
	}
	if e.Modifiers.Contain(key.ModAlt) {
		return false
	}
	n := colorKey(e.Name)
	if u.popup == popupMark {
		an, ok := u.byID[u.popupID]
		if !ok {
			return false
		}
		switch {
		case n >= 0:
			a.recolor(an, annotColors[n])
		case e.Name == "H":
			a.recolor(an, a.lastColor())
		case e.Name == "N":
			a.openNote(gtx, an.ID)
			return true
		case e.Name == key.NameDeleteForward:
			a.deleteHighlight(an.ID)
		default:
			return false
		}
		u.popup = popupNone
		return true
	}
	if _, _, _, ok := b.viewer.Selection(); !ok || b.reflow.on {
		return false
	}
	c := a.lastColor()
	switch {
	case n >= 0:
		c = annotColors[n]
	case e.Name == "H":
	case e.Name == "N":
		if id, ok := a.highlightSelection(c); ok {
			a.openNote(gtx, id)
		}
		return true
	default:
		return false
	}
	a.highlightSelection(c)
	u.popup = popupNone
	return true
}
