package ui

// The line under a book in progress: when it was last read, the page as
// the book prints it, and the time left at the reader's own pace.

import (
	"fmt"
	"strings"
	"time"

	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pace"
	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/state"
)

// readingParts is "2 days ago", "p. 194 of 334" and "3 h left"; the time
// left only once the pace was learned from this reader's pages.
func readingParts(st state.BookState, labels pdf.PageLabels, now time.Time) []string {
	var parts []string
	if !st.LastOpened.IsZero() {
		parts = append(parts, sinceText(st.LastOpened, now))
	}
	cur := st.CurrentPage()
	if st.PageCount > 0 {
		parts = append(parts, fmt.Sprintf("p. %s of %d", labels.Name(cur), st.PageCount))
	}
	var tr pace.Tracker
	tr.Restore(pace.State{SecondsPerPage: st.PaceSPP, Samples: st.PaceN})
	if left := st.PageCount - cur - 1; tr.Learned() && left > 0 {
		parts = append(parts, pace.Format(tr.Remaining(float64(left)))+" left")
	}
	return parts
}

// sinceText says how long ago t was, in calendar days past the first day:
// "just now", "25 min ago", "today", "yesterday", "3 days ago", "2 weeks
// ago", then the date.
func sinceText(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	days := int(time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC).Sub(time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	switch {
	case days <= 0:
		return "today"
	case days == 1:
		return "yesterday"
	case days < 14:
		return fmt.Sprintf("%d days ago", days)
	case days < 35:
		return fmt.Sprintf("%d weeks ago", days/7)
	case y1 == y2:
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

// readingParts is readingParts for a book of the library.
func (v *libraryView) readingParts(b library.Book) []string {
	st, ok := v.a.store.Book(b.Path)
	if !ok {
		return nil
	}
	return readingParts(st, v.pageLabels(b.Path), time.Now())
}

// readingLine is the line under a book in progress, or "".
func (v *libraryView) readingLine(b library.Book, sep string) string {
	return strings.Join(v.readingParts(b), sep)
}

// pageLabels is a book's printed page numbers, read once per reload.
func (v *libraryView) pageLabels(path string) pdf.PageLabels {
	if l, ok := v.labels[path]; ok {
		return l
	}
	if v.labels == nil {
		v.labels = map[string]pdf.PageLabels{}
	}
	l := loadLabels(path)
	v.labels[path] = l
	return l
}
