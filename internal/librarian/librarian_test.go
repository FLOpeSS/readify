package librarian

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sneto/reader/internal/covers"
	"github.com/sneto/reader/internal/library"
)

// waitIdle waits until the librarian reports it is not busy.
func waitIdle(t *testing.T, l *Librarian) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for l.Status().Busy {
		if time.Now().After(deadline) {
			t.Fatalf("librarian did not go idle; status %+v", l.Status())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestRemoveSticksAcrossRescan verifies that removing a book from the library
// records its path as excluded, so a later folder scan does not re-import it,
// and that an explicit AddFile brings it back.
func TestRemoveSticksAcrossRescan(t *testing.T) {
	src := "/usr/share/cups/data/form_english.pdf"
	if _, err := os.Stat(src); err != nil {
		t.Skip("form_english.pdf not available")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	dir := t.TempDir()
	copyPDF := func(name string) string {
		t.Helper()
		dst := filepath.Join(dir, name)
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	book := copyPDF("book.pdf")

	db, err := library.Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := New(db, func() {})
	defer l.Close()

	if err := db.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	l.Rescan()

	waitBook := func(path string) library.Book {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			b, ok, err := db.ByPath(path)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				return b
			}
			if time.Now().After(deadline) {
				t.Fatalf("book %s not imported; status %+v", path, l.Status())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	b := waitBook(book)
	waitIdle(t, l)

	if err := db.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if ex, err := db.Excluded(book); err != nil || !ex {
		t.Fatalf("path should be excluded after Remove: ex=%v err=%v", ex, err)
	}

	// Drop a sentinel into the watched folder so the next scan has visible
	// work: when the sentinel is imported we know the folder-scan phase has
	// completed, so the removed book's exclusion was already evaluated.
	sentinel := copyPDF("sentinel.pdf")
	l.Rescan()
	waitBook(sentinel)

	if _, ok, err := db.ByPath(book); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("removed book was re-imported by a folder scan")
	}

	// AddFile is an explicit user action and must bring the book back.
	got, err := l.AddFile(book)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == 0 {
		t.Fatal("AddFile returned no id")
	}
	if ex, _ := db.Excluded(book); ex {
		t.Error("AddFile should clear the exclusion")
	}
	if _, ok, _ := db.ByPath(book); !ok {
		t.Error("book should be back after AddFile")
	}
}

// TestRealBook runs the whole pipeline on a real PDF in a temporary
// library: import, cover, indexing, then search.
//
//	READER_TEST_PDF=/path/book.pdf go test ./internal/librarian -v
func TestRealBook(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	db, err := library.Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := New(db, func() {})
	defer l.Close()

	start := time.Now()
	b, err := l.AddFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("added %q (%d pages) in %v", b.Title, b.Pages, time.Since(start))

	deadline := time.Now().Add(30 * time.Second)
	for {
		got, err := db.Get(b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !got.IndexedAt.IsZero() && !l.Status().Busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not indexed in time; status %+v", l.Status())
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("imported + cover + indexed in %v", time.Since(start))
	if !covers.Exists(covers.Path(b.Path, b.Size, b.ModTime)) {
		t.Error("cover was not generated")
	}

	if h, _ := db.SearchBook(b.ID, "memorias postumas", 1); len(h) == 0 {
		t.Skip("the search checks need the Brás Cubas PDF used in development")
	}
	for _, q := range []string{"memorias postumas", "entranhas", "caniço pensan", `"errata pensante"`, "VIRGILIA"} {
		start := time.Now()
		hits, err := db.SearchBook(b.ID, q, 500)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if len(hits) == 0 {
			t.Errorf("%q: no hits", q)
			continue
		}
		h := hits[0]
		var marked []string
		for _, r := range h.Ranges {
			marked = append(marked, h.Snippet[r[0]:r[1]])
		}
		var pages []string
		for _, h := range hits[:min(len(hits), 8)] {
			pages = append(pages, strconv.Itoa(h.Page+1))
		}
		t.Logf("%-22q %3d pages in %6v (p. %s…); first: …%s… [%s]", q, len(hits), time.Since(start).Round(time.Microsecond),
			strings.Join(pages, ","), h.Snippet, strings.Join(marked, ", "))
	}
}
