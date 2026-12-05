package ui

// Copy as Markdown and Export from the library's Highlights view, for one
// book at a time: the book the view is filtered to, or a book heading.

import (
	"os"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/sneto/reader/internal/library"
)

// hlExport is the export state of the Highlights view (in hlView).
type hlExport struct {
	btnCopy, btnExport widget.Clickable // for the book filtered to
	ch                 chan string      // the save dialog's answer
	busy               bool             // a save dialog is open
	path               string           // the book being exported
}

// bookMarkdown is the Markdown export of one book's notes, as the Notes
// tab makes it, from what the library remembers of the book.
func (v *libraryView) bookMarkdown(path string) (string, error) {
	a := v.a
	anns, err := a.db.Annotations(path)
	if err != nil {
		return "", err
	}
	m := library.ExportMeta{Title: v.bookTitle(path), Source: path}
	if b, ok, _ := a.db.ByPath(path); ok {
		m.Title, m.Author = bookNames(b)
	}
	return notesMarkdown(m, v.hl.chapters[path], anns, loadLabels(path).Name)
}

// copyBook puts a book's notes on the clipboard as Markdown.
func (v *libraryView) copyBook(gtx layout.Context, path string) {
	md, err := v.bookMarkdown(path)
	if err != nil {
		v.a.flash("Copy failed: " + err.Error())
		return
	}
	v.a.copyText(gtx, md)
}

// exportBook asks where to save a book's notes; a request made while a
// dialog is open is dropped.
func (v *libraryView) exportBook(path string) {
	x := &v.hl.export
	if x.busy {
		return
	}
	if x.ch == nil {
		x.ch = make(chan string, 1)
	}
	x.busy, x.path = true, path
	v.a.askSavePath(v.bookTitle(path), x.ch)
}

// updateExport handles the copy and export buttons and the save dialog's
// answer.
func (v *libraryView) updateExport(gtx layout.Context) {
	h := &v.hl
	x := &h.export
	select {
	case p := <-x.ch:
		x.busy = false
		if p != "" {
			v.writeExport(x.path, p)
		}
	default:
	}
	if f := h.bar.f.Path; f != "" {
		if x.btnCopy.Clicked(gtx) {
			v.copyBook(gtx, f)
		}
		if x.btnExport.Clicked(gtx) {
			v.exportBook(f)
		}
	}
	for _, bk := range h.books {
		if bk.copy.Clicked(gtx) {
			v.copyBook(gtx, bk.path)
		}
		if bk.export.Clicked(gtx) {
			v.exportBook(bk.path)
		}
	}
}

func (v *libraryView) writeExport(book, file string) {
	md, err := v.bookMarkdown(book)
	if err == nil {
		err = os.WriteFile(file, []byte(md), 0o644)
	}
	if err != nil {
		v.a.flash("Export failed: " + err.Error())
		return
	}
	v.a.flash("Notes exported to " + shortPath(file))
}

// layoutExportButtons is Copy as Markdown and Export for one book.
func (v *libraryView) layoutExportButtons(gtx layout.Context, copyBtn, exportBtn *widget.Clickable, pal palette) layout.Dimensions {
	a := v.a
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(a.flatButton(copyBtn, "Copy as Markdown", false, pal)),
		layout.Rigid(a.flatButton(exportBtn, "Export…", false, pal)),
	)
}
