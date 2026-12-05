package ui

import (
	"testing"
	"time"
)

// TestReadingClock: time on a page counts when the page changes, capped
// when the reader seems to have stepped away; pages count only when
// turned, not jumped; what was read is saved to the day it was read.
func TestReadingClock(t *testing.T) {
	a := newBareApp(t)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)
	c := &a.clock
	*c = readingClock{path: "/books/a.pdf", page: 10, at: t0, day: t0, flushed: t0}
	c.turn(11, t0.Add(90*time.Second))            // 1.5 min, a page
	c.turn(13, t0.Add(150*time.Second))           // 1 min, a spread
	c.turn(80, t0.Add(160*time.Second))           // 10 s, a jump: no page
	c.turn(81, t0.Add(160*time.Second+time.Hour)) // away for an hour: 10 min
	if c.pages != 4 {
		t.Errorf("pages = %d, want 4", c.pages)
	}
	a.stopReading(t0.Add(160*time.Second + time.Hour + 30*time.Second)) // and 30 s more
	week, err := a.db.ReadingDays(t0, 7)
	if err != nil {
		t.Fatal(err)
	}
	today := week[6]
	if want := 90 + 60 + 10 + 600 + 30; today.Seconds != want || today.Pages != 4 {
		t.Errorf("today: %d s, %d pages; want %d s, 4 pages", today.Seconds, today.Pages, want)
	}
	if c.path != "" {
		t.Error("the clock still runs after the book closed")
	}
}

// TestReadingRecorded: reading a book in the app records time spent on
// it, shown in the library once over a minute.
func TestReadingRecorded(t *testing.T) {
	a, book := newTestApp(t)
	a.openAt(book, 5)
	frame, _ := framer(a)
	frame()
	if a.clock.path != a.book.doc.Path {
		t.Fatal("the clock did not start with the book")
	}
	a.clock.at = a.clock.at.Add(-3 * time.Minute) // as if read for 3 minutes
	a.goToPage(6)
	frame()
	frame()
	path := a.book.doc.Path
	a.closeBook()
	spent, pages, err := a.db.BookReading(path)
	if err != nil || spent < 3*time.Minute || pages != 1 {
		t.Errorf("recorded %v and %d pages (%v), want 3 min and 1 page", spent, pages, err)
	}
	if got := a.libView.bookSpent(path); got != "3 min spent reading" {
		t.Errorf("bookSpent = %q", got)
	}
}
