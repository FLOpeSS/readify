package ui

import "testing"

// TestScanNoticeScrollsAway: in Reflow the old-OCR notice sits above the
// paragraph a jump lands on, and once read past it no longer takes room
// below the bar (it used to cover two lines until dismissed).
func TestScanNoticeScrollsAway(t *testing.T) {
	h := reflowHarness(t)
	a := h.a
	b := a.book
	b.ocr.ocrText, b.ocr.isCopy, b.ocr.noticeOff = true, false, false // as for a scan with old OCR
	u := &b.reflow
	if len(u.blocks) < 40 {
		t.Skip("short book")
	}
	a.reflowShow(30)
	for range 3 {
		h.frame()
	}
	if !a.noteInText() || !a.ocrBannerCovers() {
		t.Fatal("the notice should show above the paragraph after a jump")
	}
	top, ok := reflowBlockTop(u.list.Position, u.heights, 30)
	if !ok || top < b.ocr.bannerH {
		t.Errorf("jumped-to paragraph at y=%d, under the notice (%d px)", top, b.ocr.bannerH)
	}
	a.reflowScroll(h.size.Y)
	for range 3 {
		h.frame()
	}
	if a.ocrBannerCovers() {
		t.Error("after reading on a screen the notice still takes room below the bar")
	}
}
