package library

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// isUniqueConstraint reports whether err is a SQLite unique- or primary-key
// constraint violation, so callers can map it to a "duplicate" error without
// masking real failures (busy, disk full, ...).
func isUniqueConstraint(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	return se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}

// CreateCollection creates a collection with a trimmed name, erroring if the
// name is empty or a duplicate (case-insensitive).
func (db *DB) CreateCollection(name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("collection name is empty")
	}
	var existing int64
	err := db.db.QueryRow(`SELECT id FROM collections WHERE name = ? COLLATE NOCASE`, name).Scan(&existing)
	if err == nil {
		return 0, fmt.Errorf("collection %q already exists", name)
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := db.db.Exec(`INSERT INTO collections (name) VALUES (?)`, name)
	if err != nil {
		// The unique index is the race-safe backstop: a concurrent insert of
		// the same name lands here as a unique-constraint violation.
		if isUniqueConstraint(err) {
			return 0, fmt.Errorf("collection %q already exists", name)
		}
		return 0, fmt.Errorf("creating collection %q: %w", name, err)
	}
	return res.LastInsertId()
}

// RenameCollection renames a collection, with the same validation as create.
func (db *DB) RenameCollection(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("collection name is empty")
	}
	var existing int64
	err := db.db.QueryRow(`SELECT id FROM collections WHERE name = ? COLLATE NOCASE AND id != ?`, name, id).Scan(&existing)
	if err == nil {
		return fmt.Errorf("collection %q already exists", name)
	}
	if err != sql.ErrNoRows {
		return err
	}
	if _, err := db.db.Exec(`UPDATE collections SET name = ? WHERE id = ?`, name, id); err != nil {
		// The UPDATE can also hit the unique index if another rename races us.
		if isUniqueConstraint(err) {
			return fmt.Errorf("collection %q already exists", name)
		}
		return fmt.Errorf("renaming collection %d: %w", id, err)
	}
	return nil
}

// DeleteCollection removes a collection and its memberships; books stay.
func (db *DB) DeleteCollection(id int64) error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM collection_books WHERE coll_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM collections WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Collections returns all collections, sorted by name (case-insensitive),
// with book counts.
func (db *DB) Collections() ([]Collection, error) {
	rows, err := db.db.Query(`
		SELECT c.id, c.name, COUNT(cb.book_id)
		FROM collections c
		LEFT JOIN collection_books cb ON cb.coll_id = c.id
		GROUP BY c.id
		ORDER BY c.name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Collection
	for rows.Next() {
		var c Collection
		if err := rows.Scan(&c.ID, &c.Name, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Collection{}
	}
	return out, nil
}

// AddToCollection adds a book to a collection; idempotent.
func (db *DB) AddToCollection(bookID, collID int64) error {
	_, err := db.db.Exec(`INSERT OR IGNORE INTO collection_books (book_id, coll_id) VALUES (?, ?)`, bookID, collID)
	return err
}

// RemoveFromCollection removes a book from a collection.
func (db *DB) RemoveFromCollection(bookID, collID int64) error {
	_, err := db.db.Exec(`DELETE FROM collection_books WHERE book_id = ? AND coll_id = ?`, bookID, collID)
	return err
}

// BookCollections returns the ids of the collections a book belongs to.
func (db *DB) BookCollections(bookID int64) ([]int64, error) {
	rows, err := db.db.Query(`SELECT coll_id FROM collection_books WHERE book_id = ? ORDER BY coll_id`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		ids = append(ids, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int64{}
	}
	return ids, nil
}

// AddFolder stores a watched folder path, absolute + cleaned; idempotent.
func (db *DB) AddFolder(path string) error {
	_, err := db.db.Exec(`INSERT OR IGNORE INTO folders (path) VALUES (?)`, cleanPath(path))
	return err
}

// RemoveFolder removes a watched folder path.
func (db *DB) RemoveFolder(path string) error {
	_, err := db.db.Exec(`DELETE FROM folders WHERE path = ?`, cleanPath(path))
	return err
}

// Folders returns the watched folder paths, sorted.
func (db *DB) Folders() ([]string, error) {
	rows, err := db.db.Query(`SELECT path FROM folders ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}
