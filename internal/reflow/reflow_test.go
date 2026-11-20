package reflow

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sneto/reader/internal/pdf"
)

type fixturePage struct {
	Index int      `json:"index"`
	Chars [][6]any `json:"chars"`
}

func loadFixture(tb testing.TB) []Page {
	tb.Helper()
	data, err := os.ReadFile("testdata/novel_p40-42.json")
	if err != nil {
		tb.Fatalf("read fixture: %v", err)
	}
	var raw []fixturePage
	if err := json.Unmarshal(data, &raw); err != nil {
		tb.Fatalf("decode fixture: %v", err)
	}
	pages := make([]Page, 0, len(raw))
	for _, rp := range raw {
		chars := make([]pdf.Char, 0, len(rp.Chars))
		for _, a := range rp.Chars {
			rs := []rune(a[0].(string))
			if len(rs) != 1 {
				tb.Fatalf("bad rune %q", a[0])
			}
			chars = append(chars, pdf.Char{
				R: rs[0],
				Box: pdf.Rect{
					X0: a[1].(float64),
					Y0: a[2].(float64),
					X1: a[3].(float64),
					Y1: a[4].(float64),
				},
				Rotated: a[5].(bool),
			})
		}
		pages = append(pages, Page{Index: rp.Index, Chars: chars})
	}
	return pages
}

func kindName(k Kind) string {
	if k == Heading {
		return "Heading"
	}
	return "Paragraph"
}

func TestFixture(t *testing.T) {
	pages := loadFixture(t)
	blocks := Build(pages)
	if len(blocks) == 0 {
		t.Fatal("Build returned no blocks")
	}

	for i, b := range blocks {
		first := Span{}
		if len(b.Spans) > 0 {
			first = b.Spans[0]
		}
		t.Logf("%2d %-9s span=%+v text=%q", i, kindName(b.Kind), first, b.Text)
	}

	for _, b := range blocks {
		if strings.Contains(b.Text, "MEMÓRIAS PÓSTUMAS") {
			t.Errorf("rotated header leaked into block: %q", b.Text)
		}
		for _, prefix := range []string{"40 ", "41 ", "42 "} {
			if strings.HasPrefix(b.Text, prefix) {
				t.Errorf("block starts with page number: %q", b.Text)
			}
		}
	}

	if !strings.HasPrefix(blocks[0].Text, "roupas e os anos, e veio até o meu leito.") {
		t.Errorf("first block = %q", blocks[0].Text)
	}

	if !hasPrefix(blocks, Paragraph, "— Não sei se faz bem, retorqui; o doente é um solteirão e a casa não tem senhoras...") {
		t.Errorf("missing first dialogue paragraph")
	}
	if !hasPrefix(blocks, Paragraph, "— Sua mana?") {
		t.Errorf("missing '— Sua mana?' paragraph")
	}
	if !hasSuffix(blocks, "Era o meu delírio que começava.") {
		t.Errorf("missing block ending with 'Era o meu delírio que começava.'")
	}

	heading := -1
	for i, b := range blocks {
		if b.Kind == Heading && b.Text == "7. O DELÍRIO" {
			heading = i
			break
		}
	}
	if heading < 0 {
		t.Fatalf("heading '7. O DELÍRIO' not found")
	}
	if heading+1 >= len(blocks) {
		t.Fatalf("heading is the last block")
	}
	next := blocks[heading+1]
	if next.Kind != Paragraph || !strings.HasPrefix(next.Text, "Que me conste, ainda ninguém relatou o seu próprio delírio;") {
		t.Errorf("block after heading = (%s) %q", kindName(next.Kind), next.Text)
	}

	if !containsBlock(blocks, "interessante saber o que se passou na minha cabeça") {
		t.Errorf("hyphen join across lines missing")
	}
	if !hasPrefix(blocks, Paragraph, "Primeiramente, tomei a figura de um barbeiro chinês") {
		t.Errorf("missing 'Primeiramente...' paragraph")
	}

	pageSizes := make(map[int]int, len(pages))
	for _, p := range pages {
		pageSizes[p.Index] = len(p.Chars)
	}
	lastPage := -1
	for bi, b := range blocks {
		if len(b.Spans) == 0 {
			t.Errorf("block %d has no spans", bi)
			continue
		}
		prevSpanPage := -1
		for _, s := range b.Spans {
			size, ok := pageSizes[s.Page]
			if !ok {
				t.Errorf("block %d span refers to unknown page %d", bi, s.Page)
				continue
			}
			if s.Start < 0 || s.End > size || s.Start >= s.End {
				t.Errorf("block %d bad span %+v (page size %d)", bi, s, size)
			}
			if prevSpanPage > s.Page {
				t.Errorf("block %d spans not in page order: %+v", bi, b.Spans)
			}
			prevSpanPage = s.Page
		}
		if b.Spans[0].Page < lastPage {
			t.Errorf("block %d starts on page %d after block on page %d", bi, b.Spans[0].Page, lastPage)
		}
		lastPage = b.Spans[0].Page
	}
}

func hasPrefix(blocks []Block, kind Kind, prefix string) bool {
	for _, b := range blocks {
		if b.Kind == kind && strings.HasPrefix(b.Text, prefix) {
			return true
		}
	}
	return false
}

func hasSuffix(blocks []Block, suffix string) bool {
	for _, b := range blocks {
		if strings.HasSuffix(b.Text, suffix) {
			return true
		}
	}
	return false
}

func containsBlock(blocks []Block, sub string) bool {
	for _, b := range blocks {
		if strings.Contains(b.Text, sub) {
			return true
		}
	}
	return false
}

type synLine struct {
	text string
	x, y float64
	h    float64
}

func makePage(index int, lines ...synLine) Page {
	var chars []pdf.Char
	for _, sl := range lines {
		h := sl.h
		if h == 0 {
			h = 0.01
		}
		cx := sl.x
		for _, r := range sl.text {
			if r == ' ' {
				chars = append(chars, pdf.Char{R: ' '})
				cx += 0.005
				continue
			}
			chars = append(chars, pdf.Char{
				R:   r,
				Box: pdf.Rect{X0: cx, Y0: sl.y, X1: cx + 0.009, Y1: sl.y + h},
			})
			cx += 0.01
		}
		chars = append(chars, pdf.Char{R: '\n'})
	}
	return Page{Index: index, Chars: chars}
}

func makeRotatedPage(index int, text string, x, y, h float64, body ...synLine) Page {
	p := makePage(index, body...)
	cy := y
	for _, r := range text {
		p.Chars = append([]pdf.Char{{
			R:       r,
			Box:     pdf.Rect{X0: x, Y0: cy, X1: x + 0.01, Y1: cy + h},
			Rotated: true,
		}}, p.Chars...)
		cy += h
	}
	return p
}

func texts(blocks []Block) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		out[i] = b.Text
	}
	return out
}

func TestIndentationBreak(t *testing.T) {
	p := makePage(0,
		synLine{text: "This is the first paragraph and it runs long enough to fill the line x", x: 0.1, y: 0.10},
		synLine{text: "and it continues on this second line without any punctuation x", x: 0.1, y: 0.125},
		synLine{text: "Second paragraph begins here and is indented slightly x", x: 0.13, y: 0.15},
		synLine{text: "and continues back at the normal left margin x", x: 0.1, y: 0.175},
	)
	blocks := Build([]Page{p})
	if len(blocks) != 2 {
		t.Fatalf("blocks = %q", texts(blocks))
	}
	if !strings.HasPrefix(blocks[1].Text, "Second paragraph") {
		t.Errorf("second block = %q", blocks[1].Text)
	}
}

func TestDialogueDashBreak(t *testing.T) {
	p := makePage(0,
		synLine{text: "Narration line that is long enough to reach the right margin for sure x", x: 0.1, y: 0.10},
		synLine{text: "— Dialogue starts here and it also runs long enough to reach the margin x", x: 0.1, y: 0.125},
		synLine{text: "and the dialogue continues on this line without stopping x", x: 0.1, y: 0.15},
	)
	blocks := Build([]Page{p})
	if len(blocks) != 2 {
		t.Fatalf("blocks = %q", texts(blocks))
	}
	if !strings.HasPrefix(blocks[1].Text, "— Dialogue") {
		t.Errorf("dialogue block = %q", blocks[1].Text)
	}
}

func TestVerticalGapBreak(t *testing.T) {
	p := makePage(0,
		synLine{text: "First line of the page that runs long enough to fill the measure x", x: 0.1, y: 0.10},
		synLine{text: "Second line of the page that also runs long enough to fill x", x: 0.1, y: 0.125},
		synLine{text: "Third line of the page that also runs long enough to fill x", x: 0.1, y: 0.15},
		synLine{text: "After a big vertical gap a new paragraph starts here x", x: 0.1, y: 0.21},
	)
	blocks := Build([]Page{p})
	if len(blocks) != 2 {
		t.Fatalf("blocks = %q", texts(blocks))
	}
	if !strings.HasPrefix(blocks[1].Text, "After a big vertical gap") {
		t.Errorf("second block = %q", blocks[1].Text)
	}
}

func TestHeadingDetection(t *testing.T) {
	p := makePage(0,
		synLine{text: "Body line before the heading that is long enough to fill x", x: 0.1, y: 0.10},
		synLine{text: "Chapter One", x: 0.1, y: 0.15, h: 0.02},
		synLine{text: "Body line after the heading that is long enough to fill x", x: 0.1, y: 0.20},
	)
	blocks := Build([]Page{p})
	if len(blocks) != 3 {
		t.Fatalf("blocks = %q", texts(blocks))
	}
	if blocks[1].Kind != Heading || blocks[1].Text != "Chapter One" {
		t.Errorf("heading = (%s) %q", kindName(blocks[1].Kind), blocks[1].Text)
	}
	if blocks[0].Kind != Paragraph || blocks[2].Kind != Paragraph {
		t.Errorf("kinds = %v", []Kind{blocks[0].Kind, blocks[1].Kind, blocks[2].Kind})
	}
}

func TestCrossPageContinuation(t *testing.T) {
	p0 := makePage(0,
		synLine{text: "First line of the paragraph on the first page that is long x", x: 0.1, y: 0.10},
		synLine{text: "the paragraph continues at the bottom of the page and does not end x", x: 0.1, y: 0.125},
	)
	p1 := makePage(1,
		synLine{text: "here is the continuation on the next page and it is long x", x: 0.1, y: 0.10},
		synLine{text: "and it ends here on the second page with some more words x", x: 0.1, y: 0.125},
	)
	blocks := Build([]Page{p0, p1})
	if len(blocks) != 1 {
		t.Fatalf("blocks = %q", texts(blocks))
	}
	if len(blocks[0].Spans) != 2 {
		t.Fatalf("spans = %+v", blocks[0].Spans)
	}
	if !strings.Contains(blocks[0].Text, "does not end") || !strings.Contains(blocks[0].Text, "here is the continuation") {
		t.Errorf("text = %q", blocks[0].Text)
	}
	if blocks[0].Spans[0].Page != 0 || blocks[0].Spans[1].Page != 1 {
		t.Errorf("spans = %+v", blocks[0].Spans)
	}
}

func TestRepeatedHeaderRemoved(t *testing.T) {
	p0 := makePage(0,
		synLine{text: "THE RUNNING HEADER", x: 0.4, y: 0.05},
		synLine{text: "Body line of the first page that is long enough to fill x", x: 0.1, y: 0.10},
		synLine{text: "Another body line of the first page that is long enough x", x: 0.1, y: 0.125},
	)
	p1 := makePage(1,
		synLine{text: "THE RUNNING HEADER", x: 0.4, y: 0.05},
		synLine{text: "Body line of the second page that is long enough to fill x", x: 0.1, y: 0.10},
		synLine{text: "Another body line of the second page that is long enough x", x: 0.1, y: 0.125},
	)
	blocks := Build([]Page{p0, p1})
	for _, b := range blocks {
		if strings.Contains(b.Text, "RUNNING HEADER") {
			t.Errorf("header not removed: %q", b.Text)
		}
	}
	if len(blocks) == 0 || !strings.HasPrefix(blocks[0].Text, "Body line of the first page") {
		t.Errorf("blocks = %q", texts(blocks))
	}
}

func TestPageNumberLineRemoved(t *testing.T) {
	p := makePage(4,
		synLine{text: "5", x: 0.1, y: 0.05},
		synLine{text: "Body line of the page that is long enough to fill the measure x", x: 0.1, y: 0.10},
		synLine{text: "Another body line of the page that is long enough to fill x", x: 0.1, y: 0.125},
	)
	blocks := Build([]Page{p})
	if len(blocks) == 0 {
		t.Fatal("no blocks")
	}
	if blocks[0].Text == "5" || strings.HasPrefix(blocks[0].Text, "5 ") {
		t.Errorf("page number not removed: %q", blocks[0].Text)
	}
	if !strings.HasPrefix(blocks[0].Text, "Body line of the page") {
		t.Errorf("first block = %q", blocks[0].Text)
	}
}

func TestPageNumberTokenRemoved(t *testing.T) {
	p := makePage(4,
		synLine{text: "5", x: 0.05, y: 0.10},
		synLine{text: "Body line of the page that is long enough to fill the measure x", x: 0.1, y: 0.10},
		synLine{text: "Another body line of the page that is long enough to fill x", x: 0.1, y: 0.125},
	)
	blocks := Build([]Page{p})
	if len(blocks) == 0 {
		t.Fatal("no blocks")
	}
	if !strings.HasPrefix(blocks[0].Text, "Body line of the page") {
		t.Errorf("leading page number not removed: %q", blocks[0].Text)
	}
}

func TestHyphenJoin(t *testing.T) {
	p := makePage(0,
		synLine{text: "This is an interessan\x02", x: 0.1, y: 0.10},
		synLine{text: "te detail that should join into one word x", x: 0.1, y: 0.125},
	)
	blocks := Build([]Page{p})
	if len(blocks) != 1 {
		t.Fatalf("blocks = %q", texts(blocks))
	}
	if !strings.Contains(blocks[0].Text, "interessante detail") {
		t.Errorf("hyphen not joined: %q", blocks[0].Text)
	}
}

func TestRotatedIgnored(t *testing.T) {
	p := makeRotatedPage(0, "MEMÓRIAS", 0.05, 0.05, 0.01,
		synLine{text: "Body line of the page that is long enough to fill the measure x", x: 0.1, y: 0.3},
		synLine{text: "Another body line of the page that is long enough to fill x", x: 0.1, y: 0.325},
	)
	blocks := Build([]Page{p})
	for _, b := range blocks {
		if strings.Contains(b.Text, "MEMÓRIAS") {
			t.Errorf("rotated text leaked: %q", b.Text)
		}
	}
}

func TestEmpty(t *testing.T) {
	if blocks := Build(nil); len(blocks) != 0 {
		t.Errorf("Build(nil) = %q", texts(blocks))
	}
	if blocks := Build([]Page{}); len(blocks) != 0 {
		t.Errorf("Build(empty) = %q", texts(blocks))
	}
}

func BenchmarkBuild(b *testing.B) {
	fixture := loadFixture(b)
	const copies = 300
	pages := make([]Page, 0, len(fixture)*copies)
	for k := 0; k < copies; k++ {
		for _, p := range fixture {
			pages = append(pages, Page{Index: k*len(fixture) + p.Index, Chars: p.Chars})
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Build(pages)
	}
}
