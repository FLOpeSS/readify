package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/library"
)

// TestNotesSnapshots renders the notes lists and the library's views of
// them: the Notes tab by chapter, its filters and row actions, and the
// Highlights view newest first and by book, with a note edited in place.
//
//	SNAPSHOT_DIR=/tmp/shots READER_TEST_PDF=book.pdf go test ./internal/ui -run NotesSnapshots -v
func TestNotesSnapshots(t *testing.T) {
	a, shot, waitLibrary, router, book := newSnapRig(t)
	defer os.Remove(filepath.Join(os.Getenv("SNAPSHOT_DIR"), "tmp.png"))
	a.prefs.Theme = int(imgproc.ThemeLight)
	a.openAt(book, 0)
	shot("tmp", 1)
	waitReflow(a)
	b := a.book
	chs := a.chapters()
	pages := []int{0, 3, 8}
	if len(chs) >= 4 {
		pages = []int{chs[1].Page, chs[1].Page + 1, chs[3].Page}
	}
	notes := []string{"", "A narrator who writes from beyond the grave.", ""}
	colors := []library.Color{library.ColorYellow, library.ColorGreen, library.ColorBlue}
	for i, p := range pages {
		hl := addHighlight(t, a, p)
		_ = a.db.UpdateAnnotation(hl.ID, notes[i], colors[i])
	}
	a.loadAnnots()
	a.goToPage(pages[0])
	a.prefs.TOCOpen, b.tab = true, 2
	visible := func() { a.chrome.lastMove = time.Now() }
	visible()
	shot("n01-notes-tab-chapters", 6)

	hover := func(x, y float32) { router.Queue(pointer.Event{Kind: pointer.Move, Position: f32.Pt(x, y)}) }
	hover(140, 330)
	visible()
	shot("n02-notes-tab-row-actions", 4)
	hover(700, 400)

	b.ann.notes.bar.f.Colors = 1 << uint(library.ColorGreen)
	visible()
	shot("n03-notes-tab-filtered", 4)
	b.ann.notes.bar.f.Colors = 0

	a.closeBook()
	waitLibrary()
	v := a.libView
	v.view, v.dirty = viewHighlights, true
	shot("n04-highlights-newest", 6)
	v.hl.mode = hlByBook
	v.dirty = true
	shot("n05-highlights-by-book", 6)
	if len(v.hl.rows) > 0 {
		r := v.hl.rows[len(v.hl.rows)-1]
		v.hl.editID = r.ann.ID
		v.hl.noteEd.SetText(r.ann.Note)
		shot("n06-highlights-edit-note", 4)
		v.hl.editID = 0
		actsFor(v.hl.acts, r.ann.ID).confirming = true
		shot("n07-highlights-confirm-delete", 4)
		actsFor(v.hl.acts, r.ann.ID).confirming = false
	}
}
