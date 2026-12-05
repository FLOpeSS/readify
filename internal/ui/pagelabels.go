package ui

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sneto/reader/internal/covers"
	"github.com/sneto/reader/internal/pdf"
)

// pageName is the number printed on page p (0-based) of the open book:
// its page label ("xii", "41"), or p+1 when the book has none.
func (a *App) pageName(p int) string { return a.book.doc.PageLabels().Name(p) }

// pageBoxSuffix follows the page box: "of 554", or "(42 of 554)" when the
// printed number differs from the page's place in the file.
func pageBoxSuffix(l pdf.PageLabels, cur, n int) string {
	if l.Differs(cur) {
		return fmt.Sprintf("(%d of %d)", cur+1, n)
	}
	return fmt.Sprintf("of %d", n)
}

// The page labels of each book with labels are kept on disk, so views of
// highlights across the library cite printed pages without opening books.

func labelsPath(book string) string {
	h := sha1.Sum([]byte(book))
	base := filepath.Dir(covers.Dir()) // the app's cache directory
	return filepath.Join(base, "labels", hex.EncodeToString(h[:10])+".json")
}

// saveLabels records the labels of book (removing them when it has none).
func saveLabels(book string, l pdf.PageLabels) {
	p := labelsPath(book)
	if l == nil {
		os.Remove(p)
		return
	}
	data, err := json.Marshal(l)
	if err != nil || os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	os.WriteFile(p, data, 0o644)
}

// loadLabels returns the labels saveLabels recorded for book (nil if none).
func loadLabels(book string) pdf.PageLabels {
	data, err := os.ReadFile(labelsPath(book))
	if err != nil {
		return nil
	}
	var l pdf.PageLabels
	if json.Unmarshal(data, &l) != nil {
		return nil
	}
	return l
}
