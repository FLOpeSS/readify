package reflow

import (
	"strings"
	"testing"
)

func headingBlock(page int, text string) Block {
	return Block{
		Kind:  Heading,
		Text:  text,
		Spans: []Span{{Page: page, Start: 0, End: 1}},
	}
}

func TestOutlineTitleCase(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"7. O DELÍRIO", "7. O Delírio"},
		{"CAPÍTULO IV", "Capítulo IV"},
		{"MEMÓRIAS PÓSTUMAS DE BRÁS CUBAS", "Memórias Póstumas de Brás Cubas"},
		{"ÓBITO DO AUTOR", "Óbito do Autor"},
		{"E O VENTO LEVOU", "E o Vento Levou"},
		{"THE OLD MAN AND THE SEA", "The Old Man and the Sea"},
		{"  CAPÍTULO   I  ", "Capítulo I"},
		{"Chapter One", "Chapter One"},
		{"OK", "OK"},
	}
	for _, tt := range tests {
		blocks := []Block{
			headingBlock(0, tt.in),
			headingBlock(1, "A FILLER HEADING"),
		}
		got := Outline(blocks)
		if len(got) != 2 {
			t.Errorf("Outline(%q) returned %d chapters, want 2", tt.in, len(got))
			continue
		}
		if got[0].Title != tt.want {
			t.Errorf("Outline(%q)[0].Title = %q, want %q", tt.in, got[0].Title, tt.want)
		}
	}
}

func TestOutlineTitleCleaningAppliesWithoutCaps(t *testing.T) {
	blocks := []Block{
		headingBlock(0, "  Chapter   One  "),
		headingBlock(1, "Chapter Two"),
	}
	got := Outline(blocks)
	if len(got) != 2 {
		t.Fatalf("chapters = %+v", got)
	}
	if got[0].Title != "Chapter One" {
		t.Errorf("title = %q", got[0].Title)
	}
}

func TestOutlineNoise(t *testing.T) {
	long := strings.Repeat("A", 121)
	blocks := []Block{
		headingBlock(0, long),
		headingBlock(1, "123 ..."),
		headingBlock(2, "A RUNNING HEAD"),
		headingBlock(3, "A RUNNING HEAD"),
		headingBlock(4, "A RUNNING HEAD"),
		headingBlock(5, "First Chapter"),
		headingBlock(6, "Second Chapter"),
	}
	got := Outline(blocks)
	if len(got) != 2 {
		t.Fatalf("chapters = %+v", got)
	}
	if got[0].Title != "First Chapter" || got[0].Page != 5 {
		t.Errorf("chapter 0 = %+v", got[0])
	}
	if got[1].Title != "Second Chapter" || got[1].Page != 6 {
		t.Errorf("chapter 1 = %+v", got[1])
	}
	for _, c := range got {
		if strings.Contains(c.Title, "Running Head") {
			t.Errorf("running head kept: %+v", c)
		}
	}
}

func TestOutlineRepeatedTitleBelowThreshold(t *testing.T) {
	blocks := []Block{
		headingBlock(0, "BOOK TWO"),
		headingBlock(1, "BOOK TWO"),
		headingBlock(2, "Chapter"),
	}
	got := Outline(blocks)
	if len(got) != 3 {
		t.Fatalf("chapters = %+v", got)
	}
	for i := 0; i < 2; i++ {
		if got[i].Title != "Book Two" {
			t.Errorf("chapter %d = %+v", i, got[i])
		}
	}
}

func TestOutlineMergeSamePage(t *testing.T) {
	blocks := []Block{
		headingBlock(0, "CAPÍTULO I"),
		headingBlock(0, "ÓBITO DO AUTOR"),
		headingBlock(5, "CAPÍTULO II"),
	}
	got := Outline(blocks)
	if len(got) != 2 {
		t.Fatalf("chapters = %+v", got)
	}
	if got[0].Title != "Capítulo I — Óbito do Autor" || got[0].Page != 0 {
		t.Errorf("chapter 0 = %+v", got[0])
	}
	if got[1].Title != "Capítulo II" || got[1].Page != 5 {
		t.Errorf("chapter 1 = %+v", got[1])
	}
}

func TestOutlineDepth(t *testing.T) {
	blocks := []Block{
		headingBlock(0, "1.1 Introduction"),
		headingBlock(1, "2.3.4 Deep Section"),
		headingBlock(2, "7. O DELÍRIO"),
		headingBlock(3, "5 Top Level"),
	}
	got := Outline(blocks)
	if len(got) != 4 {
		t.Fatalf("chapters = %+v", got)
	}
	want := []int{1, 2, 0, 0}
	for i, w := range want {
		if got[i].Depth != w {
			t.Errorf("chapter %d depth = %d, want %d (%+v)", i, got[i].Depth, w, got[i])
		}
	}
}

func TestOutlineIgnoresParagraphs(t *testing.T) {
	blocks := []Block{
		{Kind: Paragraph, Text: "CAPÍTULO I", Spans: []Span{{Page: 0}}},
		headingBlock(1, "Chapter One"),
		headingBlock(2, "Chapter Two"),
	}
	got := Outline(blocks)
	if len(got) != 2 {
		t.Fatalf("chapters = %+v", got)
	}
	if got[0].Title != "Chapter One" {
		t.Errorf("chapter 0 = %+v", got[0])
	}
}

func TestOutlineTooFew(t *testing.T) {
	if got := Outline(nil); got != nil {
		t.Errorf("Outline(nil) = %+v", got)
	}
	if got := Outline([]Block{headingBlock(0, "Chapter One")}); got != nil {
		t.Errorf("single heading = %+v", got)
	}
	blocks := []Block{
		headingBlock(0, "Chapter One"),
		headingBlock(1, "123"),
	}
	if got := Outline(blocks); got != nil {
		t.Errorf("one surviving heading = %+v", got)
	}
}

func TestOutlineFixture(t *testing.T) {
	pages := loadFixture(t)
	blocks := Build(pages)
	for _, b := range blocks {
		if b.Kind == Heading {
			if len(b.Spans) > 0 {
				t.Logf("heading: page %d %q", b.Spans[0].Page, b.Text)
			} else {
				t.Logf("heading: (no span) %q", b.Text)
			}
		}
	}
	got := Outline(blocks)
	t.Logf("outline: %+v", got)
	if got != nil {
		t.Fatalf("Outline = %+v, want nil", got)
	}
}

func TestOutlineDropsDotLeaders(t *testing.T) {
	h := func(text string, page int) Block {
		return Block{Kind: Heading, Text: text, Spans: []Span{{Page: page, Start: 0, End: 1}}}
	}
	got := Outline([]Block{
		h("1. Óbito do Autor", 3),
		h("Não desci ,e acrescentei um versículo ao Evangelho: — Virgília.......", 4),
		h("Prefácio …… 7", 5),
		h("Não desci ,e acrescentei um versículo ao Evangelho:", 5),
		h("2. O Emplasto", 6),
	})
	if len(got) != 2 || got[0].Title != "1. Óbito do Autor" || got[1].Title != "2. O Emplasto" {
		t.Fatalf("got %+v", got)
	}
}
