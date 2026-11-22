package reflow

import (
	"fmt"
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

// TestOutlineScannedTextbook uses headings as a badly scanned textbook
// yields them: front matter noise, a contents page, lessons with running
// headers, exercises numbered too, and an index with a header per page.
func TestOutlineScannedTextbook(t *testing.T) {
	blocks := []Block{
		headingBlock(2, "/ Gramática Latina"),
		headingBlock(3, "Isbn: 85-02-00307-0"),
		headingBlock(3, "Almeida, Napoleão Mendes de, 1911-1998"),
		headingBlock(5, "L. - lição"),
		headingBlock(6, "Liçxo Irção Irção"),
		headingBlock(6, "Irção"),
		headingBlock(8, "Prefácio a Verdadeira Importância do Latim"),
		headingBlock(12, "Método"),
		headingBlock(13, "LiÇÃO I NOMINATIVO"),
		headingBlock(14, "14 (§ 4) uçÃO 1 - NOMINATIVO"),
		headingBlock(16, "Lição 2 Vocativo"),
		headingBlock(18, "LiÇÃO 3 DATIVO"),
		headingBlock(20, "bcll"),
		headingBlock(21, "b) c) d)"),
		headingBlock(22, "EXERCíCIO 1"),
		headingBlock(23, "LIÇÃO 4 - ABrA TlVO - ACUSATIVO (§ 26) 23"),
		headingBlock(23, "LiÇÃO 4 ABLATIVO"),
		headingBlock(24, "EXERCíCIO 2"),
		headingBlock(25, "EXERCíCIO 3"),
		headingBlock(26, "EXERCíCIO 4"),
		headingBlock(27, "EXERCíCIO 5"),
		headingBlock(28, "LrçAo 5 Voz Passiva - Agente da Passiva 59 Lição 5 Voz Passiva"),
		headingBlock(40, "ÍNDICE - Os números indicam parágrafos AD-ADJUNTO"),
		headingBlock(42, "ÍNDICE - Os números indicam parágrafos ADJUNTO (Cont.)-ANO"),
	}
	got := Outline(blocks)
	want := []Chapter{
		{Title: "Prefácio a Verdadeira Importância do Latim", Page: 8},
		{Title: "Método", Page: 12},
		{Title: "Lição 1 — Nominativo", Page: 13},
		{Title: "Lição 2 — Vocativo", Page: 16},
		{Title: "Lição 3 — Dativo", Page: 18},
		{Title: "Lição 4 — Ablativo", Page: 23},
		{Title: "Lição 5 — Voz Passiva - Agente da Passiva", Page: 28},
		{Title: "Índice", Page: 40},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d chapters, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Title != want[i].Title || got[i].Page != want[i].Page {
			t.Errorf("chapter %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// numbered chapters split into number and name for the contents list
	if c := got[4]; c.Num != "3" || c.Name != "Dativo" {
		t.Errorf("chapter 4 num/name = %q/%q", c.Num, c.Name)
	}
	if c := got[0]; c.Num != "" || c.Name != "" {
		t.Errorf("front matter should have no number: %+v", c)
	}
}

// TestOutlineNumberedChapters covers "7. Title" novels and "INTENÇÃO 5:"
// style documents, with matter before and after.
func TestOutlineNumberedChapters(t *testing.T) {
	blocks := []Block{headingBlock(4, "Apresentação"), headingBlock(4, "O leitor")}
	names := []string{"ÓBITO DO AUTOR", "O EMPLASTO", "A GENEALOGIA", "A IDEIA FIXA", "UM ESPIRITUOSO", "O DELÍRIO"}
	for i, n := range names {
		blocks = append(blocks, headingBlock(11+i, fmt.Sprintf("%d. %s", i+1, n)))
	}
	blocks = append(blocks, headingBlock(30, "Sobre o Autor"))
	got := Outline(blocks)
	if len(got) != 8 || got[0].Title != "Apresentação" || got[1].Title != "1. Óbito do Autor" || got[6].Title != "6. O Delírio" || got[7].Title != "Sobre o Autor" {
		t.Fatalf("got %+v", got)
	}

	var faq []Block
	for i, topic := range []string{"Saudação", "Cartão", "Empréstimo", "Golpe", "Taxas"} {
		faq = append(faq, headingBlock(i+1, fmt.Sprintf("INTENÇÃO %d: %s", i+1, topic)))
	}
	got = Outline(faq)
	if len(got) != 5 || got[2].Title != "Intenção 3 — Empréstimo" {
		t.Fatalf("got %+v", got)
	}
}

// TestOutlineGivesUpOnNoise: a scan whose "headings" are mostly junk gets
// no outline rather than a misleading one.
func TestOutlineGivesUpOnNoise(t *testing.T) {
	var blocks []Block
	for i := 0; i < 30; i++ {
		blocks = append(blocks, headingBlock(i, fmt.Sprintf("b%d) c) d)", i)), headingBlock(i, fmt.Sprintf("bcll %c", 'a'+i%26)), headingBlock(i, fmt.Sprintf("l — l — %d", i)))
	}
	blocks = append(blocks, headingBlock(40, "Real Heading"), headingBlock(41, "Another Heading"))
	if got := Outline(blocks); got != nil {
		t.Fatalf("got %+v", got)
	}
}
