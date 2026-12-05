package library

import (
	"context"
	"fmt"
	"time"
)

// textVersion is the version of the indexed text (normalizePageText).
// Bump it when that changes: books indexed before are indexed again.
const textVersion = 1

// batchSize is how many pages are committed at a time, so IndexBook releases
// the write lock frequently and does not block concurrent readers for long.
const batchSize = 100

// IndexBook extracts all page text from src and stores it for full-text
// search, replacing any previous text of that book. It commits in batches so
// concurrent reads stay responsive. On ctx cancellation or a src error it
// stops, leaves IndexedAt zero, and returns the error (partial rows may
// remain; a later IndexBook replaces them). On success it sets IndexedAt=now.
func (db *DB) IndexBook(ctx context.Context, id int64, src TextSource, progress func(done, total int)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	total := src.PageCount()
	if total >= 1<<pageShift {
		return fmt.Errorf("book has %d pages, maximum supported is %d", total, 1<<pageShift-1)
	}

	// Mark the book as unindexed and drop any previous text up front, so a
	// failure anywhere below leaves IndexedAt at zero.
	if err := db.resetText(id); err != nil {
		return err
	}

	pages := make([]int, 0, batchSize)
	texts := make([]string, 0, batchSize)
	flush := func() error {
		if len(pages) == 0 {
			return nil
		}
		tx, err := db.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for i := range pages {
			if _, err := tx.Exec(`INSERT INTO book_text (rowid, book_id, page, body) VALUES (?, ?, ?, ?)`,
				bookRowID(id, pages[i]), id, pages[i], texts[i]); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		pages = pages[:0]
		texts = texts[:0]
		return nil
	}

	for i := 0; i < total; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		text, err := src.PageText(i)
		if err != nil {
			return err
		}
		norm := normalizePageText(text)
		if norm != "" {
			pages = append(pages, i)
			texts = append(texts, norm)
		}
		if progress != nil {
			progress(i+1, total)
		}
		if len(pages) >= batchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	_, err := db.db.Exec(`UPDATE books SET indexed_at = ?, text_version = ? WHERE id = ?`, timeToNano(time.Now()), textVersion, id)
	return err
}

// ResetIndex marks a book as not indexed and drops its text, so the
// background indexer indexes it again (also after a restart).
func (db *DB) ResetIndex(id int64) error { return db.resetText(id) }

// resetText sets indexed_at to zero and deletes the book's full-text rows in
// one short transaction.
func (db *DB) resetText(id int64) error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE books SET indexed_at = 0 WHERE id = ?`, id); err != nil {
		return err
	}
	lo, hi := bookRowRange(id)
	if _, err := tx.Exec(`DELETE FROM book_text WHERE rowid BETWEEN ? AND ?`, lo, hi); err != nil {
		return err
	}
	return tx.Commit()
}
