package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// chaptersDDL remembers each book's chapters (its outline, or the ones
// detected from headings) so the library can group a book's notes by
// chapter without opening it. Keyed by canonical path, like annotations.
const chaptersDDL = `CREATE TABLE IF NOT EXISTS book_chapters (
	path     TEXT PRIMARY KEY,
	chapters TEXT NOT NULL
)`

// Fold lowercases s and strips its accents, for matching typed text.
func Fold(s string) string { return foldForFilter(s) }

// NoteFilter narrows a list of highlights and bookmarks. The zero value
// lets everything through.
type NoteFilter struct {
	Colors   uint8  // one bit per Color shown (1<<c); 0 = every color
	NoteOnly bool   // only annotations with a note
	Path     string // only this book; "" = every book
	Query    string // words that must all appear in the quote or the note
}

// Active reports whether the filter hides anything.
func (f NoteFilter) Active() bool {
	return f.Colors != 0 || f.NoteOnly || f.Path != "" || strings.TrimSpace(f.Query) != ""
}

// Match reports whether a passes the filter. Bookmarks have no color, so a
// color filter hides them.
func (f NoteFilter) Match(a Annotation) bool {
	if f.Colors != 0 && (a.Kind != AnnotHighlight || f.Colors&(1<<uint(a.Color)) == 0) {
		return false
	}
	if f.NoteOnly && strings.TrimSpace(a.Note) == "" {
		return false
	}
	if f.Path != "" && cleanPath(f.Path) != a.Path {
		return false
	}
	words := strings.Fields(Fold(f.Query))
	if len(words) == 0 {
		return true
	}
	hay := Fold(strings.Join(strings.Fields(a.Text+" "+a.Note), " "))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// Filter returns the annotations that pass, in their order.
func (f NoteFilter) Filter(anns []Annotation) []Annotation {
	out := make([]Annotation, 0, len(anns))
	for _, a := range anns {
		if f.Match(a) {
			out = append(out, a)
		}
	}
	return out
}

// NoteGroup is the annotations of one chapter. Title is "" for the pages
// before the first chapter, or for a book with no chapters.
type NoteGroup struct {
	Title string
	Page  int // the chapter's first page; -1 for the untitled group
	Notes []Annotation
}

// GroupByChapter puts each annotation under the last chapter (top level or
// one below it, as the export's headings) that starts on or before its
// page. Groups follow the book; annotations keep their order within one.
func GroupByChapter(anns []Annotation, chapters []ExportChapter) []NoteGroup {
	var chs []ExportChapter
	for _, c := range chapters {
		if c.Depth <= 1 && c.Page >= 0 {
			chs = append(chs, c)
		}
	}
	sort.SliceStable(chs, func(i, j int) bool { return chs[i].Page < chs[j].Page })

	byChapter := map[int][]Annotation{}
	for _, a := range anns {
		i := sort.Search(len(chs), func(i int) bool { return chs[i].Page > a.Page }) - 1
		byChapter[i] = append(byChapter[i], a)
	}
	var out []NoteGroup
	if n := byChapter[-1]; len(n) > 0 {
		out = append(out, NoteGroup{Page: -1, Notes: n})
	}
	for i, c := range chs {
		if n := byChapter[i]; len(n) > 0 {
			out = append(out, NoteGroup{Title: oneLine(c.Title), Page: c.Page, Notes: n})
		}
	}
	return out
}

// SaveChapters remembers a book's chapters; an empty list forgets them.
func (db *DB) SaveChapters(path string, chs []ExportChapter) error {
	path = cleanPath(path)
	if len(chs) == 0 {
		_, err := db.db.Exec(`DELETE FROM book_chapters WHERE path = ?`, path)
		return err
	}
	b, err := json.Marshal(chs)
	if err != nil {
		return err
	}
	_, err = db.db.Exec(`INSERT INTO book_chapters (path, chapters) VALUES (?, ?)
		ON CONFLICT(path) DO UPDATE SET chapters = excluded.chapters`, path, string(b))
	return err
}

// Chapters returns the chapters remembered for a book, or nil.
func (db *DB) Chapters(path string) ([]ExportChapter, error) {
	var s string
	err := db.db.QueryRow(`SELECT chapters FROM book_chapters WHERE path = ?`, cleanPath(path)).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var chs []ExportChapter
	if err := json.Unmarshal([]byte(s), &chs); err != nil {
		return nil, err
	}
	return chs, nil
}

// AllHighlights returns every book's highlights (no bookmarks), newest
// first by creation.
func (db *DB) AllHighlights() ([]Annotation, error) {
	rows, err := db.db.Query(`SELECT `+annotationCols+` FROM annotations WHERE kind = ? ORDER BY created DESC, id DESC`,
		int(AnnotHighlight))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Annotation
	for rows.Next() {
		a, err := scanAnnotation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
