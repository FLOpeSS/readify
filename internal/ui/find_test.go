package ui

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/sneto/reader/internal/pdf"
	"github.com/sneto/reader/internal/render"
)

// fakeLayout lays text out as one line of equal boxes; '\n' starts a new
// line, like the generated line breaks in PDFium's text.
func fakeLayout(s string) *pdf.TextLayout {
	l := &pdf.TextLayout{}
	x, y := 0.0, 0.0
	for _, r := range s {
		c := pdf.Char{R: r}
		switch r {
		case '\n':
			x, y = 0, y+0.02
		case '\r', ' ', '\x02':
		default:
			c.Box = pdf.Rect{X0: x, Y0: y, X1: x + 0.01, Y1: y + 0.015}
		}
		x += 0.01
		l.Chars = append(l.Chars, c)
	}
	return l
}

// texts returns the matched text of each range.
func texts(s string, ms [][2]int) []string {
	rs := []rune(s)
	var out []string
	for _, m := range ms {
		out = append(out, string(rs[m[0]:m[1]]))
	}
	return out
}

func TestFindMatches(t *testing.T) {
	cases := []struct {
		page, query string
		want        []string
	}{
		// accents and case are ignored, the last word is a prefix
		{"Saltarem os saltos; SALTAR é preciso.", "saltar", []string{"Saltarem", "SALTAR"}},
		{"A Ação e a acao.", "ACAO", []string{"Ação", "acao"}},
		// every word is marked; only the last one is a prefix
		{"o delírio do delirante; um delir", "delirio del", []string{"delírio", "delirante", "delir"}},
		{"o delírio e os delírios", "delirio o", []string{"o", "delírio", "os"}},
		// a quoted phrase must be whole and in order
		{"quincas borba e borba quincas", `"quincas borba"`, []string{"quincas borba"}},
		{"quincas borba e borba quincas", `"borba qui`, []string{"quincas", "borba", "borba", "quincas"}}, // unbalanced: plain words
		// a word split at a line end is one word
		{"entra\x02\r\nnhas da terra", "entranhas", []string{"entra\x02\r\nnhas"}},
		{"galgá-\r\nlo depressa", "galgalo", []string{"galgá-\r\nlo"}},
		{"bem-\r\nvindo", "bemvindo", []string{"bem-\r\nvindo"}}, // the index joins it too
		{"bem-\r\nvindo", "vindo", nil},
		// "-" inside a line is a separator, as in the index
		{"guarda-chuva", "chuva", []string{"chuva"}},
		{"nada aqui", "outra", nil},
		{"qualquer", "", nil},
	}
	for _, c := range cases {
		got := texts(c.page, findMatches(fakeLayout(c.page), parseFind(c.query)))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("find %q in %q = %q, want %q", c.query, c.page, got, c.want)
		}
	}
}

func TestStepFind(t *testing.T) {
	pages := []int{3, 7, 8, 12}
	counts := map[int]int{3: 2, 7: 1, 8: 0, 12: 3} // p. 8 is in the index but no match is found on it
	count := func(p int) int { return counts[p] }
	walk := func(dir, here, steps int) []findPos {
		var out []findPos
		var cur findPos
		ok := false
		for i := 0; i < steps; i++ {
			cur, ok = stepFind(cur, ok, dir, here, pages, count)
			if !ok {
				t.Fatalf("no match after %v", out)
			}
			out = append(out, cur)
		}
		return out
	}
	// forward from p. 5: 7, then 12 (8 has none), then wrap to 3
	want := []findPos{{7, 0}, {12, 0}, {12, 1}, {12, 2}, {3, 0}, {3, 1}, {7, 0}}
	if got := walk(1, 5, 7); !reflect.DeepEqual(got, want) {
		t.Errorf("next from p.6 = %v, want %v", got, want)
	}
	// backward from p. 12: its last match first, then back through the book
	want = []findPos{{12, 2}, {12, 1}, {12, 0}, {7, 0}, {3, 1}, {3, 0}, {12, 2}}
	if got := walk(-1, 12, 7); !reflect.DeepEqual(got, want) {
		t.Errorf("previous from p.13 = %v, want %v", got, want)
	}
	// backward from p. 10 starts at the last match before it
	if got := walk(-1, 10, 1); got[0] != (findPos{7, 0}) {
		t.Errorf("previous from p.11 = %v, want 7/0", got)
	}
	// next and previous undo each other
	cur, _ := stepFind(findPos{12, 0}, true, -1, 0, pages, count)
	if back, _ := stepFind(cur, true, 1, 0, pages, count); back != (findPos{12, 0}) {
		t.Errorf("previous then next from 12/0 = %v", back)
	}
	if _, ok := stepFind(findPos{}, false, 1, 0, nil, count); ok {
		t.Error("a match without results")
	}
	if _, ok := stepFind(findPos{}, false, 1, 0, []int{8}, count); ok {
		t.Error("a match where none is found on the page")
	}
}

// TestFindOnBook marks a word's matches on a real page, centers the one
// chosen, and steps through them across pages.
//
//	READER_TEST_PDF=/path/book.pdf go test ./internal/ui -run FindOnBook -v
func TestFindOnBook(t *testing.T) {
	path := os.Getenv("READER_TEST_PDF")
	if path == "" {
		t.Skip("READER_TEST_PDF not set")
	}
	doc, err := pdf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := render.New(doc, render.Style{}, func() {})
	h := &harness{t: t, v: NewViewer(doc, r), now: time.Unix(1000, 0)}
	defer func() { r.Close(); h.v.Close(); doc.Close() }()
	h.frame()
	v := h.v

	// the most frequent long word on the first pages with text
	freq := map[string][]int{}
	var pages []int
	for p := 0; p < min(doc.PageCount(), 60); p++ {
		l := v.TextLayout(p)
		if l == nil {
			continue
		}
		seen := map[string]bool{}
		for _, w := range pageWords(l) {
			if len([]rune(w.text)) >= 6 && !seen[w.text] {
				seen[w.text] = true
				freq[w.text] = append(freq[w.text], p)
			}
		}
	}
	word := ""
	for w, ps := range freq {
		if len(ps) > len(freq[word]) || len(ps) == len(freq[word]) && w < word {
			word = w
		}
	}
	pages = freq[word]
	if len(pages) < 2 {
		t.Skip("no word repeats across pages in this book")
	}
	v.SetFindQuery(word)
	v.FindAt(pages[1], 0)
	h.frame()
	m, _ := v.pageFinds(pages[1], true)
	if len(m) == 0 {
		t.Fatalf("%q: no match found on page %d", word, pages[1]+1)
	}
	l := v.TextLayout(pages[1])
	var box pdf.Rect
	for _, rr := range l.Rects(m[0][0], m[0][1]) {
		box = box.Union(rr)
	}
	vr := v.normToView(pages[1], box, r.Style())
	top, bottom := v.visibleBand()
	if vr.Min.Y < top || vr.Max.Y > bottom {
		t.Errorf("chosen match at y %d–%d, outside the window band %d–%d", vr.Min.Y, vr.Max.Y, top, bottom)
	}
	if !v.FindShown() {
		t.Error("matches are not marked")
	}

	// stepping forward visits every match in page order, then wraps
	var got []findPos
	for range 40 {
		if _, ok := v.StepFind(1, pages); !ok {
			t.Fatal("no next match")
		}
		got = append(got, v.findCur)
		if v.findCur == (findPos{pages[1], 0}) {
			break
		}
	}
	total := 0
	for _, p := range pages {
		n, _ := v.FindCount(p)
		total += n
	}
	if total <= 40 && len(got) != total {
		t.Errorf("stepping visited %d matches, the pages have %d: %v", len(got), total, got)
	}
	for i := 1; i < len(got); i++ {
		a, b := got[i-1], got[i]
		if b.page < a.page && b.page != pages[0] || b.page == a.page && b.n != a.n+1 {
			t.Errorf("out of order: %v then %v", a, b)
		}
	}
	v.ShowFind(false)
	if v.FindShown() {
		t.Error("marks still shown after clearing")
	}
}
