package library

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestNoteFilter(t *testing.T) {
	anns := []Annotation{
		{ID: 1, Path: "/b/a.pdf", Kind: AnnotHighlight, Color: ColorYellow, Text: "O delírio de Brás", Note: ""},
		{ID: 2, Path: "/b/a.pdf", Kind: AnnotHighlight, Color: ColorGreen, Text: "Marcela amou-me", Note: "quinze meses e onze contos"},
		{ID: 3, Path: "/b/b.pdf", Kind: AnnotHighlight, Color: ColorGreen, Text: "Rosa", Note: "  "},
		{ID: 4, Path: "/b/a.pdf", Kind: AnnotBookmark, Page: 3},
	}
	ids := func(f NoteFilter) []int64 {
		var out []int64
		for _, a := range f.Filter(anns) {
			out = append(out, a.ID)
		}
		return out
	}
	cases := []struct {
		name string
		f    NoteFilter
		want []int64
	}{
		{"zero lets all through", NoteFilter{}, []int64{1, 2, 3, 4}},
		{"one color", NoteFilter{Colors: 1 << uint(ColorGreen)}, []int64{2, 3}},
		{"two colors", NoteFilter{Colors: 1<<uint(ColorGreen) | 1<<uint(ColorYellow)}, []int64{1, 2, 3}},
		{"has note (blank notes don't count)", NoteFilter{NoteOnly: true}, []int64{2}},
		{"book", NoteFilter{Path: "/b/b.pdf"}, []int64{3}},
		{"query ignores accents and case", NoteFilter{Query: "DELIRIO bras"}, []int64{1}},
		{"query looks in notes", NoteFilter{Query: "onze"}, []int64{2}},
		{"every word must match", NoteFilter{Query: "marcela rosa"}, nil},
		{"filters combine", NoteFilter{Colors: 1 << uint(ColorGreen), Path: "/b/a.pdf"}, []int64{2}},
	}
	for _, c := range cases {
		if got := ids(c.f); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if (NoteFilter{Query: "  "}).Active() {
		t.Error("a blank query should not count as a filter")
	}
}

func TestGroupByChapter(t *testing.T) {
	an := func(id int64, page int) Annotation { return Annotation{ID: id, Page: page} }
	anns := []Annotation{an(1, 0), an(2, 5), an(3, 6), an(4, 12), an(5, 30)}
	chs := []ExportChapter{
		{Title: "Part Two", Page: 20, Depth: 0}, // out of page order
		{Title: "Part One", Page: 4, Depth: 0},
		{Title: "Chapter\n1", Page: 6, Depth: 1},
		{Title: "A section", Page: 12, Depth: 2}, // too deep: folds into Chapter 1
		{Title: "Empty", Page: 15, Depth: 1},
	}
	got := GroupByChapter(anns, chs)
	type g struct {
		title string
		ids   []int64
	}
	var flat []g
	for _, gr := range got {
		var ids []int64
		for _, a := range gr.Notes {
			ids = append(ids, a.ID)
		}
		flat = append(flat, g{gr.Title, ids})
	}
	want := []g{{"", []int64{1}}, {"Part One", []int64{2}}, {"Chapter 1", []int64{3, 4}}, {"Part Two", []int64{5}}}
	if !reflect.DeepEqual(flat, want) {
		t.Errorf("groups = %+v, want %+v", flat, want)
	}
	if got := GroupByChapter(anns, nil); len(got) != 1 || got[0].Title != "" || len(got[0].Notes) != 5 {
		t.Errorf("no chapters: got %+v, want one untitled group", got)
	}
}

func TestChaptersRoundTrip(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "book.pdf")
	if chs, err := db.Chapters(path); err != nil || chs != nil {
		t.Fatalf("unknown book: %v, %v", chs, err)
	}
	want := []ExportChapter{{Title: "I", Page: 0}, {Title: "II", Page: 9, Depth: 1}}
	if err := db.SaveChapters(path, want); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveChapters(path, want[:1]); err != nil { // replaces
		t.Fatal(err)
	}
	got, err := db.Chapters(path)
	if err != nil || !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("Chapters = %v, %v; want %v", got, err, want[:1])
	}
	if err := db.SaveChapters(path, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Chapters(path); got != nil {
		t.Errorf("after forgetting: %v", got)
	}
}

func TestAllHighlightsNewestFirst(t *testing.T) {
	db := newTestDB(t)
	dir := t.TempDir()
	h1 := addHighlight(t, db, filepath.Join(dir, "a.pdf"), 3, 0, 4)
	addBookmark(t, db, filepath.Join(dir, "a.pdf"), 1)
	h2 := addHighlight(t, db, filepath.Join(dir, "b.pdf"), 0, 0, 4)
	h3 := addHighlight(t, db, filepath.Join(dir, "a.pdf"), 1, 0, 4)
	got, err := db.AllHighlights()
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, a := range got {
		ids = append(ids, a.ID)
	}
	if want := []int64{h3, h2, h1}; !reflect.DeepEqual(ids, want) {
		t.Errorf("AllHighlights = %v, want %v", ids, want)
	}
}
