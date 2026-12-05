package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Color is a highlight color.
type Color int

const (
	ColorYellow Color = iota
	ColorGreen
	ColorBlue
	ColorPink
	ColorPurple
)

// String returns the color's stable name.
func (c Color) String() string {
	switch c {
	case ColorGreen:
		return "green"
	case ColorBlue:
		return "blue"
	case ColorPink:
		return "pink"
	case ColorPurple:
		return "purple"
	default:
		return "yellow"
	}
}

// AnnotKind distinguishes a text highlight from a whole-page bookmark.
type AnnotKind int

const (
	AnnotHighlight AnnotKind = iota // a text range, optionally with a note
	AnnotBookmark                   // a whole page; Start/End = -1, no Rects
)

// Rect is in normalized coordinates of the FULL (uncropped) page: 0..1, origin
// top-left.
type Rect struct{ X0, Y0, X1, Y1 float64 }

// Annotation is one highlight or bookmark. Path is the canonical book file
// path; annotations are keyed by it (not by book id) so they survive a book
// being removed from and re-added to the library.
type Annotation struct {
	ID      int64
	Path    string // book file path (canonicalized on save)
	Kind    AnnotKind
	Page    int    // 0-based
	Start   int    // first char index on the page (highlight), -1 for bookmarks
	End     int    // char index one past the last char, -1 for bookmarks
	Rects   []Rect // highlight boxes, merged per line; nil for bookmarks
	Text    string // the highlighted text (for bookmarks: optional label, may be "")
	Note    string
	Color   Color
	Created time.Time
	Updated time.Time
}

// AnnotCount counts a book's highlights and bookmarks.
type AnnotCount struct{ Highlights, Bookmarks int }

// ExportChapter is a table-of-contents entry used to group the export; Page is
// 0-based.
type ExportChapter struct {
	Title string
	Page  int
	Depth int // 0 = top level
}

// annotationCols is the column list, in scan order, of the annotations table.
const annotationCols = "id, path, kind, page, start, end, rects, text, note, color, created, updated"

// AddAnnotation stores a new annotation (Path canonicalized, Created=Updated=now)
// and returns its ID. It validates the annotation, and a bookmark added for a
// page that already has one returns that existing annotation's ID (idempotent).
func (db *DB) AddAnnotation(a Annotation) (int64, error) {
	a.Path = cleanPath(a.Path)
	if a.Page < 0 {
		return 0, errors.New("annotation page must be >= 0")
	}
	if a.Kind == AnnotBookmark {
		if a.Start != -1 || a.End != -1 {
			return 0, errors.New("bookmark must have Start and End set to -1")
		}
	} else {
		if a.End <= a.Start {
			return 0, errors.New("highlight must have End > Start")
		}
		if len(a.Rects) == 0 {
			return 0, errors.New("highlight must have at least one rect")
		}
		for _, r := range a.Rects {
			if err := validateRect(r); err != nil {
				return 0, err
			}
		}
	}

	// A page can have at most one bookmark: re-adding it returns the existing ID.
	if a.Kind == AnnotBookmark {
		var existing int64
		err := db.db.QueryRow(`SELECT id FROM annotations WHERE path = ? AND page = ? AND kind = ?`,
			a.Path, a.Page, int(a.Kind)).Scan(&existing)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}

	rects := "[]"
	if a.Kind == AnnotHighlight {
		b, err := json.Marshal(a.Rects)
		if err != nil {
			return 0, err
		}
		rects = string(b)
	}

	now := timeToNano(time.Now())
	res, err := db.db.Exec(`
		INSERT INTO annotations (path, kind, page, start, end, rects, text, note, color, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Path, int(a.Kind), a.Page, a.Start, a.End, rects, a.Text, a.Note, int(a.Color), now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// validateRect reports whether a highlight box is inside the normalized page
// and has non-negative width and height.
func validateRect(r Rect) error {
	if r.X0 < 0 || r.X0 > 1 || r.Y0 < 0 || r.Y0 > 1 || r.X1 < 0 || r.X1 > 1 || r.Y1 < 0 || r.Y1 > 1 {
		return fmt.Errorf("annotation rect outside [0,1]: %+v", r)
	}
	if r.X1 < r.X0 || r.Y1 < r.Y0 {
		return fmt.Errorf("annotation rect has X1 < X0 or Y1 < Y0: %+v", r)
	}
	return nil
}

// UpdateAnnotation changes the note and color of an annotation and sets
// Updated=now.
func (db *DB) UpdateAnnotation(id int64, note string, color Color) error {
	_, err := db.db.Exec(`UPDATE annotations SET note = ?, color = ?, updated = ? WHERE id = ?`,
		note, int(color), timeToNano(time.Now()), id)
	return err
}

// DeleteAnnotation removes an annotation.
func (db *DB) DeleteAnnotation(id int64) error {
	_, err := db.db.Exec(`DELETE FROM annotations WHERE id = ?`, id)
	return err
}

// Annotations returns the annotations of a book, ordered by Page, then Start
// (bookmarks, Start=-1, first on their page), then ID.
func (db *DB) Annotations(path string) ([]Annotation, error) {
	rows, err := db.db.Query(
		`SELECT `+annotationCols+` FROM annotations WHERE path = ? ORDER BY page ASC, start ASC, id ASC`,
		cleanPath(path))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Annotation
	for rows.Next() {
		a, err := scanAnnotation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Annotation{}
	}
	return out, nil
}

// AnnotatedBooks returns, for every path with annotations, how many highlights
// and bookmarks it has.
func (db *DB) AnnotatedBooks() (map[string]AnnotCount, error) {
	rows, err := db.db.Query(`SELECT path, kind, COUNT(*) FROM annotations GROUP BY path, kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := map[string]AnnotCount{}
	for rows.Next() {
		var path string
		var kind int
		var n int
		if err := rows.Scan(&path, &kind, &n); err != nil {
			return nil, err
		}
		c := counts[path]
		if AnnotKind(kind) == AnnotHighlight {
			c.Highlights = n
		} else {
			c.Bookmarks = n
		}
		counts[path] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

// scanAnnotation reads one row in annotationCols order.
func scanAnnotation(s rowScanner) (Annotation, error) {
	var a Annotation
	var kind int
	var rects string
	var color int
	var created, updated int64
	if err := s.Scan(&a.ID, &a.Path, &kind, &a.Page, &a.Start, &a.End, &rects, &a.Text, &a.Note, &color, &created, &updated); err != nil {
		return Annotation{}, err
	}
	a.Kind = AnnotKind(kind)
	a.Color = Color(color)
	a.Created = nanoToTime(created)
	a.Updated = nanoToTime(updated)
	if a.Kind == AnnotHighlight {
		if err := json.Unmarshal([]byte(rects), &a.Rects); err != nil {
			return Annotation{}, err
		}
	}
	return a, nil
}

// ExportMarkdown writes the annotations of one book as Markdown, for note apps
// like Obsidian.
func ExportMarkdown(w io.Writer, title, author string, chapters []ExportChapter, anns []Annotation) error {
	return ExportMarkdownPages(w, title, author, chapters, anns, nil)
}

// ExportMarkdownPages is ExportMarkdown citing pages by the number the
// book prints on them (pageName(0-based page)); nil cites page+1.
func ExportMarkdownPages(w io.Writer, title, author string, chapters []ExportChapter, anns []Annotation, pageName func(int) string) error {
	if pageName == nil {
		pageName = func(p int) string { return strconv.Itoa(p + 1) }
	}
	var highlights, bookmarks []Annotation
	for _, a := range anns {
		if a.Kind == AnnotBookmark {
			bookmarks = append(bookmarks, a)
		} else {
			highlights = append(highlights, a)
		}
	}
	sort.SliceStable(highlights, func(i, j int) bool {
		if highlights[i].Page != highlights[j].Page {
			return highlights[i].Page < highlights[j].Page
		}
		if highlights[i].Start != highlights[j].Start {
			return highlights[i].Start < highlights[j].Start
		}
		return highlights[i].ID < highlights[j].ID
	})
	sort.SliceStable(bookmarks, func(i, j int) bool {
		if bookmarks[i].Page != bookmarks[j].Page {
			return bookmarks[i].Page < bookmarks[j].Page
		}
		return bookmarks[i].ID < bookmarks[j].ID
	})

	// Outlines are not always in page order (an index or appendix listed
	// first, front matter last); placing highlights needs page order.
	chapters = append([]ExportChapter(nil), chapters...)
	sort.SliceStable(chapters, func(i, j int) bool { return chapters[i].Page < chapters[j].Page })
	for i := range chapters {
		chapters[i].Title = oneLine(chapters[i].Title) // PDF titles can hold line breaks
	}

	var blocks []string
	header := "# " + oneLine(title)
	if author = oneLine(author); author != "" {
		header += "\n*" + escapeInline(author) + "*"
	}
	blocks = append(blocks, header)

	// Assign each highlight to the last Depth-0 chapter whose page precedes it
	// (section), and the last Depth-1 chapter within that section (subsection);
	// deeper chapters fold into their Depth-1 parent and leave the subsection
	// unchanged.
	type placed struct {
		ann     Annotation
		section int
		sub     int
	}
	var placements []placed
	for _, h := range highlights {
		section, sub := -1, -1
		for i := range chapters {
			if chapters[i].Page > h.Page {
				continue
			}
			switch {
			case chapters[i].Depth == 0:
				section, sub = i, -1
			case chapters[i].Depth == 1:
				sub = i
			}
		}
		placements = append(placements, placed{h, section, sub})
	}

	type sectionGroup struct {
		direct []Annotation
		subs   map[int][]Annotation
	}
	groups := map[int]*sectionGroup{}
	var top []Annotation
	for _, p := range placements {
		if p.section == -1 {
			top = append(top, p.ann)
			continue
		}
		g := groups[p.section]
		if g == nil {
			g = &sectionGroup{subs: map[int][]Annotation{}}
			groups[p.section] = g
		}
		if p.sub == -1 {
			g.direct = append(g.direct, p.ann)
		} else {
			g.subs[p.sub] = append(g.subs[p.sub], p.ann)
		}
	}

	emit := func(a Annotation) {
		blocks = append(blocks, quoteBlock(a, pageName(a.Page)))
		if note := strings.TrimRight(a.Note, " \t\r\n"); note != "" {
			// Notes keep their Markdown (lists, emphasis), but a line
			// starting with # would become a heading and break the outline.
			lines := strings.Split(note, "\n")
			for i, l := range lines {
				if strings.HasPrefix(strings.TrimLeft(l, " "), "#") {
					lines[i] = "\\" + strings.TrimLeft(l, " ")
				}
			}
			blocks = append(blocks, strings.Join(lines, "\n"))
		}
	}

	for _, a := range top {
		emit(a)
	}
	for i := range chapters {
		if chapters[i].Depth != 0 {
			continue
		}
		g := groups[i]
		if g == nil {
			continue
		}
		blocks = append(blocks, "## "+chapters[i].Title)
		for _, a := range g.direct {
			emit(a)
		}
		for j := i + 1; j < len(chapters); j++ {
			if chapters[j].Depth == 0 {
				break
			}
			if chapters[j].Depth != 1 {
				continue
			}
			sub := g.subs[j]
			if len(sub) == 0 {
				continue
			}
			blocks = append(blocks, "### "+chapters[j].Title)
			for _, a := range sub {
				emit(a)
			}
		}
	}

	if len(bookmarks) > 0 {
		blocks = append(blocks, "## Bookmarks")
		lines := make([]string, 0, len(bookmarks))
		for _, b := range bookmarks {
			line := "- p. " + pageName(b.Page)
			if b.Text != "" {
				line += " — " + b.Text
			}
			lines = append(lines, line)
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}

	_, err := io.WriteString(w, strings.Join(blocks, "\n\n")+"\n")
	return err
}

// quoteBlock renders a highlight's quoted text and page/color line.
func quoteBlock(a Annotation, page string) string {
	var lines []string
	for _, line := range strings.Split(a.Text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			continue
		}
		lines = append(lines, "> "+escapeQuoteLine(line))
	}
	lines = append(lines, fmt.Sprintf("> — p. %s · %s", page, a.Color.String()))
	return strings.Join(lines, "\n")
}

// escapeQuoteLine backslash-escapes Markdown-significant characters at the
// start of a quoted line so the text cannot turn into a heading, list item,
// code fence, table, setext underline or HTML.
func escapeQuoteLine(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '#', '>', '-', '+', '*', '`', '~', '=', '<', '|', '_':
		return "\\" + s
	}
	// "12. Twelve" and "1) first" would be ordered lists: escape the
	// delimiter ("12\. Twelve"); a backslash before a digit is not an
	// escape in CommonMark and would show.
	i := 0
	for i < len(s) && i < 9 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i < len(s) && (s[i] == '.' || s[i] == ')') {
		return s[:i] + "\\" + s[i:]
	}
	return s
}

// oneLine collapses runs of whitespace, line breaks included, to one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// escapeInline escapes the characters that would end or start emphasis.
func escapeInline(s string) string {
	return strings.NewReplacer("*", "\\*", "_", "\\_").Replace(s)
}
