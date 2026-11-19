// Package library stores the user's book collection, full-text index and
// watched folders in a local SQLite database. It is the single place the app
// keeps durable state about books; the UI reads from it while a background
// goroutine indexes page text, so every method is safe for concurrent use.
package library

import (
	"database/sql"
	"os"
	"path/filepath"
	"time"
)

// TextSource provides page text; *pdf.Document satisfies it. Tests use fakes.
type TextSource interface {
	PageCount() int
	PageText(i int) (string, error)
}

// Book is one entry in the library.
type Book struct {
	ID         int64
	Path       string // absolute, cleaned; unique
	Title      string
	Author     string
	Pages      int
	Size       int64     // file size in bytes
	ModTime    time.Time // file modification time
	AddedAt    time.Time
	LastOpened time.Time // zero if never opened
	IndexedAt  time.Time // zero = text not indexed yet
}

// Collection is a named group of books.
type Collection struct {
	ID    int64
	Name  string
	Count int // number of books in it
}

// Sort selects the ordering used by Books.
type Sort int

const (
	SortRecent Sort = iota // LastOpened desc (never-opened last), then AddedAt desc
	SortTitle              // case-insensitive title, then path
	SortAdded              // AddedAt desc
)

// Query filters and orders the result of Books.
type Query struct {
	Collection int64  // 0 = all books
	Text       string // case- AND accent-insensitive substring filter on title, author or file name; "" = no filter
	Sort       Sort
}

// Hit is one full-text search result.
type Hit struct {
	BookID  int64
	Path    string
	Title   string
	Page    int      // 0-based
	Snippet string   // plain text excerpt (~12-20 words) around the match, no markup, whitespace collapsed
	Ranges  [][2]int // byte ranges [start,end) inside Snippet of the matched terms, for highlighting
}

// DB is a handle to the library database. Create it with Open.
type DB struct {
	db *sql.DB
}

// DefaultPath returns $XDG_DATA_HOME/pdfreader/library.db, falling back to
// ~/.local/share/pdfreader/library.db.
func DefaultPath() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			base = filepath.Join(home, ".local", "share")
		}
	}
	if base == "" {
		base = "."
	}
	return filepath.Join(base, "pdfreader", "library.db")
}

// cleanPath makes p absolute and lexical-clean. It is used everywhere a path
// is stored or looked up so that a book is keyed by one canonical spelling.
func cleanPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

// bookCols is the column list, in scan order, shared by every book query.
const bookCols = "id, path, title, author, pages, size, mod_time, added_at, last_opened, indexed_at"

// timeToNano encodes a time.Time for storage; the zero time is stored as 0.
func timeToNano(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

// nanoToTime reverses timeToNano; 0 decodes to the zero time.
func nanoToTime(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

type rowScanner interface {
	Scan(dest ...any) error
}

// scanBook reads one row in bookCols order.
func scanBook(s rowScanner) (Book, error) {
	var b Book
	var modTime, addedAt, lastOpened, indexedAt int64
	if err := s.Scan(&b.ID, &b.Path, &b.Title, &b.Author, &b.Pages, &b.Size,
		&modTime, &addedAt, &lastOpened, &indexedAt); err != nil {
		return Book{}, err
	}
	b.ModTime = nanoToTime(modTime)
	b.AddedAt = nanoToTime(addedAt)
	b.LastOpened = nanoToTime(lastOpened)
	b.IndexedAt = nanoToTime(indexedAt)
	return b, nil
}
