package pdf

import (
	"os"
	"sync"
	"testing"
)

// stress opens the book repeatedly while several goroutines use it at once
// (like the reader does: rendering, text and link prefetch, reflow analysis,
// plus the indexer on another copy), then closes it mid-work.
// mode bits: 1 = TextLayout, 2 = Links, 4 = Render, 8 = second doc PageText
func stress(t *testing.T, mode int, rounds int) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip()
	}
	other, _ := Open(path)
	defer other.Close()
	for r := 0; r < rounds; r++ {
		d, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		stop := make(chan struct{})
		work := func(f func(i int)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < d.PageCount(); i++ {
					select {
					case <-stop:
						return
					default:
					}
					f(i)
				}
			}()
		}
		if mode&1 != 0 {
			work(func(i int) { d.TextLayout(i) })
		}
		if mode&2 != 0 {
			work(func(i int) { d.Links(i) })
		}
		if mode&4 != 0 {
			work(func(i int) { d.Render(i%5, 100, Crop{}) })
		}
		if mode&8 != 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < other.PageCount(); i++ {
					select {
					case <-stop:
						return
					default:
					}
					other.PageText(i)
				}
			}()
		}
		for i := 0; i < 20+r; i++ {
			d.TextLayout(i % d.PageCount())
		}
		close(stop)
		wg.Wait()
		d.Close()
	}
}

// TestConcurrentUseThenClose is a regression test for a crash in
// FPDF_CloseDocument: link handles of one page were used after another
// goroutine had made PDFium load a different page (freeing them).
func TestConcurrentUseThenClose(t *testing.T) { stress(t, 15, 30) }
