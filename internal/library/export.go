package library

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// ExportMeta describes the book an export is made from, for the front
// matter note apps like Obsidian read.
type ExportMeta struct {
	Title, Author string
	Source        string    // the book's file path
	Exported      time.Time // when the export was made
}

// FrontMatter is a YAML front matter block (between "---" lines) naming
// the book, its file and the export date. Strings are always quoted.
func FrontMatter(m ExportMeta) string {
	lines := []string{"---", "title: " + yamlQuote(oneLine(m.Title))}
	if author := oneLine(m.Author); author != "" {
		lines = append(lines, "author: "+yamlQuote(author))
	}
	if m.Source != "" {
		lines = append(lines, "source: "+yamlQuote(m.Source))
	}
	if !m.Exported.IsZero() {
		lines = append(lines, "exported: "+m.Exported.Format("2006-01-02"))
	}
	lines = append(lines, "---")
	return strings.Join(lines, "\n") + "\n"
}

// ExportNotes writes a book's notes as Markdown under a front matter
// block: what the Export and Copy as Markdown actions produce. pageName
// cites pages by their printed numbers (nil = page+1).
func ExportNotes(w io.Writer, m ExportMeta, chapters []ExportChapter, anns []Annotation, pageName func(int) string) error {
	if _, err := io.WriteString(w, FrontMatter(m)+"\n"); err != nil {
		return err
	}
	return ExportMarkdownPages(w, m.Title, m.Author, chapters, anns, pageName)
}

// yamlQuote returns s as a YAML double-quoted scalar: safe whatever it
// holds (colons, "#", quotes, a leading "-" or "---", line breaks).
func yamlQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == utf8.RuneError, r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0, r == 0x2028, r == 0x2029, r == 0xfeff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
