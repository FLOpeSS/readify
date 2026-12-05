package library

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func addHighlight(t *testing.T, db *DB, path string, page, start, end int) int64 {
	t.Helper()
	id, err := db.AddAnnotation(Annotation{
		Path: path, Kind: AnnotHighlight, Page: page, Start: start, End: end,
		Rects: []Rect{{0, 0, 1, 1}}, Text: "text", Color: ColorYellow,
	})
	if err != nil {
		t.Fatalf("AddAnnotation(highlight): %v", err)
	}
	return id
}

func addBookmark(t *testing.T, db *DB, path string, page int) int64 {
	t.Helper()
	id, err := db.AddAnnotation(Annotation{
		Path: path, Kind: AnnotBookmark, Page: page, Start: -1, End: -1,
	})
	if err != nil {
		t.Fatalf("AddAnnotation(bookmark): %v", err)
	}
	return id
}

func TestAnnotationsOrdering(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "ord.pdf")

	// Insert shuffled so ordering by (page, start, id) is exercised, not
	// insertion order.
	h10 := addHighlight(t, db, path, 0, 10, 15)
	h2 := addHighlight(t, db, path, 0, 2, 5)
	bm := addBookmark(t, db, path, 0)
	hPage1 := addHighlight(t, db, path, 1, 0, 3)
	h5 := addHighlight(t, db, path, 0, 5, 9)

	anns, err := db.Annotations(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, a := range anns {
		got = append(got, a.ID)
	}
	// Bookmark (start -1) first on page 0, then highlights by start, then page 1.
	want := []int64{bm, h2, h5, h10, hPage1}
	if !equalIDs(got, want) {
		t.Errorf("Annotations order = %v, want %v", got, want)
	}
}

func TestAddAnnotationValidation(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "val.pdf")

	cases := []struct {
		name string
		a    Annotation
	}{
		{"negative page", Annotation{Path: path, Kind: AnnotHighlight, Page: -1, Start: 0, End: 1, Rects: []Rect{{0, 0, 1, 1}}}},
		{"highlight end == start", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 5, End: 5, Rects: []Rect{{0, 0, 1, 1}}}},
		{"highlight end < start", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 5, End: 3, Rects: []Rect{{0, 0, 1, 1}}}},
		{"highlight no rects", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 1}},
		{"rect x0 below 0", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 1, Rects: []Rect{{-0.1, 0, 1, 1}}}},
		{"rect x1 above 1", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 1, Rects: []Rect{{0, 0, 1.5, 1}}}},
		{"rect y1 below y0", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 1, Rects: []Rect{{0, 0.9, 1, 0.1}}}},
		{"rect x1 < x0", Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 1, Rects: []Rect{{0.8, 0, 0.2, 1}}}},
		{"bookmark start != -1", Annotation{Path: path, Kind: AnnotBookmark, Page: 0, Start: 0, End: -1}},
		{"bookmark end != -1", Annotation{Path: path, Kind: AnnotBookmark, Page: 0, Start: -1, End: 0}},
	}
	for _, c := range cases {
		if _, err := db.AddAnnotation(c.a); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}

	// A valid highlight and bookmark are accepted.
	if _, err := db.AddAnnotation(Annotation{Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 1, Rects: []Rect{{0, 0, 1, 1}}}); err != nil {
		t.Errorf("valid highlight rejected: %v", err)
	}
	if _, err := db.AddAnnotation(Annotation{Path: path, Kind: AnnotBookmark, Page: 0, Start: -1, End: -1}); err != nil {
		t.Errorf("valid bookmark rejected: %v", err)
	}
}

func TestAddAnnotationBookmarkIdempotent(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "bm.pdf")

	a := Annotation{Path: path, Kind: AnnotBookmark, Page: 3, Start: -1, End: -1, Text: "cap 3"}
	id1, err := db.AddAnnotation(a)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := db.AddAnnotation(a)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Errorf("bookmark not idempotent: %d != %d", id1, id2)
	}
	anns, err := db.Annotations(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 1 {
		t.Errorf("expected 1 annotation, got %d", len(anns))
	}
}

func TestUpdateDeleteAnnotation(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "upd.pdf")

	id, err := db.AddAnnotation(Annotation{
		Path: path, Kind: AnnotHighlight, Page: 0, Start: 0, End: 4,
		Rects: []Rect{{0, 0, 1, 1}}, Text: "hi", Color: ColorYellow,
	})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := db.Annotations(path)

	if err := db.UpdateAnnotation(id, "minha nota", ColorBlue); err != nil {
		t.Fatal(err)
	}
	anns, err := db.Annotations(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 1 {
		t.Fatalf("expected 1 annotation, got %d", len(anns))
	}
	a := anns[0]
	if a.Note != "minha nota" || a.Color != ColorBlue {
		t.Errorf("note/color = %q/%v, want %q/blue", a.Note, a.Color, "minha nota")
	}
	if a.Text != "hi" {
		t.Errorf("Update must not change Text, got %q", a.Text)
	}
	if !a.Created.Equal(before[0].Created) {
		t.Errorf("Update must not change Created")
	}
	if a.Updated.IsZero() {
		t.Error("Updated should be set after update")
	}

	if err := db.DeleteAnnotation(id); err != nil {
		t.Fatal(err)
	}
	anns, _ = db.Annotations(path)
	if len(anns) != 0 {
		t.Errorf("expected 0 after delete, got %d", len(anns))
	}
}

func TestAnnotationsCanonicalizePath(t *testing.T) {
	db := newTestDB(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "canon.pdf")
	id := addHighlight(t, db, path, 0, 0, 2)

	// A messy spelling resolves to the same canonical path.
	anns, err := db.Annotations(filepath.Join(dir, ".", "canon.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 1 || anns[0].ID != id {
		t.Errorf("messy path lookup = %+v, want id %d", anns, id)
	}

	// A relative spelling resolves through the working directory.
	t.Chdir(dir)
	anns, err = db.Annotations("canon.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 1 || anns[0].ID != id {
		t.Errorf("relative path lookup = %+v, want id %d", anns, id)
	}
}

func TestAnnotationsSurviveRemove(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "survive", time.Now())

	addHighlight(t, db, b.Path, 0, 0, 2)
	addBookmark(t, db, b.Path, 0)

	if err := db.Remove(b.ID); err != nil {
		t.Fatal(err)
	}

	anns, err := db.Annotations(b.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 2 {
		t.Errorf("annotations should survive Remove, got %d", len(anns))
	}

	// Re-adding the book brings the annotations back under the same path.
	b.ID = 0
	if _, err := db.Upsert(b); err != nil {
		t.Fatal(err)
	}
	anns, err = db.Annotations(b.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 2 {
		t.Errorf("annotations should persist after re-add, got %d", len(anns))
	}
}

func TestAnnotatedBooks(t *testing.T) {
	db := newTestDB(t)
	p1 := filepath.Join(t.TempDir(), "a.pdf")
	p2 := filepath.Join(t.TempDir(), "b.pdf")

	addHighlight(t, db, p1, 0, 0, 2)
	addHighlight(t, db, p1, 1, 0, 2)
	addBookmark(t, db, p1, 0)
	addHighlight(t, db, p2, 0, 0, 2)

	m, err := db.AnnotatedBooks()
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 {
		t.Fatalf("expected 2 paths, got %d", len(m))
	}
	if m[cleanPath(p1)] != (AnnotCount{Highlights: 2, Bookmarks: 1}) {
		t.Errorf("p1 count = %+v, want {2 1}", m[cleanPath(p1)])
	}
	if m[cleanPath(p2)] != (AnnotCount{Highlights: 1, Bookmarks: 0}) {
		t.Errorf("p2 count = %+v, want {1 0}", m[cleanPath(p2)])
	}
}

func TestColorString(t *testing.T) {
	got := []string{
		ColorYellow.String(), ColorGreen.String(), ColorBlue.String(),
		ColorPink.String(), ColorPurple.String(),
	}
	want := []string{"yellow", "green", "blue", "pink", "purple"}
	if !equalStrings(got, want) {
		t.Errorf("Color.String() = %v, want %v", got, want)
	}
}

func TestMigrate3To4KeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")

	// Build a version-3 database: books, FTS text, and an excluded path in
	// place. Migrating to 4 must only add the annotations table and leave the
	// rest untouched.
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
		`CREATE TABLE excluded (path TEXT PRIMARY KEY)`,
		bookTextDDL,
		`INSERT INTO books (path, title, author, pages, size, mod_time, added_at, last_opened, indexed_at) VALUES ('/a.pdf', 'A', 'x', 1, 100, 1000000, 1, 1, 12345)`,
		`INSERT INTO excluded (path) VALUES ('/removed.pdf')`,
	}
	for _, s := range stmts {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	if _, err := raw.Exec(`INSERT INTO book_text (rowid, book_id, page, body) VALUES (?, 1, 0, 'kept text stays')`, bookRowID(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`PRAGMA user_version = 3`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Books, FTS and excluded all survive.
	got, err := db.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.IndexedAt.IsZero() {
		t.Error("IndexedAt should be preserved going 3 -> 4")
	}
	if hits, _ := db.Search("kept", 10); len(hits) != 1 {
		t.Errorf("FTS rows should survive 3 -> 4, got %d hits", len(hits))
	}
	if ex, err := db.Excluded("/removed.pdf"); err != nil || !ex {
		t.Errorf("excluded should survive 3 -> 4 = %v, %v; want true, nil", ex, err)
	}

	// The annotations table now exists and is usable.
	if _, err := db.AddAnnotation(Annotation{Path: "/a.pdf", Kind: AnnotHighlight, Page: 0, Start: 0, End: 2, Rects: []Rect{{0, 0, 1, 1}}}); err != nil {
		t.Fatal(err)
	}
	anns, err := db.Annotations("/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 1 {
		t.Errorf("expected 1 annotation, got %d", len(anns))
	}

	var v int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != schemaVersion {
		t.Errorf("user_version = %d, want %d", v, schemaVersion)
	}
}

func TestExportMarkdown(t *testing.T) {
	chapters := []ExportChapter{
		{Title: "Intro", Page: 5, Depth: 0},
		{Title: "Sub Intro A", Page: 6, Depth: 1},
		{Title: "Part A", Page: 10, Depth: 0},
		{Title: "Sub A.1", Page: 12, Depth: 1},
		{Title: "Part B", Page: 20, Depth: 0},
		{Title: "Part C", Page: 30, Depth: 0},
	}

	hl := func(page int, text, note string, color Color) Annotation {
		return Annotation{Kind: AnnotHighlight, Page: page, Start: 0, End: 1, Text: text, Note: note, Color: color}
	}
	anns := []Annotation{
		hl(2, "# Important\nsecond line", "", ColorYellow),          // before first chapter
		hl(5, "plain text", "note one", ColorYellow),                // Intro (direct)
		hl(6, "> quoted", "", ColorYellow),                          // Sub Intro A
		hl(11, "1. first\n- dash\n+ plus\n* star", "", ColorYellow), // Part A (direct)
		hl(13, "green text", "line one\nline two", ColorGreen),      // Sub A.1
		hl(31, "tail", "", ColorYellow),                             // Part C
		{Kind: AnnotBookmark, Page: 7, Start: -1, End: -1, Text: "label"},
		{Kind: AnnotBookmark, Page: 15, Start: -1, End: -1},
	}

	want := `# Test Book
*Author Name*

> \# Important
> second line
> — p. 3 · yellow

## Intro

> plain text
> — p. 6 · yellow

note one

### Sub Intro A

> \> quoted
> — p. 7 · yellow

## Part A

> 1\. first
> \- dash
> \+ plus
> \* star
> — p. 12 · yellow

### Sub A.1

> green text
> — p. 14 · green

line one
line two

## Part C

> tail
> — p. 32 · yellow

## Bookmarks

- p. 8 — label
- p. 16
`
	var sb strings.Builder
	if err := ExportMarkdown(&sb, "Test Book", "Author Name", chapters, anns); err != nil {
		t.Fatal(err)
	}
	if sb.String() != want {
		t.Errorf("ExportMarkdown mismatch:\n--- got ---\n%s\n--- want ---\n%s", sb.String(), want)
	}
}

func TestExportMarkdownNoAuthor(t *testing.T) {
	anns := []Annotation{
		{Kind: AnnotHighlight, Page: 0, Start: 0, End: 1, Text: "hello", Color: ColorYellow},
	}
	want := "# Only Title\n\n> hello\n> — p. 1 · yellow\n"
	var sb strings.Builder
	if err := ExportMarkdown(&sb, "Only Title", "", nil, anns); err != nil {
		t.Fatal(err)
	}
	if sb.String() != want {
		t.Errorf("ExportMarkdown(no author) = %q, want %q", sb.String(), want)
	}
}

// TestExportMarkdownEdgeCases: an outline out of page order, line breaks in
// titles, and quoted or noted text that Markdown would otherwise read as
// structure (found in the reading-experience review).
func TestExportMarkdownEdgeCases(t *testing.T) {
	chapters := []ExportChapter{
		{Title: "Part Two", Page: 8, Depth: 0},
		{Title: "Part\nOne", Page: 1, Depth: 0},
		{Title: "1.1", Page: 2, Depth: 1},
	}
	hl := func(page int, text, note string) Annotation {
		return Annotation{Kind: AnnotHighlight, Page: page, Start: 0, End: 1, Text: text, Note: note, Color: ColorYellow}
	}
	anns := []Annotation{
		hl(2, "12. Twelve angry men\n1) first\nHeading text\n===\n```go\n<b>bold</b>", "# my note\n- a list item stays"),
		hl(9, "late", ""),
	}
	want := `# Book
*A \*B\**

## Part One

### 1.1

> 12\. Twelve angry men
> 1\) first
> Heading text
> \===
> \` + "```" + `go
> \<b>bold</b>
> — p. 3 · yellow

\# my note
- a list item stays

## Part Two

> late
> — p. 10 · yellow
`
	var sb strings.Builder
	if err := ExportMarkdown(&sb, "Book", "A *B*", chapters, anns); err != nil {
		t.Fatal(err)
	}
	if sb.String() != want {
		t.Errorf("ExportMarkdown mismatch:\n--- got ---\n%s\n--- want ---\n%s", sb.String(), want)
	}
}

// TestExportMarkdownPages cites pages by the numbers the book prints.
func TestExportMarkdownPages(t *testing.T) {
	anns := []Annotation{
		{Kind: AnnotHighlight, Page: 2, Start: 0, End: 1, Text: "preface", Color: ColorYellow},
		{Kind: AnnotHighlight, Page: 41, Start: 0, End: 1, Text: "body", Color: ColorYellow},
		{Kind: AnnotBookmark, Page: 41, Start: -1, End: -1},
	}
	name := func(p int) string {
		if p < 5 {
			return []string{"i", "ii", "iii", "iv", "v"}[p]
		}
		return strconv.Itoa(p - 4)
	}
	var sb strings.Builder
	if err := ExportMarkdownPages(&sb, "Book", "", nil, anns, name); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"> — p. iii · yellow", "> — p. 37 · yellow", "- p. 37\n"} {
		if !strings.Contains(sb.String(), want) {
			t.Errorf("export lacks %q:\n%s", want, sb.String())
		}
	}
}
