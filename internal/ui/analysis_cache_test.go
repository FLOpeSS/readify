package ui

import (
	"testing"

	"github.com/sneto/reader/internal/reflow"
)

// TestReopenUsesAnalysisCache: the text analysis (Reflow blocks and the
// detected chapters) is saved on the first open and read back on the next,
// instead of analyzing every page again.
func TestReopenUsesAnalysisCache(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 0)
	waitReflow(a)
	file := a.book.file
	an, ok := reflow.LoadCache(file)
	if !ok {
		t.Fatal("the analysis was not cached after the first open")
	}
	if len(an.Blocks) != len(a.book.reflow.blocks) {
		t.Errorf("cached %d blocks, the book has %d", len(an.Blocks), len(a.book.reflow.blocks))
	}
	a.closeBookWait()

	// A marked analysis shows the second open reads the cache.
	mark := reflow.Analysis{
		Blocks:   []reflow.Block{{Kind: reflow.Heading, Text: "from the cache", Spans: []reflow.Span{{Page: 0, Start: 0, End: 1}}}},
		Chapters: []reflow.Chapter{{Title: "Cached chapter", Page: 0}},
	}
	if err := reflow.SaveCache(file, mark); err != nil {
		t.Fatal(err)
	}
	a.openAt(book, 0)
	waitReflow(a)
	if b := a.book.reflow.blocks; len(b) != 1 || b[0].Text != "from the cache" {
		t.Fatalf("second open has %d blocks, want the cached one", len(b))
	}
	if len(a.book.doc.Outline()) == 0 && (len(a.book.generatedTOC) != 1 || a.book.generatedTOC[0].Title != "Cached chapter") {
		t.Errorf("contents = %+v, want the cached chapter", a.book.generatedTOC)
	}
}
