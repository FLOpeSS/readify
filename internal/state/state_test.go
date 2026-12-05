package state

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	s, err := Load(path)
	if err != nil {
		t.Fatalf("Load(missing) err = %v", err)
	}

	pdf := filepath.Join(dir, "book.pdf")
	opened := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	b := BookState{
		Page:       3,
		Shown:      5,
		Offset:     0.5,
		Zoom:       1.5,
		Crop:       true,
		PageCount:  10,
		Title:      "Test Book",
		LastOpened: opened,
	}
	s.SetBook(pdf, b)
	s.SetPrefs(Prefs{Theme: 1, TOCOpen: true})
	if err := s.Save(); err != nil {
		t.Fatalf("Save err = %v", err)
	}

	s2, err := Load(path)
	if err != nil {
		t.Fatalf("Load err = %v", err)
	}
	got, ok := s2.Book(pdf)
	if !ok {
		t.Fatalf("Book(%q) not found after reload", pdf)
	}
	if got.Page != b.Page || got.Shown != b.Shown || got.Offset != b.Offset || got.Zoom != b.Zoom ||
		got.Crop != b.Crop || got.PageCount != b.PageCount || got.Title != b.Title ||
		!got.LastOpened.Equal(b.LastOpened) {
		t.Errorf("Book round-trip mismatch: got %+v, want %+v", got, b)
	}
	if p := s2.Prefs(); p.Theme != 1 || p.TOCOpen != true {
		t.Errorf("Prefs round-trip mismatch: got %+v", p)
	}
}

func TestLoadMissingFile(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("Load(missing) err = %v, want nil", err)
	}
	if _, ok := s.Book("any.pdf"); ok {
		t.Errorf("missing store should have no books")
	}
}

func TestLoadCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err == nil {
		t.Fatalf("Load(corrupt) err = nil, want non-nil")
	}
	if _, ok := s.Book("any.pdf"); ok {
		t.Errorf("corrupt store should have no books")
	}
}

func TestRecent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	mk := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	f1 := mk("a.pdf")
	f2 := mk("b.pdf")
	f3 := mk("c.pdf")
	ghost := filepath.Join(dir, "ghost.pdf") // never created

	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	s.SetBook(f1, BookState{LastOpened: base})
	s.SetBook(f2, BookState{LastOpened: base.Add(3 * time.Hour)})
	s.SetBook(f3, BookState{LastOpened: base.Add(1 * time.Hour)})
	s.SetBook(ghost, BookState{LastOpened: base.Add(4 * time.Hour)})

	rec := s.Recent(10)
	if len(rec) != 3 {
		t.Fatalf("Recent(10) len = %d, want 3", len(rec))
	}
	wantOrder := []string{f2, f3, f1}
	for i, want := range wantOrder {
		if rec[i].Path != want {
			t.Errorf("Recent[%d].Path = %q, want %q", i, rec[i].Path, want)
		}
	}

	if got := s.Recent(2); len(got) != 2 {
		t.Errorf("Recent(2) len = %d, want 2", len(got))
	}
	if got := s.Recent(0); got != nil {
		t.Errorf("Recent(0) = %v, want nil", got)
	}
}

func TestRelativeAndAbsoluteKeysMatch(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)

	s, err := Load(statePath)
	if err != nil {
		t.Fatal(err)
	}
	b := BookState{Page: 7}
	s.SetBook("book.pdf", b)

	abs := filepath.Join(dir, "book.pdf")
	got, ok := s.Book(abs)
	if !ok {
		t.Fatalf("Book(absolute) not found for relative key")
	}
	if got.Page != 7 {
		t.Errorf("got Page %d, want 7", got.Page)
	}
}

func TestConcurrentSetBook(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s.SetBook(fmt.Sprintf("book-%d.pdf", i), BookState{Page: i})
		}(i)
	}
	wg.Wait()

	for i := 0; i < 200; i++ {
		if b, ok := s.Book(fmt.Sprintf("book-%d.pdf", i)); !ok || b.Page != i {
			t.Fatalf("book %d: ok=%v page=%d", i, ok, b.Page)
		}
	}
}

func TestSaveCapsAt500(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 501; i++ {
		p := filepath.Join(dir, fmt.Sprintf("b%03d.pdf", i))
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		s.SetBook(p, BookState{LastOpened: base.Add(time.Duration(i) * time.Second)})
	}
	if err := s.Save(); err != nil {
		t.Fatalf("Save err = %v", err)
	}

	s2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s2.Recent(1000)); got != 500 {
		t.Errorf("after cap, Recent(1000) len = %d, want 500", got)
	}
}

// TestCurrentPage: the library reports the page the reader showed, not the
// scroll anchor, which is often the tail of the page before.
func TestCurrentPage(t *testing.T) {
	for _, c := range []struct {
		b    BookState
		want int
	}{
		{BookState{Page: 40, Offset: 0.99, Shown: 42}, 41}, // anchor in the gap above page 42
		{BookState{Page: 40}, 40},                          // saved before Shown existed
		{BookState{Page: 0, Shown: 1}, 0},
	} {
		if got := c.b.CurrentPage(); got != c.want {
			t.Errorf("%+v: CurrentPage() = %d, want %d", c.b, got, c.want)
		}
	}
}
