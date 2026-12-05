package library

import (
	"context"
	"testing"
	"time"
)

func TestNormalizePageTextHyphens(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"quando ia a galgá- lo, via", "quando ia a galgá-lo, via"}, // the line break became a space
		{"eu trepava- lhe ao dorso", "eu trepava-lhe ao dorso"},
		{"peço-\r\n-lhe só", "peço-lhe só"}, // Portuguese repeats a compound's hyphen
		{"recém- \n -nascido", "recém-nascido"},
		{"entra-\nnhas", "entranhas"},              // a syllable break still closes up
		{"puer, i- menino", "puer, i- menino"},     // a vocabulary list, not a broken word
		{"I- Que é advérbio", "I- Que é advérbio"}, // a numbered heading
		{"Neve, Neu- Cícero", "Neve, Neu- Cícero"},
		{"fim - começo", "fim - começo"}, // a dash between words
	} {
		if got := normalizePageText(c.in); got != c.want {
			t.Errorf("normalizePageText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestBuildFTSQueryHyphens(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"galgá-lo", `("galgá lo"* OR "galgálo"*)`},
		{"via-me agarrado", `("via me" OR "viame") "agarrado"*`},
		{"recém-nascido,", `("recém nascido"* OR "recémnascido"*)`},
		{"a/b", `"a" "b"*`}, // only hyphens join
		{"saltar", `"saltar"*`},
		{`"galgá-lo"`, `"galgá lo"*`}, // a quoted phrase as before
	} {
		if got := buildFTSQuery(c.in); got != c.want {
			t.Errorf("buildFTSQuery(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

// TestSearchHyphenatedWords: a hyphenated word is found as written, whether
// the PDF split it with a space or across a line, and snippets show it
// whole.
func TestSearchHyphenatedWords(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "hyphens", time.Now())
	src := &fakeSource{pages: []string{
		"quando ia a galgá- lo, via-me agarrado",
		"estendendo-lhe os braços e via-\nme ali",
		"peço-\r\n-lhe só uns dez minutos",
	}}
	if err := db.IndexBook(context.Background(), b.ID, src, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		q     string
		pages []int
	}{
		{"galgá-lo", []int{0}},
		{"via-me", []int{0, 1}}, // the second split at its hyphen by a line break
		{"peço-lhe", []int{2}},
		{"viame", []int{1}},
	} {
		hits, err := db.SearchBook(b.ID, c.q, 10)
		if err != nil {
			t.Fatalf("%q: %v", c.q, err)
		}
		var pages []int
		for _, h := range hits {
			pages = append(pages, h.Page)
		}
		if !equalInts(pages, c.pages) {
			t.Errorf("SearchBook(%q) pages = %v, want %v", c.q, pages, c.pages)
		}
	}
	if hits, _ := db.SearchBook(b.ID, "galgá-lo", 1); len(hits) == 1 && hits[0].Snippet != "quando ia a galgá-lo, via-me agarrado" {
		t.Errorf("snippet = %q, want the word closed up", hits[0].Snippet)
	}
}

// TestOldTextIndexedAgain: books indexed before textVersion stay
// searchable and are queued to be indexed again.
func TestOldTextIndexedAgain(t *testing.T) {
	db := newTestDB(t)
	b := newBook(t, db, "old", time.Now())
	if err := db.IndexBook(context.Background(), b.ID, &fakeSource{pages: []string{"galgá- lo"}}, nil); err != nil {
		t.Fatal(err)
	}
	if need, _ := db.NeedsIndex(); len(need) != 0 {
		t.Fatalf("a freshly indexed book needs indexing: %v", need)
	}
	if _, err := db.db.Exec(`UPDATE books SET text_version = ?`, textVersion-1); err != nil {
		t.Fatal(err)
	}
	if need, _ := db.NeedsIndex(); len(need) != 1 {
		t.Errorf("a book indexed by an older version is not queued again")
	}
	if hits, _ := db.SearchBook(b.ID, "galgá", 10); len(hits) != 1 {
		t.Errorf("its old text should stay searchable meanwhile")
	}
}
