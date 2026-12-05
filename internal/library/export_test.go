package library

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFrontMatter(t *testing.T) {
	got := FrontMatter(ExportMeta{
		Title:    "Memórias Póstumas de Brás Cubas",
		Author:   "Machado de Assis",
		Source:   "/home/me/books/Memórias.pdf",
		Exported: time.Date(2026, 12, 5, 23, 30, 0, 0, time.Local),
	})
	want := `---
title: "Memórias Póstumas de Brás Cubas"
author: "Machado de Assis"
source: "/home/me/books/Memórias.pdf"
exported: 2026-12-05
---
`
	if got != want {
		t.Errorf("FrontMatter:\n%s\nwant:\n%s", got, want)
	}
	// No author, no date: those lines are left out.
	if got := FrontMatter(ExportMeta{Title: "T"}); got != "---\ntitle: \"T\"\n---\n" {
		t.Errorf("FrontMatter(title only) = %q", got)
	}
}

// TestFrontMatterQuoting: titles that YAML would misread unquoted
// (colons, comments, quotes, a document marker, line breaks, control
// characters) stay one quoted string that reads back as written.
func TestFrontMatterQuoting(t *testing.T) {
	for _, s := range []string{
		`Dom Casmurro: a novel`,
		`# not a comment`,
		`"Quoted" and \backslashed\`,
		`---`,
		`- a list? no`,
		"bell\a and del\x7f",
		"line\u2028separator",
		`C:\Books\file.pdf`,
		`{a: [b]} & *alias !tag %dir @at ` + "`tick`",
	} {
		q := yamlQuote(s)
		if !strings.HasPrefix(q, `"`) || !strings.HasSuffix(q, `"`) || strings.ContainsAny(q, "\n\r") {
			t.Errorf("yamlQuote(%q) = %s: not one double-quoted line", s, q)
			continue
		}
		// YAML's double-quoted escapes used here (\" \\ \n \t \uXXXX) read
		// the same as Go's.
		back, err := strconv.Unquote(q)
		if err != nil || back != s {
			t.Errorf("yamlQuote(%q) = %s, reads back as %q (%v)", s, q, back, err)
		}
	}
	// A title with a line break becomes one line in the front matter.
	fm := FrontMatter(ExportMeta{Title: "Part one\nPart two"})
	if !strings.Contains(fm, `title: "Part one Part two"`) {
		t.Errorf("multi-line title: %q", fm)
	}
}

func TestExportNotes(t *testing.T) {
	anns := []Annotation{{Kind: AnnotHighlight, Page: 0, Start: 0, End: 4, Text: "Hello", Color: ColorGreen}}
	var sb strings.Builder
	m := ExportMeta{Title: "Book", Author: "Ann", Source: "/b.pdf", Exported: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	if err := ExportNotes(&sb, m, nil, anns, nil); err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: \"Book\"\nauthor: \"Ann\"\nsource: \"/b.pdf\"\nexported: 2026-01-02\n---\n\n" +
		"# Book\n*Ann*\n\n> Hello\n> — p. 1 · green\n"
	if sb.String() != want {
		t.Errorf("ExportNotes:\n%s\nwant:\n%s", sb.String(), want)
	}
}
