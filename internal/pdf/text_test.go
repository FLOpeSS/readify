package pdf

import (
	"os"
	"testing"
	"time"
)

func TestPageTextReal(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	start := time.Now()
	total := 0
	for i := 0; i < d.PageCount(); i++ {
		s, err := d.PageText(i)
		if err != nil {
			t.Fatal(err)
		}
		total += len(s)
	}
	t.Logf("extracted %d bytes from %d pages in %v (author %q)", total, d.PageCount(), time.Since(start), d.Author)
	s, _ := d.PageText(min(10, d.PageCount()-1))
	t.Logf("sample: %.200q", s)
}
