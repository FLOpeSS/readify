package library

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// TestReadingStats: reading adds up per day and per book; the week comes
// back oldest first with the quiet days as zero.
func TestReadingStats(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	today := time.Date(2026, 12, 5, 21, 0, 0, 0, time.Local)
	add := func(path string, at time.Time, s, p int) {
		t.Helper()
		if err := db.AddReading(path, at, s, p); err != nil {
			t.Fatal(err)
		}
	}
	add("/books/a.pdf", today, 600, 5)
	add("/books/a.pdf", today.Add(-time.Hour), 300, 2)
	add("/books/b.pdf", today, 120, 1)
	add("/books/a.pdf", today.AddDate(0, 0, -2), 900, 8)
	add("/books/a.pdf", today.AddDate(0, 0, -9), 60, 1) // outside the week
	add("/books/a.pdf", today, 0, 0)                    // nothing to add

	week, err := db.ReadingDays(today, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(week) != 7 {
		t.Fatalf("%d days", len(week))
	}
	want := []int{0, 0, 0, 0, 900, 0, 1020}
	for i, d := range week {
		if d.Seconds != want[i] {
			t.Errorf("day %d (%s): %d s, want %d", i, d.Day.Format("Jan 2"), d.Seconds, want[i])
		}
	}
	if !week[6].Day.Equal(time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)) || week[0].Day.Day() != 29 {
		t.Errorf("week runs %s to %s", week[0].Day, week[6].Day)
	}
	if week[6].Pages != 8 {
		t.Errorf("pages today = %d, want 8", week[6].Pages)
	}

	spent, pages, err := db.BookReading("/books/a.pdf")
	if err != nil || spent != 1860*time.Second || pages != 16 {
		t.Errorf("book a: %v, %d pages (%v); want 31m0s, 16", spent, pages, err)
	}
	spent, pages, err = db.BookReading("/books/none.pdf")
	if err != nil || spent != 0 || pages != 0 {
		t.Errorf("unread book: %v, %d pages (%v)", spent, pages, err)
	}
}

// TestMigrate6To7: a version-6 database gains the reading table and keeps
// its notes.
func TestMigrate6To7(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v6.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id := addHighlight(t, db, "/a.pdf", 0, 0, 4)
	db.Close()

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`DROP TABLE reading_days`, `PRAGMA user_version = 6`} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 7 {
		t.Fatalf("user_version = %d (%v), want 7", v, err)
	}
	if err := db.AddReading("/a.pdf", time.Now(), 60, 1); err != nil {
		t.Fatalf("reading table missing: %v", err)
	}
	anns, _ := db.Annotations("/a.pdf")
	if len(anns) != 1 || anns[0].ID != id {
		t.Errorf("notes after migrating: %v", anns)
	}
}
