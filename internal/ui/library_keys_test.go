package ui

import (
	"fmt"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/sneto/reader/internal/library"
)

func TestGridStep(t *testing.T) {
	const cols, n = 4, 10 // rows of 4, 4 and 2
	for _, c := range []struct {
		name     key.Name
		from, to int
	}{
		{key.NameRightArrow, -1, 0}, // nothing in focus yet: the first
		{key.NameRightArrow, 0, 1},
		{key.NameRightArrow, 9, 9}, // the end stays put
		{key.NameLeftArrow, 0, 0},
		{key.NameLeftArrow, 4, 3}, // back onto the row above
		{key.NameDownArrow, 1, 5},
		{key.NameDownArrow, 7, 9}, // the last row is short
		{key.NameDownArrow, 9, 9},
		{key.NameUpArrow, 5, 1},
		{key.NameUpArrow, 2, 2},
	} {
		if got := gridStep(c.name, c.from, cols, n); got != c.to {
			t.Errorf("%s from %d = %d, want %d", c.name, c.from, got, c.to)
		}
	}
}

// TestLibraryKeys: the arrows move the focus over the covers and Enter
// opens the book in focus; Esc clears the search; "?" (or Shift+/) opens
// the shortcut sheet on the library screen.
func TestLibraryKeys(t *testing.T) {
	a := newBareApp(t)
	for i := 0; i < 6; i++ {
		p := writeTestPDF(t, [][2]float64{{300, 400}, {300, 400}})
		if _, err := a.db.Upsert(library.Book{Path: p, Title: fmt.Sprintf("Book %d", i), Pages: 2, AddedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	frame, router := framer(a)
	frame()
	v := a.libView
	if len(v.books) != 6 || v.keys.cols < 2 {
		t.Fatalf("%d books in %d columns", len(v.books), v.keys.cols)
	}
	focused := func() int { return v.focusedCard(layout.Context{Source: router.Source()}, v.books) }
	press := func(name key.Name, mods key.Modifiers) {
		router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
		frame()
		router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Release})
		frame()
		frame()
	}

	press(key.NameRightArrow, 0)
	if got := focused(); got != 0 {
		t.Fatalf("first arrow: focus on %d, want the first book", got)
	}
	press(key.NameRightArrow, 0)
	press(key.NameDownArrow, 0)
	if got, want := focused(), min(1+v.keys.cols, 5); got != want {
		t.Errorf("right then down: focus on %d, want %d", got, want)
	}
	press(key.NameUpArrow, 0)
	if got := focused(); got != 1 {
		t.Errorf("back up: focus on %d, want 1", got)
	}

	press("?", key.ModShift)
	if !a.chrome.help {
		t.Error(`"?" did not open the shortcut sheet in the library`)
	}
	press(key.NameEscape, 0)
	press("/", key.ModShift)
	if !a.chrome.help {
		t.Error("Shift+/ did not open the shortcut sheet")
	}
	press(key.NameEscape, 0)
	if a.chrome.help {
		t.Error("Esc did not close the shortcut sheet")
	}

	v.searchEd.SetText("Book")
	frame()
	time.Sleep(200 * time.Millisecond) // the search waits for typing to stop
	frame()
	if v.searchText != "Book" {
		t.Fatalf("search text = %q", v.searchText)
	}
	press(key.NameEscape, 0)
	if v.searchEd.Text() != "" || v.searchText != "" {
		t.Errorf("Esc left the search %q / %q", v.searchEd.Text(), v.searchText)
	}

	want := v.books[2].Path
	press(key.NameRightArrow, 0)
	press(key.NameRightArrow, 0)
	press(key.NameRightArrow, 0)
	press(key.NameReturn, 0)
	if a.book == nil || a.book.doc.Path != want {
		t.Fatalf("Enter did not open the book in focus (%s)", want)
	}
}
