package render

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/pdf"
)

// TestRealPDF exercises the whole pipeline on a real file:
//
//	READER_TEST_PDF=/path/book.pdf go test ./internal/render -run RealPDF -v
//
// Set READER_TEST_OUT=dir to also write sample PNGs for visual checks.
func TestRealPDF(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	start := time.Now()
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	t.Logf("open: %d pages, title %q, %d outline entries in %v",
		doc.PageCount(), doc.Title, len(doc.Outline()), time.Since(start))

	page := min(10, doc.PageCount()-1)
	for _, dpi := range []int{96, 144, 200} {
		start = time.Now()
		img, err := doc.Render(page, float64(dpi), pdf.Crop{})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("render page %d @%d dpi: %dx%d in %v", page+1, dpi, img.Bounds().Dx(), img.Bounds().Dy(), time.Since(start))
	}

	start = time.Now()
	crops := AnalyzeMargins(doc)
	t.Logf("margins: even %+v odd %+v in %v", crops[0], crops[1], time.Since(start))

	img, err := doc.Render(page, 144, crops[page%2])
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	imgproc.ApplyTheme(img, imgproc.ThemeDark)
	t.Logf("dark theme on %dx%d in %v", img.Bounds().Dx(), img.Bounds().Dy(), time.Since(start))

	if out := os.Getenv("READER_TEST_OUT"); out != "" {
		f, err := os.Create(filepath.Join(out, "page-cropped-dark.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}

// TestCloseWhileRendering closes the renderer and the document while pages
// are still being rendered, as closing a book mid-scroll does.
func TestCloseWhileRendering(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	for round := 0; round < 20; round++ {
		doc, err := pdf.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		r := New(doc, Style{Theme: imgproc.ThemeDark}, func() {})
		var keys []Key
		for i := 0; i < min(30, doc.PageCount()); i++ {
			keys = append(keys, Key{Page: i, DPI: 150})
		}
		r.Want(keys)
		time.Sleep(time.Duration(round) * time.Millisecond)
		r.Close()
		doc.Close()
	}
}
