package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSource implements TextSource with in-memory pages.
type fakeSource struct {
	pages []string
	errAt int   // page index that returns err; only used when err != nil
	err   error // error to return from PageText(errAt)
}

func (f *fakeSource) PageCount() int { return len(f.pages) }

func (f *fakeSource) PageText(i int) (string, error) {
	if f.err != nil && i == f.errAt {
		return "", f.err
	}
	return f.pages[i], nil
}

func newTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// newBook upserts a book with a unique path and returns it with ID set.
func newBook(t *testing.T, db *DB, name string, addedAt time.Time) Book {
	t.Helper()
	b := Book{
		Path:    filepath.Join(t.TempDir(), name+".pdf"),
		Title:   name,
		Author:  "Author of " + name,
		Pages:   1,
		Size:    1234,
		ModTime: time.Unix(1_600_000_000, 0),
		AddedAt: addedAt,
	}
	id, err := db.Upsert(b)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	b.ID = id
	return b
}

func TestUpsertInsertUpdate(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "book.pdf")

	// Insert with zero AddedAt -> set to now.
	b := Book{Path: path, Title: "Original", Author: "A", Pages: 10, Size: 100, ModTime: time.Unix(1_600_000_000, 0)}
	id, err := db.Upsert(b)
	if err != nil {
		t.Fatal(err)
	}
	got, err := db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.AddedAt.IsZero() {
		t.Error("AddedAt should be non-zero on insert")
	}
	if got.Path != cleanPath(path) {
		t.Errorf("Path = %q, want %q", got.Path, cleanPath(path))
	}
	if !got.IndexedAt.IsZero() || !got.LastOpened.IsZero() {
		t.Error("IndexedAt/LastOpened should be zero on fresh insert")
	}

	// TouchOpened, then index.
	opened := time.Unix(1_700_000_000, 0)
	if err := db.TouchOpened(id, opened); err != nil {
		t.Fatal(err)
	}
	if err := db.IndexBook(context.Background(), id, &fakeSource{pages: []string{"hello"}}, nil); err != nil {
		t.Fatal(err)
	}

	// Update with same Size and ModTime -> keeps AddedAt, LastOpened, IndexedAt.
	b2 := Book{Path: path, Title: "Renamed", Author: "B", Pages: 20, Size: 100, ModTime: time.Unix(1_600_000_000, 0)}
	id2, err := db.Upsert(b2)
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id {
		t.Errorf("update returned id %d, want %d", id2, id)
	}
	got, _ = db.Get(id)
	if got.Title != "Renamed" || got.Author != "B" || got.Pages != 20 {
		t.Errorf("fields not refreshed: %+v", got)
	}
	if !got.LastOpened.Equal(opened) {
		t.Errorf("LastOpened = %v, want %v", got.LastOpened, opened)
	}
	if got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be preserved when file unchanged")
	}
	if hits, _ := db.Search("hello", 10); len(hits) != 1 {
		t.Errorf("expected 1 hit after unchanged upsert, got %d", len(hits))
	}
}

func TestUpsertReindexResetOnModTimeChange(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "reset", time.Unix(1_500_000_000, 0))

	if err := db.IndexBook(context.Background(), b.ID, &fakeSource{pages: []string{"palavra única"}}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Get(b.ID); got.IndexedAt.IsZero() {
		t.Fatal("IndexedAt should be set after indexing")
	}
	if hits, _ := db.Search("palavra", 10); len(hits) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(hits))
	}

	// Same size, changed ModTime -> file changed -> reset.
	b2 := b
	b2.ModTime = b.ModTime.Add(time.Second)
	if _, err := db.Upsert(b2); err != nil {
		t.Fatal(err)
	}
	got, _ := db.Get(b.ID)
	if !got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be reset on ModTime change")
	}
	if hits, _ := db.Search("palavra", 10); len(hits) != 0 {
		t.Errorf("expected no hits after reindex reset, got %d", len(hits))
	}

	// Size change also resets.
	if err := db.IndexBook(context.Background(), b.ID, &fakeSource{pages: []string{"outra palavra"}}, nil); err != nil {
		t.Fatal(err)
	}
	b3 := b2
	b3.Size = b2.Size + 1
	if _, err := db.Upsert(b3); err != nil {
		t.Fatal(err)
	}
	got, _ = db.Get(b.ID)
	if !got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be reset on Size change")
	}
	if hits, _ := db.Search("palavra", 10); len(hits) != 0 {
		t.Errorf("expected no hits, got %d", len(hits))
	}
}

func TestBooksSorts(t *testing.T) {
	db := newTestDB(t)
	base := time.Unix(1_600_000_000, 0)

	// AddedAt order: a (oldest), b (middle), c (newest)
	a := newBook(t, db, "cherry", base)
	b := newBook(t, db, "Apple", base.Add(time.Minute))
	c := newBook(t, db, "banana", base.Add(2*time.Minute))

	books, err := db.Books(Query{Sort: SortAdded})
	if err != nil {
		t.Fatal(err)
	}
	if !equalIDs(idsOf(books), []int64{c.ID, b.ID, a.ID}) {
		t.Errorf("SortAdded = %v, want %v", idsOf(books), []int64{c.ID, b.ID, a.ID})
	}

	// SortTitle: case-insensitive: Apple, banana, cherry.
	books, _ = db.Books(Query{Sort: SortTitle})
	if !equalIDs(idsOf(books), []int64{b.ID, c.ID, a.ID}) {
		t.Errorf("SortTitle = %v, want %v", idsOf(books), []int64{b.ID, c.ID, a.ID})
	}

	// SortRecent: touch a (now), then b (later); c never opened -> last.
	now := time.Now()
	if err := db.TouchOpened(a.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := db.TouchOpened(b.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	books, _ = db.Books(Query{Sort: SortRecent})
	if !equalIDs(idsOf(books), []int64{b.ID, a.ID, c.ID}) {
		t.Errorf("SortRecent = %v, want %v", idsOf(books), []int64{b.ID, a.ID, c.ID})
	}
}

func TestBooksCollectionFilter(t *testing.T) {
	db := newTestDB(t)
	b1 := newBook(t, db, "one", time.Now())
	newBook(t, db, "two", time.Now())

	coll, err := db.CreateCollection("Grupo")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AddToCollection(b1.ID, coll); err != nil {
		t.Fatal(err)
	}

	books, err := db.Books(Query{Collection: coll})
	if err != nil {
		t.Fatal(err)
	}
	if !equalIDs(idsOf(books), []int64{b1.ID}) {
		t.Errorf("collection filter = %v, want %v", idsOf(books), []int64{b1.ID})
	}

	books, _ = db.Books(Query{})
	if len(books) != 2 {
		t.Errorf("expected 2 books, got %d", len(books))
	}
}

func TestBooksTextFilterAccent(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.Upsert(Book{
		Path:    filepath.Join(t.TempDir(), "Memórias.pdf"),
		Title:   "Memórias Póstumas de Brás Cubas",
		Author:  "Machado de Assis",
		Pages:   1,
		Size:    100,
		ModTime: time.Unix(1_600_000_000, 0),
		AddedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	newBook(t, db, "unrelated", time.Now())

	cases := []struct {
		text string
		want int
	}{
		{"memorias", 1},     // accent-insensitive, matches title
		{"MEMÓRIAS", 1},     // case + accent
		{"postumas", 1},     // accent-insensitive
		{"machado", 1},      // author
		{"memorias.pdf", 1}, // file name
		{"cubas", 1},        // title
		{"nao existe", 0},   // no match
		{"unrelated", 1},    // matches the other book
	}
	for _, c := range cases {
		books, err := db.Books(Query{Text: c.text})
		if err != nil {
			t.Fatalf("Books(%q): %v", c.text, err)
		}
		if len(books) != c.want {
			t.Errorf("Books(Text=%q) = %d books, want %d", c.text, len(books), c.want)
		}
	}
}

// ptBook creates and indexes a book with Portuguese sample text.
func ptBook(t *testing.T, db *DB) {
	t.Helper()
	b := newBook(t, db, "memorias", time.Now())
	src := &fakeSource{pages: []string{
		"Memórias póstumas de Brás Cubas.",
		"O pensante pensava muito. A memória do pensante.",
		"Uma palavra se forma assim: entra-\nnhas.",
	}}
	if err := db.IndexBook(context.Background(), b.ID, src, nil); err != nil {
		t.Fatal(err)
	}
}

func TestIndexAndSearchPortuguese(t *testing.T) {
	db := newTestDB(t)
	ptBook(t, db)

	if hits, err := db.Search("memorias", 10); err != nil || len(hits) == 0 {
		t.Fatalf("Search(memorias) = %d hits, err %v", len(hits), err)
	} else if hits[0].Page != 0 {
		t.Errorf("memorias page = %d, want 0", hits[0].Page)
	}

	if hits, err := db.Search("pensan", 10); err != nil || len(hits) == 0 {
		t.Fatalf("Search(pensan) = %d hits, err %v", len(hits), err)
	} else if hits[0].Page != 1 {
		t.Errorf("pensan page = %d, want 1", hits[0].Page)
	}

	if hits, err := db.Search(`"memória do pensante"`, 10); err != nil || len(hits) == 0 {
		t.Fatalf("Search(phrase) = %d hits, err %v", len(hits), err)
	} else if hits[0].Page != 1 {
		t.Errorf("phrase page = %d, want 1", hits[0].Page)
	}

	if hits, err := db.Search("entranhas", 10); err != nil || len(hits) == 0 {
		t.Fatalf("Search(entranhas) = %d hits, err %v", len(hits), err)
	} else if hits[0].Page != 2 {
		t.Errorf("entranhas page = %d, want 2", hits[0].Page)
	}
}

func TestSearchHostileQueries(t *testing.T) {
	db := newTestDB(t)
	ptBook(t, db)

	for _, q := range []string{`"`, `AND OR`, `*`, `(`, `a:b`, `-x`, ``, `   `, `foo : ( bar ) -`, `NEAR`, `NOT`, `"unterminated`, `(`} {
		hits, err := db.Search(q, 10)
		if err != nil {
			t.Errorf("Search(%q) returned error: %v", q, err)
		}
		if strings.TrimSpace(q) == "" && hits != nil {
			t.Errorf("Search(%q) should return nil hits, got %v", q, hits)
		}
	}
}

func TestSearchRanges(t *testing.T) {
	db := newTestDB(t)
	ptBook(t, db)

	hits, err := db.Search("pensante", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range hits {
		for _, r := range h.Ranges {
			if r[0] < 0 || r[1] > len(h.Snippet) || r[1] < r[0] {
				t.Errorf("invalid range %v in snippet %q", r, h.Snippet)
				continue
			}
			if !strings.EqualFold(h.Snippet[r[0]:r[1]], "pensante") {
				t.Errorf("range %v slices to %q, want pensante (snippet %q)", r, h.Snippet[r[0]:r[1]], h.Snippet)
				continue
			}
			found = true
		}
	}
	if !found {
		t.Error("no highlighted range for 'pensante'")
	}
}

func TestSearchBookOrdering(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "order", time.Now())
	pages := make([]string, 6)
	for i := range pages {
		pages[i] = "texto neutro"
	}
	pages[0] = "palavra aqui"
	pages[2] = "outra palavra"
	pages[5] = "palavra final"
	if err := db.IndexBook(context.Background(), b.ID, &fakeSource{pages: pages}, nil); err != nil {
		t.Fatal(err)
	}

	hits, err := db.SearchBook(b.ID, "palavra", 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, h := range hits {
		got = append(got, h.Page)
	}
	if !equalInts(got, []int{0, 2, 5}) {
		t.Errorf("SearchBook pages = %v, want [0 2 5]", got)
	}
}

func TestIndexBookCancellation(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "cancel", time.Now())
	src := &fakeSource{pages: make([]string, 100)}
	for i := range src.pages {
		src.pages[i] = "palavra de teste"
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		errCh <- db.IndexBook(ctx, b.ID, src, func(done, total int) {
			if done == 1 {
				close(started)
				cancel()
			}
		})
	}()
	<-started
	if err := <-errCh; err == nil {
		t.Fatal("expected cancellation error")
	}
	got, err := db.Get(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be zero after cancellation")
	}
}

func TestIndexBookSourceError(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "srcerr", time.Now())
	boom := errors.New("boom")
	src := &fakeSource{pages: []string{"a", "b", "c", "d"}, errAt: 2, err: boom}

	if err := db.IndexBook(context.Background(), b.ID, src, nil); err != boom {
		t.Fatalf("IndexBook err = %v, want %v", err, boom)
	}
	got, _ := db.Get(b.ID)
	if !got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be zero after source error")
	}
}

func TestConcurrentSearchDuringIndex(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "concurrent", time.Now())
	src := &fakeSource{pages: make([]string, 300)}
	for i := range src.pages {
		src.pages[i] = "a palavra repetida muitas vezes para o teste"
	}

	done := make(chan error, 1)
	go func() {
		done <- db.IndexBook(context.Background(), b.ID, src, nil)
	}()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := db.Search("palavra", 20); err != nil {
					t.Errorf("Search during index: %v", err)
					return
				}
				if _, err := db.Books(Query{}); err != nil {
					t.Errorf("Books during index: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Get(b.ID); got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be set after successful index")
	}
}

func TestCollectionsCRUD(t *testing.T) {
	db := newTestDB(t)

	if _, err := db.CreateCollection("   "); err == nil {
		t.Error("empty collection name should error")
	}
	fav, err := db.CreateCollection("  Favoritos  ")
	if err != nil {
		t.Fatal(err)
	}
	if fav == 0 {
		t.Error("collection id should be non-zero")
	}
	if _, err := db.CreateCollection("favoritos"); err == nil {
		t.Error("duplicate (case-insensitive) collection should error")
	}
	lidos, err := db.CreateCollection("Lidos")
	if err != nil {
		t.Fatal(err)
	}

	b1 := newBook(t, db, "b1", time.Now())
	b2 := newBook(t, db, "b2", time.Now())

	if err := db.AddToCollection(b1.ID, fav); err != nil {
		t.Fatal(err)
	}
	if err := db.AddToCollection(b1.ID, fav); err != nil { // idempotent
		t.Fatal(err)
	}
	if err := db.AddToCollection(b2.ID, fav); err != nil {
		t.Fatal(err)
	}

	cols, err := db.Collections()
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 2 {
		t.Fatalf("expected 2 collections, got %d", len(cols))
	}
	if cols[0].Name != "Favoritos" || cols[1].Name != "Lidos" {
		t.Errorf("sort = %q, %q", cols[0].Name, cols[1].Name)
	}
	if cols[0].Count != 2 {
		t.Errorf("Favoritos count = %d, want 2", cols[0].Count)
	}
	if cols[1].Count != 0 {
		t.Errorf("Lidos count = %d, want 0", cols[1].Count)
	}

	ids, err := db.BookCollections(b1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !equalIDs(ids, []int64{fav}) {
		t.Errorf("BookCollections = %v, want %v", ids, []int64{fav})
	}

	if err := db.RenameCollection(lidos, "  Lidos Recentes  "); err != nil {
		t.Fatal(err)
	}
	if err := db.RenameCollection(fav, "lidos recentes"); err == nil {
		t.Error("rename to duplicate should error")
	}
	if err := db.RenameCollection(fav, "   "); err == nil {
		t.Error("rename to empty should error")
	}

	if err := db.RemoveFromCollection(b1.ID, fav); err != nil {
		t.Fatal(err)
	}
	cols, _ = db.Collections()
	if cols[0].Count != 1 {
		t.Errorf("after remove, Favoritos count = %d, want 1", cols[0].Count)
	}

	if err := db.DeleteCollection(fav); err != nil {
		t.Fatal(err)
	}
	ids, _ = db.BookCollections(b2.ID)
	if len(ids) != 0 {
		t.Errorf("memberships should be removed on delete, got %v", ids)
	}
	cols, _ = db.Collections()
	if len(cols) != 1 {
		t.Errorf("expected 1 collection after delete, got %d", len(cols))
	}
}

func TestFolders(t *testing.T) {
	db := newTestDB(t)
	dir := t.TempDir()
	foo := filepath.Join(dir, "foo")
	bar := filepath.Join(dir, "bar")

	if err := db.AddFolder(foo); err != nil {
		t.Fatal(err)
	}
	if err := db.AddFolder(foo); err != nil { // idempotent
		t.Fatal(err)
	}
	if err := db.AddFolder(bar); err != nil {
		t.Fatal(err)
	}

	folders, err := db.Folders()
	if err != nil {
		t.Fatal(err)
	}
	if !equalStrings(folders, []string{bar, foo}) {
		t.Errorf("Folders = %v, want %v", folders, []string{bar, foo})
	}

	if err := db.RemoveFolder(foo); err != nil {
		t.Fatal(err)
	}
	folders, _ = db.Folders()
	if !equalStrings(folders, []string{bar}) {
		t.Errorf("Folders after remove = %v", folders)
	}
}

func TestScanFolder(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.pdf")
	write("B.PDF")    // uppercase extension
	write("note.txt") // non-PDF
	write("sub/c.pdf")
	write("sub/deep/d.pdf")
	write(".hidden/e.pdf")   // hidden dir
	write(".hiddenfile.pdf") // hidden file
	write("sub/.dot/x.pdf")  // hidden subdir

	// A symlinked directory must not be followed, and a symlinked .pdf ignored.
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "link")); err != nil {
		t.Logf("symlink: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "a.pdf"), filepath.Join(root, "linked.pdf")); err != nil {
		t.Logf("symlink: %v", err)
	}

	got, err := ScanFolder(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(root, "B.PDF"),
		filepath.Join(root, "a.pdf"),
		filepath.Join(root, "sub", "c.pdf"),
		filepath.Join(root, "sub", "deep", "d.pdf"),
	}
	sort.Strings(want)
	if !equalStrings(got, want) {
		t.Errorf("ScanFolder =\n  %v\nwant\n  %v", got, want)
	}
}

func TestGetNotFoundWrapsErrNoRows(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Get(12345)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("Get error should wrap sql.ErrNoRows, got %v", err)
	}
}

func TestByPathAndRemove(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "bypath", time.Now())

	got, ok, err := db.ByPath(b.Path)
	if err != nil || !ok {
		t.Fatalf("ByPath = %v, %v, %v", got, ok, err)
	}
	if got.ID != b.ID {
		t.Errorf("ByPath id = %d, want %d", got.ID, b.ID)
	}

	// Messy path is cleaned + made absolute.
	if _, ok, _ := db.ByPath(filepath.Join(filepath.Dir(b.Path), ".", "bypath.pdf")); !ok {
		t.Error("ByPath with messy path should resolve")
	}
	if _, ok, _ := db.ByPath(filepath.Join(t.TempDir(), "missing.pdf")); ok {
		t.Error("ByPath of missing path should be ok=false")
	}

	if err := db.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := db.ByPath(b.Path); ok {
		t.Error("book should be removed")
	}
}

func TestRemoveExcludedAndUnexclude(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "removed", time.Now())

	if err := db.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if ex, err := db.Excluded(b.Path); err != nil || !ex {
		t.Errorf("Excluded after Remove = %v, %v; want true, nil", ex, err)
	}

	// Removing an already-removed book is a no-op that keeps the exclusion.
	if err := db.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if ex, _ := db.Excluded(b.Path); !ex {
		t.Error("exclusion should survive a second Remove")
	}

	if err := db.Unexclude(b.Path); err != nil {
		t.Fatal(err)
	}
	if ex, err := db.Excluded(b.Path); err != nil || ex {
		t.Errorf("Excluded after Unexclude = %v, %v; want false, nil", ex, err)
	}
}

func TestExcludedCanonicalizesPath(t *testing.T) {
	db := newTestDB(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "rel.pdf")
	id, err := db.Upsert(Book{Path: path, Title: "rel", Author: "a", Pages: 1, Size: 10, ModTime: time.Unix(1_600_000_000, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Remove(id); err != nil {
		t.Fatal(err)
	}

	// A relative spelling resolves through the working directory to the same
	// canonical path.
	t.Chdir(dir)
	if ex, err := db.Excluded("rel.pdf"); err != nil || !ex {
		t.Errorf("Excluded(relative) = %v, %v; want true, nil", ex, err)
	}
	if ex, err := db.Excluded(filepath.Join(".", "rel.pdf")); err != nil || !ex {
		t.Errorf("Excluded(messy relative) = %v, %v; want true, nil", ex, err)
	}
	if ex, err := db.Excluded("other.pdf"); err != nil || ex {
		t.Errorf("Excluded(other) = %v, %v; want false, nil", ex, err)
	}
}

func TestNeedsIndexOrdering(t *testing.T) {
	db := newTestDB(t)
	a := newBook(t, db, "a", time.Unix(1_500_000_000, 0))
	b := newBook(t, db, "b", time.Unix(1_500_000_001, 0))
	c := newBook(t, db, "c", time.Unix(1_500_000_002, 0))

	if err := db.IndexBook(context.Background(), b.ID, &fakeSource{pages: []string{"x"}}, nil); err != nil {
		t.Fatal(err)
	}

	books, err := db.NeedsIndex()
	if err != nil {
		t.Fatal(err)
	}
	// Oldest AddedAt first: a then c (b already indexed).
	if !equalIDs(idsOf(books), []int64{a.ID, c.ID}) {
		t.Errorf("NeedsIndex = %v, want %v", idsOf(books), []int64{a.ID, c.ID})
	}
}

// --- helpers ---

func idsOf(books []Book) []int64 {
	ids := make([]int64, 0, len(books))
	for _, b := range books {
		ids = append(ids, b.ID)
	}
	return ids
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNormalizePageTextSoftBreaks(t *testing.T) {
	cases := []struct{ in, want string }{
		{"entra\x02nhas do sujeito", "entranhas do sujeito"},
		{"entra\x02\r\nnhas", "entranhas"},
		{"entra\x02 nhas", "entranhas"},
		{"entra\u00adnhas", "entranhas"},
		{"entra\u00ad\r\nnhas", "entranhas"},
		{"entra-\nnhas", "entranhas"},
		{"co\u00adoperação", "cooperação"},
		{"fim\x02", "fim"},
		{"fim\u00ad", "fim"},
		{"fim\x02.", "fim."},
	}
	for _, c := range cases {
		if got := normalizePageText(c.in); got != c.want {
			t.Errorf("normalizePageText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSearchFindsSoftBreakWord(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "softbreak", time.Now())
	src := &fakeSource{pages: []string{
		"os tecidos guardam as entra\x02nhas do sujeito.",
	}}
	if err := db.IndexBook(context.Background(), b.ID, src, nil); err != nil {
		t.Fatal(err)
	}

	hits, err := db.SearchBook(b.ID, "entranhas", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("SearchBook(entranhas) = %d hits, want 1", len(hits))
	}
	if hits[0].Page != 0 {
		t.Errorf("page = %d, want 0", hits[0].Page)
	}
	found := false
	for _, r := range hits[0].Ranges {
		if r[0] < 0 || r[1] > len(hits[0].Snippet) || r[1] < r[0] {
			t.Errorf("invalid range %v in snippet %q", r, hits[0].Snippet)
			continue
		}
		if hits[0].Snippet[r[0]:r[1]] == "entranhas" {
			found = true
		}
	}
	if !found {
		t.Errorf("no range covers entranhas in %q (ranges %v)", hits[0].Snippet, hits[0].Ranges)
	}
}

// hugeSource reports a page count too large to encode in the rowid.
type hugeSource struct{}

func (hugeSource) PageCount() int               { return 1 << pageShift }
func (hugeSource) PageText(int) (string, error) { return "", nil }

func TestIndexBookTooManyPages(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "huge", time.Now())
	if err := db.IndexBook(context.Background(), b.ID, hugeSource{}, nil); err == nil {
		t.Fatal("expected error for page count >= 1<<20")
	}
}

func TestMigrateOldSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")

	// Build an old-schema (version 1) database directly: the book_text FTS5
	// table holds rows with auto-assigned rowids, and a book is already marked
	// indexed. Opening it must chain 1 -> 2 -> 3.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	oldStmts := []string{
		`CREATE TABLE books (id INTEGER PRIMARY KEY, path TEXT NOT NULL UNIQUE, title TEXT NOT NULL, author TEXT NOT NULL, pages INTEGER NOT NULL, size INTEGER NOT NULL, mod_time INTEGER NOT NULL, added_at INTEGER NOT NULL, last_opened INTEGER NOT NULL, indexed_at INTEGER NOT NULL)`,
		`CREATE TABLE collections (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE UNIQUE INDEX idx_collections_name ON collections(name COLLATE NOCASE)`,
		`CREATE TABLE collection_books (book_id INTEGER NOT NULL, coll_id INTEGER NOT NULL, PRIMARY KEY (book_id, coll_id))`,
		`CREATE TABLE folders (path TEXT PRIMARY KEY)`,
		`CREATE VIRTUAL TABLE book_text USING fts5(book_id UNINDEXED, page UNINDEXED, body, tokenize='unicode61 remove_diacritics 2')`,
		`INSERT INTO books (path, title, author, pages, size, mod_time, added_at, last_opened, indexed_at) VALUES ('/a.pdf', 'A', 'x', 1, 100, 1000000, 1, 1, 12345)`,
		`INSERT INTO book_text (book_id, page, body) VALUES (1, 0, 'old stale text')`,
		`PRAGMA user_version = 1`,
	}
	for _, s := range oldStmts {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	got, err := db.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IndexedAt.IsZero() {
		t.Errorf("IndexedAt = %v, want zero after migration", got.IndexedAt)
	}
	if hits, _ := db.Search("stale", 10); len(hits) != 0 {
		t.Errorf("old text should be dropped, got %d hits", len(hits))
	}

	if err := db.IndexBook(context.Background(), 1, &fakeSource{pages: []string{"palavra nova"}}, nil); err != nil {
		t.Fatal(err)
	}
	hits, err := db.SearchBook(1, "palavra", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Page != 0 {
		t.Errorf("SearchBook after migration = %+v, want 1 hit on page 0", hits)
	}

	var v int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != schemaVersion {
		t.Errorf("user_version = %d, want %d", v, schemaVersion)
	}
}

func TestMigrate2To3KeepsIndexAndText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")

	// Build a version-2 database: rowid-encoded book_text, a book already
	// marked indexed, and FTS rows in place. Migrating to 3 must only add the
	// excluded table and leave the index and text untouched.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE books (id INTEGER PRIMARY KEY, path TEXT NOT NULL UNIQUE, title TEXT NOT NULL, author TEXT NOT NULL, pages INTEGER NOT NULL, size INTEGER NOT NULL, mod_time INTEGER NOT NULL, added_at INTEGER NOT NULL, last_opened INTEGER NOT NULL, indexed_at INTEGER NOT NULL)`,
		`CREATE TABLE collections (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE UNIQUE INDEX idx_collections_name ON collections(name COLLATE NOCASE)`,
		`CREATE TABLE collection_books (book_id INTEGER NOT NULL, coll_id INTEGER NOT NULL, PRIMARY KEY (book_id, coll_id))`,
		`CREATE TABLE folders (path TEXT PRIMARY KEY)`,
		bookTextDDL,
		`INSERT INTO books (path, title, author, pages, size, mod_time, added_at, last_opened, indexed_at) VALUES ('/a.pdf', 'A', 'x', 1, 100, 1000000, 1, 1, 12345)`,
	}
	for _, s := range stmts {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	if _, err := raw.Exec(`INSERT INTO book_text (rowid, book_id, page, body) VALUES (?, 1, 0, 'kept text stays')`, bookRowID(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	got, err := db.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be preserved going 2 -> 3")
	}
	if hits, _ := db.Search("kept", 10); len(hits) != 1 {
		t.Errorf("FTS rows should survive 2 -> 3, got %d hits", len(hits))
	}

	// The excluded table now exists and is empty, then usable.
	if ex, err := db.Excluded("/a.pdf"); err != nil || ex {
		t.Errorf("Excluded after 2 -> 3 = %v, %v; want false, nil", ex, err)
	}
	if err := db.Remove(1); err != nil {
		t.Fatal(err)
	}
	if ex, err := db.Excluded("/a.pdf"); err != nil || !ex {
		t.Errorf("Excluded after Remove = %v, %v; want true, nil", ex, err)
	}

	var v int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != schemaVersion {
		t.Errorf("user_version = %d, want %d", v, schemaVersion)
	}
}

func TestUpsertUnchangedDuringIndexKeepsPages(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "keep.pdf")
	b := Book{Path: path, Title: "keep", Author: "a", Pages: 300, Size: 100, ModTime: time.Unix(1_600_000_000, 0)}
	id, err := db.Upsert(b)
	if err != nil {
		t.Fatal(err)
	}

	src := &fakeSource{pages: make([]string, 300)}
	for i := range src.pages {
		src.pages[i] = fmt.Sprintf("palavra chave página %d", i)
	}

	upserted := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		errCh <- db.IndexBook(context.Background(), id, src, func(done, total int) {
			// After the first batch is committed, re-upsert the same (unchanged)
			// file. It must not delete the pages IndexBook already committed.
			if done >= batchSize+1 {
				select {
				case <-upserted:
				default:
					close(upserted)
					if _, err := db.Upsert(b); err != nil {
						t.Errorf("Upsert during index: %v", err)
					}
				}
			}
		})
	}()
	<-upserted
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}

	got, _ := db.Get(id)
	if got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be set after successful index")
	}

	hits, err := db.SearchBook(id, "palavra", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 300 {
		t.Fatalf("got %d hits, want 300 (pages deleted by unchanged upsert)", len(hits))
	}
	if hits[0].Page != 0 || hits[len(hits)-1].Page != 299 {
		t.Errorf("page range = [%d, %d], want [0, 299]", hits[0].Page, hits[len(hits)-1].Page)
	}
}

func TestIsUniqueConstraint(t *testing.T) {
	if isUniqueConstraint(errors.New("some other error")) {
		t.Error("a plain error is not a unique constraint")
	}
	db := newTestDB(t)
	if _, err := db.CreateCollection("dup"); err != nil {
		t.Fatal(err)
	}
	_, err := db.db.Exec(`INSERT INTO collections (name) VALUES ('dup')`)
	if err == nil {
		t.Fatal("expected a unique constraint violation")
	}
	if !isUniqueConstraint(err) {
		t.Errorf("expected unique constraint, got %v", err)
	}
}

// --- benchmarks ---

func benchSource(n int) *fakeSource {
	pages := make([]string, n)
	for i := range pages {
		var b strings.Builder
		for b.Len() < 2048 {
			b.WriteString("a palavra do pensante guarda memórias que se perdem ")
		}
		pages[i] = b.String()
	}
	return &fakeSource{pages: pages}
}

func BenchmarkIndex(b *testing.B) {
	db, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	src := benchSource(1000)
	id, err := db.Upsert(Book{Path: filepath.Join(b.TempDir(), "bench.pdf"), Title: "Bench", Pages: 1000, ModTime: time.Unix(1_600_000_000, 0)})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := db.IndexBook(context.Background(), id, src, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	db, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	src := benchSource(1000)
	id, err := db.Upsert(Book{Path: filepath.Join(b.TempDir(), "bench.pdf"), Title: "Bench", Pages: 1000, ModTime: time.Unix(1_600_000_000, 0)})
	if err != nil {
		b.Fatal(err)
	}
	if err := db.IndexBook(context.Background(), id, src, nil); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := db.Search("palavra", 20); err != nil {
			b.Fatal(err)
		}
	}
}

// benchBookPages builds a shared TextSource where the common word "palavra"
// appears on every page, so a naive SearchBook would scan every book first.
func benchBookPages(pages int) *fakeSource {
	src := &fakeSource{pages: make([]string, pages)}
	for i := range src.pages {
		var b strings.Builder
		for b.Len() < 1024 {
			b.WriteString("palavra comum que aparece em todos os livros ")
		}
		src.pages[i] = b.String()
	}
	return src
}

func BenchmarkSearchBookManyBooks(b *testing.B) {
	db, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	const nBooks = 150
	src := benchBookPages(30)
	var firstID int64
	for i := 0; i < nBooks; i++ {
		id, err := db.Upsert(Book{Path: filepath.Join(b.TempDir(), fmt.Sprintf("b%d.pdf", i)), Title: "b", Pages: 30, ModTime: time.Unix(1_600_000_000, 0)})
		if err != nil {
			b.Fatal(err)
		}
		if i == 0 {
			firstID = id
		}
		if err := db.IndexBook(context.Background(), id, src, nil); err != nil {
			b.Fatal(err)
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := db.SearchBook(firstID, "palavra", 20); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRemoveManyBooks(b *testing.B) {
	db, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	const nBooks = 150
	src := &fakeSource{pages: []string{"palavra", "outra palavra", "mais palavra"}}
	ids := make([]int64, 0, nBooks)
	next := 0
	add := func() int64 {
		path := filepath.Join(b.TempDir(), fmt.Sprintf("r%d.pdf", next))
		next++
		id, err := db.Upsert(Book{Path: path, Title: "r", Pages: 3, ModTime: time.Unix(1_600_000_000, 0)})
		if err != nil {
			b.Fatal(err)
		}
		if err := db.IndexBook(context.Background(), id, src, nil); err != nil {
			b.Fatal(err)
		}
		return id
	}
	for i := 0; i < nBooks; i++ {
		ids = append(ids, add())
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		id := ids[len(ids)-1]
		ids = ids[:len(ids)-1]

		b.StartTimer()
		err := db.Remove(id)
		b.StopTimer()
		if err != nil {
			b.Fatal(err)
		}

		ids = append(ids, add())
	}
}
