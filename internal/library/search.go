package library

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// hyphenBreakRe matches a word hyphenated across a line break: a letter,
// '-', optional spaces, a newline, optional spaces, then another letter.
var hyphenBreakRe = regexp.MustCompile(`(\p{L})-[ \t]*(?:\r\n|\r|\n)[ \t]*(\p{L})`)

// softBreakRe matches a word split by PDFium's line-break marker U+0002 or a
// soft hyphen U+00AD: a letter, the marker, optional spaces/line break, then
// another letter. PDFium removes the line break at a line-end hyphen and
// emits U+0002 in its place, so "entra\x02nhas" (or "entra\x02\r\nnhas") is a
// single hyphenated word that must be rejoined.
var softBreakRe = regexp.MustCompile(`(\p{L})[\x02\x{00ad}][ \t\r\n]*(\p{L})`)

// repeatedHyphenRe matches a compound broken at its own hyphen, which
// Portuguese repeats on the next line ("peço-\n-lhe"): one hyphen is kept.
var repeatedHyphenRe = regexp.MustCompile(`(\p{L})-[ \t]*(?:\r\n|\r|\n)[ \t]*-(\p{L})`)

// midHyphenRe matches a hyphenated word whose line break became a space
// when the PDF was made ("galgá- lo", "trepava- lhe"): a word, '-', spaces,
// a lowercase letter. Such hyphens are real (pronouns, compounds), so the
// hyphen is kept. One-letter words ("puer, i- menino") and a capital after
// ("I- Que") are lists and headings, not broken words.
var midHyphenRe = regexp.MustCompile(`(\p{L}\p{L})-[ \t]+(\p{Ll})`)

// normalizePageText prepares extracted page text for full-text indexing:
//   - join words hyphenated across line breaks (including U+0002 / U+00AD breaks)
//   - close up real hyphens split by a line break or a space ("galgá- lo")
//   - strip control characters and stray U+0002 / U+00AD markers
//   - collapse all whitespace runs (incl. \r, \n, \t, NBSP) into single spaces, trim
func normalizePageText(s string) string {
	s = repeatedHyphenRe.ReplaceAllString(s, "$1-$2")
	s = hyphenBreakRe.ReplaceAllString(s, "$1$2")
	s = softBreakRe.ReplaceAllString(s, "$1$2")
	s = midHyphenRe.ReplaceAllString(s, "$1-$2")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == 0x02 || r == 0x00ad:
			return -1 // stray line-break marker / soft hyphen: drop, don't split the word
		case r < 0x20 || (r >= 0x7f && r <= 0x9f):
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// foldForFilter lowercases and strips diacritics, for accent- and
// case-insensitive substring filtering of titles, authors and file names.
func foldForFilter(s string) string {
	s = strings.ToLower(s)
	s = norm.NFD.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// splitWords extracts maximal runs of letters and digits from s.
func splitWords(s string) []string {
	var ws []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			ws = append(ws, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return ws
}

// buildFTSQuery turns free-form user input into a safe FTS5 MATCH expression,
// or returns "" when there is nothing searchable. Every term is double-quoted
// so FTS5 operators and punctuation are inert, words are ANDed, the last word
// is a prefix match, and text inside double quotes becomes an exact phrase.
// An unbalanced trailing quote is treated as plain words.
func buildFTSQuery(q string) string {
	parts := strings.Split(q, `"`)
	type term struct {
		words  []string
		phrase bool
		joined bool // a hyphenated word: its parts, or written as one
	}
	var terms []term
	unterminated := len(parts)%2 == 0 // odd number of quotes
	for i, part := range parts {
		ws := splitWords(part)
		if len(ws) == 0 {
			continue
		}
		if i%2 == 0 {
			// unquoted text: each word is its own term
			for _, f := range strings.Fields(part) {
				if hw := hyphenWords(f); hw != nil {
					terms = append(terms, term{words: hw, joined: true})
					continue
				}
				for _, w := range splitWords(f) {
					terms = append(terms, term{words: []string{w}})
				}
			}
			continue
		}
		// quoted text: a phrase, unless the final quote is unterminated
		if unterminated && i == len(parts)-1 {
			for _, w := range ws {
				terms = append(terms, term{words: []string{w}})
			}
			continue
		}
		terms = append(terms, term{words: ws, phrase: true})
	}
	if len(terms) == 0 {
		return ""
	}

	var b strings.Builder
	for i, t := range terms {
		if i > 0 {
			b.WriteByte(' ')
		}
		last := i == len(terms)-1
		if t.joined {
			// "galgá-lo" is indexed as two words, or as one when a line
			// break split it at the hyphen ("via-\nme" reads "viame")
			b.WriteByte('(')
			writePhrase(&b, t.words, " ", last)
			b.WriteString(" OR ")
			writePhrase(&b, t.words, "", last)
			b.WriteByte(')')
			continue
		}
		writePhrase(&b, t.words, " ", last)
	}
	return b.String()
}

// writePhrase writes words as one quoted FTS5 phrase, a prefix match when
// prefix is set.
func writePhrase(b *strings.Builder, words []string, sep string, prefix bool) {
	b.WriteByte('"')
	b.WriteString(strings.Join(words, sep))
	b.WriteByte('"')
	if prefix {
		b.WriteByte('*')
	}
}

// hyphenWords returns the parts of a hyphenated word ("galgá-lo,"), or nil
// when f is not one.
func hyphenWords(f string) []string {
	f = strings.TrimFunc(f, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	parts := strings.FieldsFunc(f, func(r rune) bool { return r == '-' || r == '‐' })
	if len(parts) < 2 {
		return nil
	}
	for _, p := range parts {
		if ws := splitWords(p); len(ws) != 1 || ws[0] != p {
			return nil
		}
	}
	return parts
}

// snippetMarkers are control characters that cannot appear in indexed text
// (normalizePageText strips them), used to delimit matches returned by the
// FTS5 snippet() function.
const (
	snippetStart = "\x01"
	snippetEnd   = "\x02"
)

const snippetTokens = 20

// processSnippet strips the snippet markers and returns the plain excerpt
// plus the byte ranges of the matched terms in that excerpt.
func processSnippet(raw string) (string, [][2]int) {
	var out []byte
	var ranges [][2]int
	start := -1
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case 0x01:
			start = len(out)
		case 0x02:
			if start >= 0 {
				ranges = append(ranges, [2]int{start, len(out)})
				start = -1
			}
		default:
			out = append(out, raw[i])
		}
	}
	s := string(out)
	trimmed := strings.TrimSpace(s)
	lead := len(s) - len(strings.TrimLeft(s, " \t\r\n"))
	for i := range ranges {
		ranges[i][0] -= lead
		ranges[i][1] -= lead
		if ranges[i][0] < 0 {
			ranges[i][0] = 0
		}
		if ranges[i][1] > len(trimmed) {
			ranges[i][1] = len(trimmed)
		}
		if ranges[i][1] < ranges[i][0] {
			ranges[i][1] = ranges[i][0]
		}
	}
	return trimmed, ranges
}

// Search searches the text of all indexed books, best matches first (bm25),
// at most limit hits.
func (db *DB) Search(query string, limit int) ([]Hit, error) {
	if limit <= 0 {
		return nil, nil
	}
	fts := buildFTSQuery(strings.TrimSpace(query))
	if fts == "" {
		return nil, nil
	}

	rows, err := db.db.Query(`
		SELECT books.id, books.path, books.title, book_text.page,
		       snippet(book_text, 2, ?, ?, ?, ?) AS snip
		FROM book_text
		JOIN books ON books.id = book_text.book_id
		WHERE books.indexed_at != 0 AND book_text MATCH ?
		ORDER BY bm25(book_text)
		LIMIT ?`,
		snippetStart, snippetEnd, "", snippetTokens, fts, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanHits(rows)
}

// SearchBook is Search restricted to one book, ordered by page ascending.
func (db *DB) SearchBook(id int64, query string, limit int) ([]Hit, error) {
	if limit <= 0 {
		return nil, nil
	}
	fts := buildFTSQuery(strings.TrimSpace(query))
	if fts == "" {
		return nil, nil
	}

	lo, hi := bookRowRange(id)
	rows, err := db.db.Query(`
		SELECT books.id, books.path, books.title, book_text.page,
		       snippet(book_text, 2, ?, ?, ?, ?) AS snip
		FROM book_text
		JOIN books ON books.id = book_text.book_id
		WHERE books.id = ? AND books.indexed_at != 0 AND book_text MATCH ?
		  AND book_text.rowid BETWEEN ? AND ?
		ORDER BY book_text.page ASC
		LIMIT ?`,
		snippetStart, snippetEnd, "", snippetTokens, id, fts, lo, hi, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanHits(rows)
}

type hitScanner interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func scanHits(rows hitScanner) ([]Hit, error) {
	var hits []Hit
	for rows.Next() {
		var h Hit
		var snip string
		if err := rows.Scan(&h.BookID, &h.Path, &h.Title, &h.Page, &snip); err != nil {
			return nil, err
		}
		h.Snippet, h.Ranges = processSnippet(snip)
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if hits == nil {
		hits = []Hit{}
	}
	return hits, nil
}
