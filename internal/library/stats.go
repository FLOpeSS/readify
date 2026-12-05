package library

import (
	"database/sql"
	"errors"
	"time"
)

// readingDaysDDL records how long each book was read each day, and how
// many pages were turned: one small row per book and day. day is the
// local date as YYYYMMDD.
const readingDaysDDL = `CREATE TABLE IF NOT EXISTS reading_days (
	day     INTEGER NOT NULL,
	path    TEXT NOT NULL,
	seconds INTEGER NOT NULL,
	pages   INTEGER NOT NULL,
	PRIMARY KEY (day, path)
) WITHOUT ROWID`

// ReadingDay is the reading done on one day, across books.
type ReadingDay struct {
	Day     time.Time // midnight, local time
	Seconds int
	Pages   int
}

// dayKey is t's local date as YYYYMMDD.
func dayKey(t time.Time) int {
	y, m, d := t.Date()
	return y*10000 + int(m)*100 + d
}

// AddReading adds seconds of reading and pages turned in a book on the
// day of at.
func (db *DB) AddReading(path string, at time.Time, seconds, pages int) error {
	if seconds <= 0 && pages <= 0 {
		return nil
	}
	_, err := db.db.Exec(`INSERT INTO reading_days (day, path, seconds, pages) VALUES (?, ?, ?, ?)
		ON CONFLICT(day, path) DO UPDATE SET seconds = seconds + excluded.seconds, pages = pages + excluded.pages`,
		dayKey(at), cleanPath(path), max(0, seconds), max(0, pages))
	return err
}

// ReadingDays returns the n days ending on the day of last, oldest first;
// days without reading are zero.
func (db *DB) ReadingDays(last time.Time, n int) ([]ReadingDay, error) {
	y, m, d := last.Date()
	out := make([]ReadingDay, n)
	index := map[int]int{}
	for i := range out {
		day := time.Date(y, m, d-(n-1-i), 0, 0, 0, 0, last.Location())
		out[i].Day = day
		index[dayKey(day)] = i
	}
	if n == 0 {
		return out, nil
	}
	rows, err := db.db.Query(`SELECT day, SUM(seconds), SUM(pages) FROM reading_days
		WHERE day BETWEEN ? AND ? GROUP BY day`, dayKey(out[0].Day), dayKey(out[n-1].Day))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, s, p int
		if err := rows.Scan(&k, &s, &p); err != nil {
			return nil, err
		}
		if i, ok := index[k]; ok {
			out[i].Seconds, out[i].Pages = s, p
		}
	}
	return out, rows.Err()
}

// BookReading is the time spent reading a book, and the pages turned, over
// all days.
func (db *DB) BookReading(path string) (time.Duration, int, error) {
	var s, p sql.NullInt64
	err := db.db.QueryRow(`SELECT SUM(seconds), SUM(pages) FROM reading_days WHERE path = ?`, cleanPath(path)).Scan(&s, &p)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return time.Duration(s.Int64) * time.Second, int(p.Int64), err
}

// migrateTo7 adds the table of daily reading; nothing else changes.
func (db *DB) migrateTo7() error {
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(readingDaysDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 7`); err != nil {
		return err
	}
	return tx.Commit()
}
