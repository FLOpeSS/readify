package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// pageShift packs a book's page index (0-based) into the low bits of the FTS5
// rowid, so one book's text occupies a contiguous rowid range. Deleting or
// restricting a book's text is then a single rowid range rather than a full
// table scan over an unindexed book_id column. Pages are assumed < 1<<pageShift.
const pageShift = 20

// pageMask is (1<<pageShift)-1, the low bits holding the page index.
const pageMask = 1<<pageShift - 1

// schemaVersion is the current database schema version (PRAGMA user_version).
const schemaVersion = 7

// bookTextDDL is the FTS5 schema. book_id and page are kept UNINDEXED only to
// serve the JOIN and result columns; identity is encoded in the rowid.
const bookTextDDL = `CREATE VIRTUAL TABLE book_text USING fts5(
	book_id UNINDEXED,
	page UNINDEXED,
	body,
	tokenize='unicode61 remove_diacritics 2'
)`

// annotationsDDL stores highlights and bookmarks keyed by a book's canonical
// path (not book id), so they survive the book being removed and re-added.
// Rects are a JSON array; kind separates highlights (start/end char indices)
// from bookmarks (start/end = -1, no rects).
const annotationsDDL = `CREATE TABLE IF NOT EXISTS annotations (
	id      INTEGER PRIMARY KEY,
	path    TEXT NOT NULL,
	kind    INTEGER NOT NULL,
	page    INTEGER NOT NULL,
	start   INTEGER NOT NULL,
	end     INTEGER NOT NULL,
	rects   TEXT NOT NULL,
	text    TEXT NOT NULL,
	note    TEXT NOT NULL,
	color   INTEGER NOT NULL,
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL
)`

// annotationsIndexDDL indexes annotations by (path, page), the common lookup.
const annotationsIndexDDL = `CREATE INDEX IF NOT EXISTS idx_annotations_path_page ON annotations(path, page)`

// bookRowID returns the FTS5 rowid for page of a book.
func bookRowID(bookID int64, page int) int64 {
	return bookID<<pageShift | int64(page)
}

// bookRowRange returns the inclusive [lo, hi] rowid range holding a book's text.
func bookRowRange(bookID int64) (lo, hi int64) {
	lo = bookID << pageShift
	return lo, lo | pageMask
}

// Open opens (creating if needed) the library database at path, applies
// WAL mode, a 5s busy timeout and foreign keys, and creates the schema.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("creating library directory: %w", err)
	}

	dsn := path + "?_busy_timeout=5000&_foreign_keys=1"
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// A small pool is enough: one connection for the background indexer,
	// the rest for concurrent readers. WAL keeps readers from blocking the
	// writer and vice versa.
	sqldb.SetMaxOpenConns(4)
	sqldb.SetMaxIdleConns(4)

	db := &DB{db: sqldb}
	if err := db.initSchema(); err != nil {
		sqldb.Close()
		return nil, err
	}
	return db, nil
}

// Close closes the database.
func (db *DB) Close() error {
	if db == nil || db.db == nil {
		return nil
	}
	return db.db.Close()
}

func (db *DB) initSchema() error {
	// WAL is persistent in the file header; set it once before the first write.
	var mode string
	if err := db.db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return fmt.Errorf("enabling WAL mode: %w", err)
	}

	stmts := []string{
		`CREATE TABLE IF NOT EXISTS books (
			id          INTEGER PRIMARY KEY,
			path        TEXT NOT NULL UNIQUE,
			title       TEXT NOT NULL,
			author      TEXT NOT NULL,
			pages       INTEGER NOT NULL,
			size        INTEGER NOT NULL,
			mod_time    INTEGER NOT NULL,
			added_at    INTEGER NOT NULL,
			last_opened INTEGER NOT NULL,
			indexed_at  INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS collections (
			id   INTEGER PRIMARY KEY,
			name TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_collections_name ON collections(name COLLATE NOCASE)`,
		`CREATE TABLE IF NOT EXISTS collection_books (
			book_id INTEGER NOT NULL,
			coll_id INTEGER NOT NULL,
			PRIMARY KEY (book_id, coll_id)
		)`,
		`CREATE TABLE IF NOT EXISTS folders (
			path TEXT PRIMARY KEY
		)`,
		`CREATE TABLE IF NOT EXISTS excluded (
			path TEXT PRIMARY KEY
		)`,
		annotationsDDL,
		annotationsIndexDDL,
		chaptersDDL,
		readingDaysDDL,
	}
	for _, s := range stmts {
		if _, err := db.db.Exec(s); err != nil {
			return err
		}
	}

	return db.migrate()
}

// migrate brings the database up to schemaVersion by applying each pending
// schema step in order, so an old database chains 1 -> 2 -> 3 without skipping
// the intermediate migrations.
func (db *DB) migrate() error {
	var version int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version < 2 {
		if err := db.migrateTo2(); err != nil {
			return err
		}
	}
	if version < 3 {
		if err := db.migrateTo3(); err != nil {
			return err
		}
	}
	if version < 4 {
		if err := db.migrateTo4(); err != nil {
			return err
		}
	}
	if version < 5 {
		if err := db.migrateTo5(); err != nil {
			return err
		}
	}
	if version < 6 {
		if err := db.migrateTo6(); err != nil {
			return err
		}
	}
	if version < 7 {
		if err := db.migrateTo7(); err != nil {
			return err
		}
	}
	return db.ensureBookText()
}

// migrateTo2 brings book_text to the current rowid-encoded schema. A database
// whose book_text used auto-assigned rowids (and thus predates the rowid
// scheme) has that table dropped and every book marked unindexed, so the
// background indexer rebuilds the text. Indexes are otherwise untouched.
func (db *DB) migrateTo2() error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='book_text'`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		if _, err := tx.Exec(`DROP TABLE book_text`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(bookTextDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE books SET indexed_at = 0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 2`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateTo3 creates the excluded table only; it must not touch indexes or
// full-text rows, which a version-2 database already has.
func (db *DB) migrateTo3() error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS excluded (path TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 3`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateTo4 creates the annotations table and its index only; it must not
// touch books, text indexes or full-text rows, which a version-3 database
// already has.
func (db *DB) migrateTo4() error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(annotationsDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(annotationsIndexDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 4`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateTo5 records which version of the text each book was indexed
// with (books.text_version, 0 for all so far), so the indexer redoes books
// indexed before a change to normalizePageText while their old text stays
// searchable.
func (db *DB) migrateTo5() error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`ALTER TABLE books ADD COLUMN text_version INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 5`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateTo6 adds the table of remembered chapters; nothing else changes.
func (db *DB) migrateTo6() error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(chaptersDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 6`); err != nil {
		return err
	}
	return tx.Commit()
}

// ensureBookText creates book_text if it does not already exist, so opening a
// database that is already at the current version is idempotent.
func (db *DB) ensureBookText() error {
	var n int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='book_text'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := db.db.Exec(bookTextDDL); err != nil {
			return err
		}
	}
	return nil
}

// Upsert inserts or updates a book keyed by Path. On update it refreshes
// Title/Author/Pages/Size/ModTime but keeps ID, AddedAt, LastOpened. If Size
// or ModTime changed, the file changed: reset IndexedAt to zero and delete
// that book's indexed text. AddedAt is set to now on insert when zero.
// Returns the book ID.
func (db *DB) Upsert(b Book) (int64, error) {
	b.Path = cleanPath(b.Path)

	addedAt := b.AddedAt
	if addedAt.IsZero() {
		addedAt = time.Now()
	}

	// A single IMMEDIATE transaction both detects whether the file actually
	// changed and applies the upsert, so concurrent upserts of the same path
	// serialize (the write lock is taken up front) rather than racing.
	ctx := context.Background()
	conn, err := db.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			conn.ExecContext(ctx, "ROLLBACK")
		}
	}()

	var (
		id      int64
		oldSize int64
		oldMod  int64
	)
	err = conn.QueryRowContext(ctx, `SELECT id, size, mod_time FROM books WHERE path = ?`, b.Path).
		Scan(&id, &oldSize, &oldMod)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	changed := exists && (oldSize != b.Size || oldMod != timeToNano(b.ModTime))

	if !exists {
		res, err := conn.ExecContext(ctx, `
			INSERT INTO books (path, title, author, pages, size, mod_time, added_at, last_opened, indexed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0)`,
			b.Path, b.Title, b.Author, b.Pages, b.Size, timeToNano(b.ModTime), timeToNano(addedAt))
		if err != nil {
			return 0, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, err
		}
	} else {
		if _, err := conn.ExecContext(ctx, `
			UPDATE books SET
				title      = ?,
				author     = ?,
				pages      = ?,
				size       = ?,
				mod_time   = ?,
				indexed_at = CASE WHEN ? THEN 0 ELSE indexed_at END
			WHERE id = ?`,
			b.Title, b.Author, b.Pages, b.Size, timeToNano(b.ModTime), changed, id); err != nil {
			return 0, err
		}
	}

	// Only delete the full-text rows when the file actually changed. An
	// unchanged, still-indexing book must keep the pages IndexBook has already
	// committed.
	if changed {
		lo, hi := bookRowRange(id)
		if _, err := conn.ExecContext(ctx, `DELETE FROM book_text WHERE rowid BETWEEN ? AND ?`, lo, hi); err != nil {
			return 0, err
		}
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return 0, err
	}
	committed = true
	return id, nil
}

// Get returns the book with the given id, wrapping sql.ErrNoRows if missing.
func (db *DB) Get(id int64) (Book, error) {
	b, err := scanBook(db.db.QueryRow(`SELECT `+bookCols+` FROM books WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Book{}, fmt.Errorf("book %d not found: %w", id, sql.ErrNoRows)
		}
		return Book{}, err
	}
	return b, nil
}

// ByPath looks up a book by path (made absolute + cleaned first).
func (db *DB) ByPath(path string) (Book, bool, error) {
	b, err := scanBook(db.db.QueryRow(`SELECT `+bookCols+` FROM books WHERE path = ?`, cleanPath(path)))
	if errors.Is(err, sql.ErrNoRows) {
		return Book{}, false, nil
	}
	if err != nil {
		return Book{}, false, err
	}
	return b, true, nil
}

// Remove deletes the book, its text and collection memberships, and records
// the book's path as excluded so a folder scan does not re-import the file
// the user deliberately removed. It never touches the file on disk.
func (db *DB) Remove(id int64) error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var path string
	if err := tx.QueryRow(`SELECT path FROM books WHERE id = ?`, id).Scan(&path); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil // already gone
		}
		return err
	}

	lo, hi := bookRowRange(id)
	if _, err := tx.Exec(`DELETE FROM book_text WHERE rowid BETWEEN ? AND ?`, lo, hi); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM collection_books WHERE book_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM books WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO excluded (path) VALUES (?)`, path); err != nil {
		return err
	}
	return tx.Commit()
}

// Excluded reports whether path was removed by the user and must not be
// re-imported by folder scans. The path is canonicalized before lookup.
func (db *DB) Excluded(path string) (bool, error) {
	var n int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM excluded WHERE path = ?`, cleanPath(path)).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// Unexclude forgets a removal, e.g. when the user explicitly opens or adds
// the file again.
func (db *DB) Unexclude(path string) error {
	_, err := db.db.Exec(`DELETE FROM excluded WHERE path = ?`, cleanPath(path))
	return err
}

// TouchOpened records the last-opened time of a book.
func (db *DB) TouchOpened(id int64, t time.Time) error {
	_, err := db.db.Exec(`UPDATE books SET last_opened = ? WHERE id = ?`, timeToNano(t), id)
	return err
}

// Books returns the books matching q, in the order selected by q.Sort.
func (db *DB) Books(q Query) ([]Book, error) {
	query := `SELECT ` + bookCols + ` FROM books`
	var args []any
	if q.Collection != 0 {
		query += ` WHERE id IN (SELECT book_id FROM collection_books WHERE coll_id = ?)`
		args = append(args, q.Collection)
	}
	switch q.Sort {
	case SortTitle:
		query += ` ORDER BY title COLLATE NOCASE ASC, path COLLATE NOCASE ASC, id ASC`
	case SortAdded:
		query += ` ORDER BY added_at DESC, id ASC`
	default:
		query += ` ORDER BY last_opened DESC, added_at DESC, id ASC`
	}

	rows, err := db.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	text := strings.TrimSpace(q.Text)
	var filter string
	if text != "" {
		filter = foldForFilter(text)
	}

	var books []Book
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		if filter != "" && !matchesFilter(b, filter) {
			continue
		}
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if books == nil {
		books = []Book{}
	}
	return books, nil
}

// matchesFilter reports whether b's title, author or file name contains the
// already-normalized filter substring.
func matchesFilter(b Book, filter string) bool {
	if strings.Contains(foldForFilter(b.Title), filter) {
		return true
	}
	if strings.Contains(foldForFilter(b.Author), filter) {
		return true
	}
	return strings.Contains(foldForFilter(filepath.Base(b.Path)), filter)
}

// NeedsIndex returns books with zero IndexedAt, or indexed by an older
// textVersion, oldest AddedAt first.
func (db *DB) NeedsIndex() ([]Book, error) {
	rows, err := db.db.Query(`SELECT `+bookCols+` FROM books WHERE indexed_at = 0 OR text_version < ? ORDER BY added_at ASC, id ASC`, textVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var books []Book
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if books == nil {
		books = []Book{}
	}
	return books, nil
}
