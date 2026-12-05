package ui

// Reading statistics: the time spent on each page of the open book and
// the pages turned, kept per book and day in the library. Shown as a
// quiet weekly strip on the library home and as "time spent" per book.

import (
	"log"
	"time"
)

// maxPageTime is the most a page counts for: past it, the reader most
// likely stepped away.
const maxPageTime = 10 * time.Minute

// statsFlushEvery is how often reading is written to the library.
const statsFlushEvery = time.Minute

// readingClock measures the reading of the open book (in App).
type readingClock struct {
	path    string
	page    int
	at      time.Time // when the reader came to page
	secs    float64   // not yet saved
	pages   int
	day     time.Time // the day secs and pages belong to
	flushed time.Time
}

// trackReading notes the page the reader is on (called every frame, as
// the pace tracker is). Time on a page counts when the page changes.
func (a *App) trackReading(now time.Time) {
	b := a.book
	if b == nil {
		return
	}
	c := &a.clock
	page := b.viewer.CurrentPage()
	if c.path != b.doc.Path {
		a.stopReading(now)
		*c = readingClock{path: b.doc.Path, page: page, at: now, day: now, flushed: now}
		return
	}
	c.turn(page, now)
	if now.Sub(c.flushed) >= statsFlushEvery {
		a.flushReading(now)
	}
}

// turn notes the reader on page at now: the time on the page before
// counts, and a page or a spread onward is a page turned (a jump is not).
func (c *readingClock) turn(page int, now time.Time) {
	if page == c.page {
		return
	}
	c.credit(now)
	if d := page - c.page; d >= 1 && d <= 2 {
		c.pages += d
	}
	c.page = page
}

// credit adds the time since the reader came to the page, capped.
func (c *readingClock) credit(now time.Time) {
	if d := now.Sub(c.at); d > 0 {
		c.secs += min(d, maxPageTime).Seconds()
	}
	c.at = now
}

// stopReading counts the last page and saves (the book is closing).
func (a *App) stopReading(now time.Time) {
	c := &a.clock
	if c.path == "" {
		return
	}
	c.credit(now)
	a.flushReading(now)
	c.path = ""
}

// flushReading writes the reading not yet saved to the day it was done.
func (a *App) flushReading(now time.Time) {
	c := &a.clock
	c.flushed = now
	secs := int(c.secs)
	if secs > 0 || c.pages > 0 {
		if err := a.db.AddReading(c.path, c.day, secs, c.pages); err != nil {
			log.Printf("library: %v", err)
		}
		c.secs -= float64(secs)
		c.pages = 0
	}
	c.day = now
}
