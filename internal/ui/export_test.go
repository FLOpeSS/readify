package ui

import (
	"strings"
	"testing"
)

// TestCopyAsMarkdown: the Notes tab's Copy as Markdown and the library's
// per-book copy put the export, front matter first, on the clipboard.
func TestCopyAsMarkdown(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	b := a.book
	path := b.doc.Path
	h := addHighlight(t, a, 2)
	a.prefs.TOCOpen, b.tab = true, 2
	frame, router := framer(a)
	frame()

	clip := func() string {
		t.Helper()
		_, data, ok := router.WriteClipboard()
		if !ok {
			t.Fatal("nothing written to the clipboard")
		}
		return string(data)
	}
	check := func(where, md string) {
		t.Helper()
		if !strings.HasPrefix(md, "---\ntitle: ") || !strings.Contains(md, "\nsource: ") || !strings.Contains(md, "\nexported: ") {
			t.Errorf("%s: no front matter:\n%.300s", where, md)
		}
		if !strings.Contains(md, "> "+strings.Fields(h.Text)[0]) {
			t.Errorf("%s: the highlight is missing:\n%s", where, md)
		}
	}

	b.ann.notes.btnCopyMD.Click()
	frame()
	check("Notes tab", clip())
	if a.errMsg != "Copied" {
		t.Errorf("flash = %q, want Copied", a.errMsg)
	}

	a.closeBook()
	v := a.libView
	v.view, v.dirty = viewHighlights, true
	frame()
	if len(v.hl.books) != 1 {
		t.Fatalf("books with highlights = %d, want 1", len(v.hl.books))
	}
	v.hl.books[0].copy.Click()
	frame()
	md := clip()
	check("library", md)
	if !strings.Contains(md, path) {
		t.Errorf("library export does not name the file %s", path)
	}
}
