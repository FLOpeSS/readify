package ocr

import (
	"bytes"
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sneto/reader/internal/pdf"
)

// scanOf renders pages of a real book to images and saves them as a scan.
func scanOf(t *testing.T, book string, pages ...int) string {
	t.Helper()
	d, err := pdf.Open(book)
	if err != nil {
		t.Skip(err)
	}
	defer d.Close()
	var imgs []image.Image
	for _, p := range pages {
		if p >= d.PageCount() {
			t.Skipf("book has fewer than %d pages", p+1)
		}
		img, err := d.Render(p, 150, pdf.Crop{})
		if err != nil {
			t.Fatal(err)
		}
		imgs = append(imgs, img)
	}
	path := filepath.Join(t.TempDir(), "scan.pdf")
	if err := WriteScannedPDF(path, imgs); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNeedsOCR(t *testing.T) {
	book := os.Getenv("READER_TEST_PDF")
	if book == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	scan := scanOf(t, book, 10, 11)
	d, err := pdf.Open(scan)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if !NeedsOCR(d) {
		t.Error("an image-only PDF should need OCR")
	}
	orig, _ := pdf.Open(book)
	defer orig.Close()
	if NeedsOCR(orig) {
		t.Error("a PDF with a text layer should not need OCR")
	}
}

func TestCopyPath(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a := CopyPath("/b/x.pdf", 10, time.Unix(100, 0))
	if a == CopyPath("/b/x.pdf", 11, time.Unix(100, 0)) || a == CopyPath("/b/x.pdf", 10, time.Unix(101, 0)) {
		t.Error("a changed file must get a new copy path")
	}
	if !strings.HasPrefix(a, Dir()) {
		t.Errorf("copy %s not under %s", a, Dir())
	}
}

// TestRunOnScan runs real OCR on a scanned page (skips without ocrmypdf).
func TestRunOnScan(t *testing.T) {
	book := os.Getenv("READER_TEST_PDF")
	if book == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	langs, err := Languages()
	if err != nil {
		t.Skip(err)
	}
	scan := scanOf(t, book, 10)
	out := filepath.Join(t.TempDir(), "ocr.pdf")
	start := time.Now()
	done := 0
	if err := Run(context.Background(), scan, out, langs, func(n int) { done = n }); err != nil {
		t.Fatal(err)
	}
	t.Logf("OCR (%v) of one page took %v", langs, time.Since(start))
	if done != 1 {
		t.Errorf("progress reported %d pages done, want 1", done)
	}
	d, err := pdf.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	text, _ := d.PageText(0)
	t.Logf("recognized: %.300q", text)
	if NeedsOCR(d) {
		t.Error("the OCR copy still looks scanned")
	}
	if w := probeWord(t, book, 10); !strings.Contains(strings.ToLower(text), w) {
		t.Errorf("expected the recognized text to contain %q, a word of the page", w)
	}
}

func TestRunCancel(t *testing.T) {
	if _, err := Languages(); err != nil {
		t.Skip(err)
	}
	book := os.Getenv("READER_TEST_PDF")
	if book == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	scan := scanOf(t, book, 10, 11, 12, 13)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	out := filepath.Join(t.TempDir(), "ocr.pdf")
	if err := Run(ctx, scan, out, []string{"eng"}, nil); err == nil {
		t.Skip("OCR finished before the cancel; machine too fast to test")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a cancelled run must not leave an output file")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), "*")); len(left) > 0 {
		t.Errorf("a cancelled run left files behind: %v", left)
	}
	// No OCR worker may still be working on this scan.
	time.Sleep(200 * time.Millisecond)
	if b, _ := exec.Command("pgrep", "-f", scan).Output(); len(bytes.TrimSpace(b)) > 0 {
		t.Errorf("processes still running for the cancelled scan: %s", b)
	}
}

func TestPruneOld(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o755)
	v1 := CopyPath("/b/x.pdf", 10, time.Unix(100, 0))
	v2 := CopyPath("/b/x.pdf", 20, time.Unix(200, 0))
	other := CopyPath("/b/y.pdf", 10, time.Unix(100, 0))
	for _, p := range []string{v1, v2, other} {
		os.WriteFile(p, []byte("%PDF"), 0o644)
	}
	if n := PruneOld("/b/x.pdf", v2); n != 1 {
		t.Fatalf("removed %d files, want 1", n)
	}
	for p, want := range map[string]bool{v1: false, v2: true, other: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s exists=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

func TestCopyForFindsLegacyName(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o755)
	src := filepath.Join(t.TempDir(), "book.pdf")
	os.WriteFile(src, []byte("%PDF"), 0o644)
	st, _ := os.Stat(src)
	old := legacyCopyPath(src, st.Size(), st.ModTime())
	os.WriteFile(old, []byte("%PDF"), 0o644)
	if p, ok := CopyFor(src); !ok || p != old {
		t.Fatalf("CopyFor = %q %v, want the copy made before the rename", p, ok)
	}
}

// probeWord picks a word from the text layer of a page of the original
// book (frequent, plain ASCII letters, at least 5 long) to look for in the
// OCR of its scan, so the test works with any test book.
func probeWord(t *testing.T, book string, page int) string {
	t.Helper()
	d, err := pdf.Open(book)
	if err != nil {
		t.Skip(err)
	}
	defer d.Close()
	text, err := d.PageText(page)
	if err != nil {
		t.Skip(err)
	}
	count := map[string]int{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r < 'a' || r > 'z' }) {
		if len(w) >= 5 {
			count[w]++
		}
	}
	best := ""
	for w, n := range count {
		if best == "" || n > count[best] || (n == count[best] && (len(w) > len(best) || (len(w) == len(best) && w < best))) {
			best = w
		}
	}
	if best == "" {
		t.Skipf("page %d has no plain word to look for", page+1)
	}
	return best
}

// TestRedoReplacesOldText: a scan that already has a (wrong) text layer is
// read again: the copy's text comes from the page images.
func TestRedoReplacesOldText(t *testing.T) {
	book := os.Getenv("READER_TEST_PDF")
	if book == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	langs, err := Languages()
	if err != nil {
		t.Skip(err)
	}
	word := probeWord(t, book, 10)
	scan := scanOf(t, book, 10)
	first := filepath.Join(t.TempDir(), "first.pdf")
	if err := Run(context.Background(), scan, first, langs, nil); err != nil {
		t.Fatal(err)
	}
	d, err := pdf.Open(first)
	if err != nil {
		t.Fatal(err)
	}
	if !ScannedWithText(d) {
		t.Error("an OCR'd scan should be recognized as a scan with text")
	}
	firstText, _ := d.PageText(0)
	d.Close()
	again := filepath.Join(t.TempDir(), "again.pdf")
	if err := Redo(context.Background(), first, again, langs, nil); err != nil {
		t.Fatal(err)
	}
	d, err = pdf.Open(again)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	text, _ := d.PageText(0)
	if !strings.Contains(strings.ToLower(text), word) {
		t.Errorf("redone text should contain %q: %.200q", word, text)
	}
	// One reading, not the old layer plus a new one.
	if len(text) > len(firstText)*3/2 {
		t.Errorf("redone text is %d bytes, the first reading %d: old text kept?", len(text), len(firstText))
	}
	if orig, _ := pdf.Open(book); orig != nil {
		if ScannedWithText(orig) {
			t.Error("a typeset book is not a scan")
		}
		orig.Close()
	}
}
