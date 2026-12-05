package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/library"
)

// TestLibrarySnapshots renders the library's second round of views: the
// "Reading now" line on the home band and the covers, the focus ring and
// the library's shortcut sheet, the day's Review, and the week's reading
// (on the home screen, l01) with the time spent on a book.
//
//	SNAPSHOT_DIR=/tmp/shots READER_TEST_PDF=book.pdf go test ./internal/ui -run LibrarySnapshots -v
func TestLibrarySnapshots(t *testing.T) {
	a, shot, waitLibrary, _, book := newSnapRig(t)
	defer os.Remove(filepath.Join(os.Getenv("SNAPSHOT_DIR"), "tmp.png"))
	a.prefs.Theme = int(imgproc.ThemeLight)
	a.openAt(book, 0)
	shot("tmp", 1)
	waitReflow(a)
	for _, p := range []int{3, 8, 20, 40, 60, 90} {
		hl := addHighlight(t, a, p)
		if p == 8 {
			_ = a.db.UpdateAnnotation(hl.ID, "A narrator who writes from beyond the grave.", library.ColorGreen)
		}
	}
	a.goToPage(193)
	shot("tmp", 2)
	a.closeBook()
	waitLibrary()

	// two days since, at a learned pace
	st, _ := a.store.Book(book)
	st.LastOpened = time.Now().AddDate(0, 0, -2)
	st.PaceSPP, st.PaceN = 75, 12
	a.store.SetBook(book, st)
	// a week of reading, today the third longest
	for i, m := range []int{20, 0, 45, 30, 0, 65, 25} {
		_ = a.db.AddReading(book, time.Now().AddDate(0, 0, i-6), m*60, m/2)
	}
	v := a.libView
	v.dirty = true
	shot("l01-home-continue", 8)
	v.view, v.dirty = viewReading, true
	shot("l02-reading-now", 8)

	// keys: a cover in focus, then the library's shortcut sheet
	v.view, v.dirty = viewAll, true
	shot("tmp", 2)
	v.keys.wantFocus = v.books[0].ID
	shot("l03-focus-ring", 4)
	a.chrome.help = true
	shot("l04-library-help", 4)
	a.chrome.help = false

	// right-click on a cover: the time spent, above the menu
	v.menuBook, v.menuAt = v.books[0].ID, image.Pt(330, 520)
	v.menuRows = []*menuRow{{collID: 0}}
	v.menuSpent = v.bookSpent(v.books[0].Path)
	shot("l07-menu-time-spent", 4)
	v.menuBook = 0

	v.view, v.dirty = viewReview, true
	shot("l05-review", 6)
	a.setTheme(imgproc.ThemeDark)
	shot("l06-review-dark", 6)
	a.setTheme(imgproc.ThemeLight)
}
