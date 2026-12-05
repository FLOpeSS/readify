package ui

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/sneto/reader/internal/reflow"
)

// Page 4 ends chapter 7 and opens chapter 8 halfway down, like a novel.
var navBlocks = []reflow.Block{
	{Kind: reflow.Heading, Text: "7", Spans: []reflow.Span{{Page: 3, Start: 0, End: 10}}},
	{Kind: reflow.Paragraph, Text: "a", Spans: []reflow.Span{{Page: 3, Start: 10, End: 900}, {Page: 4, Start: 0, End: 300}}},
	{Kind: reflow.Paragraph, Text: "b", Spans: []reflow.Span{{Page: 4, Start: 300, End: 600}}},
	{Kind: reflow.Heading, Text: "8", Spans: []reflow.Span{{Page: 4, Start: 600, End: 620}}},
	{Kind: reflow.Paragraph, Text: "c", Spans: []reflow.Span{{Page: 4, Start: 620, End: 1000}}},
	{Kind: reflow.Paragraph, Text: "d", Spans: []reflow.Span{{Page: 6, Start: 0, End: 500}}},
}

func TestReflowBlockLookups(t *testing.T) {
	if got := reflowBlockFor(navBlocks, 4); got != 1 {
		t.Errorf("reflowBlockFor(page 5) = %d, want 1 (the paragraph running onto it)", got)
	}
	if got := reflowBlockFor(navBlocks, 9); got != len(navBlocks)-1 {
		t.Errorf("reflowBlockFor(past the text) = %d, want the last block", got)
	}
	// A chapter that begins mid-page opens at its heading, not at the end
	// of the chapter before.
	if got := reflowChapterBlock(navBlocks, 4); got != 3 {
		t.Errorf("reflowChapterBlock(page 5) = %d, want 3 (heading 8)", got)
	}
	if got := reflowChapterBlock(navBlocks, 5); got != 5 {
		t.Errorf("reflowChapterBlock(page 6, no text) = %d, want 5 (next text)", got)
	}
	if got := reflowChapterBlock(navBlocks, 6); got != 5 {
		t.Errorf("reflowChapterBlock(page 7, no heading) = %d, want 5", got)
	}
	for _, c := range []struct{ page, k, want int }{
		{3, 5, 0}, {3, 500, 1}, {4, 100, 1}, {4, 300, 2}, {4, 610, 3}, {4, 999, 4}, {6, 0, 5},
		{4, 1000, -1}, {5, 0, -1}, {9, 0, -1},
	} {
		if got := reflowBlockOf(navBlocks, c.page, c.k); got != c.want {
			t.Errorf("reflowBlockOf(page %d, char %d) = %d, want %d", c.page+1, c.k, got, c.want)
		}
	}
}

// TestReflowJumpClearsTopBar: a jump puts its block just below the top
// bar, so a chapter heading is not hidden under the bar.
func TestReflowJumpClearsTopBar(t *testing.T) {
	var l layout.List
	l.Axis = layout.Vertical
	const pad = 48
	l.Position = layout.Position{First: 3, Offset: -pad}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(400, 600)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	tops := map[int]int{}
	y := 0
	l.Layout(gtx, 10, func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(400, 100)}
	})
	// The list moved back to show the block before in the gap: block 3
	// starts pad px below the top.
	p := l.Position
	for i := p.First; i <= 3; i++ {
		tops[i] = y - p.Offset
		y += 100
	}
	if tops[3] != pad {
		t.Errorf("block 3 drawn at y=%d, want %d (position %+v)", tops[3], pad, p)
	}
}

// TestFirstBelow: after a jump the list's First is the block drawn in the
// gap above the target; the page counter follows the first block that
// reaches below the top bar.
func TestFirstBelow(t *testing.T) {
	h := map[int]int{2: 120, 3: 40, 4: 300, 5: 300}
	for _, c := range []struct {
		pos  layout.Position
		want int
	}{
		{layout.Position{First: 2, Offset: 112}, 4}, // block 2 ends at 8, block 3 at 48 (= the bar): 4 is first below
		{layout.Position{First: 2, Offset: 100}, 3}, // block 3 ends at 60
		{layout.Position{First: 2, Offset: 0}, 2},
		{layout.Position{First: 4, Offset: 0}, 4},
		{layout.Position{First: 7, Offset: 0}, 7}, // not laid out: fall back to First
	} {
		if got := firstBelow(c.pos, h, 48); got != c.want {
			t.Errorf("firstBelow(%+v) = %d, want %d", c.pos, got, c.want)
		}
	}
}
