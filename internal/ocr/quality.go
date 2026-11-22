package ocr

import (
	"unicode"

	"github.com/sneto/reader/internal/pdf"
)

// ScannedWithText reports whether a document is a scan that already has a
// text layer: most sampled pages are one full-page picture with text over
// it. That text was made by OCR (often a scanner's own, years ago), so it
// can be full of misreadings ("comissllo" for "comissão") even though the
// pages look right; running OCR again usually reads it better.
func ScannedWithText(doc *pdf.Document) bool {
	n := doc.PageCount()
	samples, scans := 0, 0
	step := max(1, n/8)
	for i := min(n-1, step/2); i >= 0 && i < n && samples < 8; i += step {
		cover, err := doc.ImageCover(i)
		if err != nil {
			continue
		}
		samples++
		if cover < 0.85 {
			continue
		}
		l, err := doc.TextLayout(i)
		if err != nil {
			continue
		}
		letters := 0
		for _, c := range l.Chars {
			if unicode.IsLetter(c.R) {
				letters++
			}
		}
		if letters >= 20 {
			scans++
		}
	}
	return samples > 0 && scans*5 >= samples*3 // at least 60%
}
