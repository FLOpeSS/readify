package ui

// stepChapter goes to the next (d > 0) or previous chapter, as Kindle's
// and KOReader's chapter keys do. In Reflow it counts by paragraphs, so a
// chapter that starts mid-page is next until its heading is at the top.
func (a *App) stepChapter(d int) {
	chs := a.chapters()
	if len(chs) == 0 {
		a.flash("This book has no chapters to step through")
		return
	}
	b := a.book
	// where each chapter starts, and where the reader is, on one scale
	at := func(page int) int { return page }
	cur := b.viewer.CurrentPage()
	if u := &b.reflow; u.on && !u.building && len(u.blocks) > 0 {
		at = func(page int) int { return reflowChapterBlock(u.blocks, page) }
		cur = max(u.top, u.list.Position.First)
	}
	target := -1
	if d > 0 {
		for _, ch := range chs {
			if at(ch.Page) > cur {
				target = ch.Page
				break
			}
		}
	} else {
		for i := len(chs) - 1; i >= 0; i-- {
			if at(chs[i].Page) < cur {
				target = chs[i].Page
				break
			}
		}
	}
	if target >= 0 {
		a.goToChapter(target)
	}
}
