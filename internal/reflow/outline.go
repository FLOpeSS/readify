package reflow

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chapter is one entry of a generated table of contents.
type Chapter struct {
	Title string
	Page  int // 0-based page where the heading is
	Depth int // 0 = top level
}

type outlineHeading struct {
	title string
	page  int
}

// Outline builds a table of contents from the Heading blocks.
func Outline(blocks []Block) []Chapter {
	var headings []outlineHeading
	pageSets := make(map[string]map[int]struct{})

	for _, b := range blocks {
		if b.Kind != Heading || len(b.Spans) == 0 {
			continue
		}
		title := cleanTitle(b.Text)
		if title == "" || !hasLetter(title) {
			continue
		}
		// A line ending in ":" introduces something (a quote, a list); it
		// is not a chapter title.
		if utf8.RuneCountInString(title) > 120 || hasLeaders(title) || strings.HasSuffix(title, ":") {
			continue
		}

		page := b.Spans[0].Page
		headings = append(headings, outlineHeading{title: title, page: page})
		if pageSets[title] == nil {
			pageSets[title] = make(map[int]struct{})
		}
		pageSets[title][page] = struct{}{}
	}

	var kept []outlineHeading
	for _, h := range headings {
		if len(pageSets[h.title]) >= 3 {
			continue
		}
		kept = append(kept, h)
	}

	var chapters []Chapter
	for _, h := range kept {
		if n := len(chapters); n > 0 && chapters[n-1].Page == h.page {
			chapters[n-1].Title += " — " + h.title
			continue
		}
		chapters = append(chapters, Chapter{Title: h.title, Page: h.page})
	}

	if len(chapters) < 2 {
		return nil
	}

	for i := range chapters {
		chapters[i].Depth = headingDepth(chapters[i].Title)
	}
	return chapters
}

// hasLeaders reports dot leaders ("Title ....... 12", "quote......."):
// such lines are printed contents entries or pull-quotes, not headings.
func hasLeaders(s string) bool {
	run := 0
	for _, r := range s {
		switch r {
		case '.':
			run++
		case '…':
			run += 3
		default:
			run = 0
		}
		if run >= 4 {
			return true
		}
	}
	return false
}

func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || !isAllCaps(s) {
		return s
	}

	words := strings.Fields(s)
	first := true
	for i, w := range words {
		words[i] = titleWord(w, first)
		if hasLetter(w) {
			first = false
		}
	}
	return strings.Join(words, " ")
}

func isAllCaps(s string) bool {
	letters := 0
	for _, r := range s {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if !unicode.IsUpper(r) {
			return false
		}
	}
	return letters > 3
}

func titleWord(w string, first bool) string {
	if isRomanWord(w) {
		return w
	}
	core := strings.ToLower(lettersOf(w))
	if !first && isParticle(core) {
		return mapLetters(w, unicode.ToLower)
	}
	return capitalizeWord(w)
}

func capitalizeWord(w string) string {
	seen := false
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) {
			return r
		}
		if !seen {
			seen = true
			return unicode.ToUpper(r)
		}
		return unicode.ToLower(r)
	}, w)
}

func mapLetters(w string, f func(rune) rune) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return f(r)
		}
		return r
	}, w)
}

func lettersOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isRomanWord(w string) bool {
	letters := lettersOf(w)
	if letters == "" {
		return false
	}
	for _, r := range letters {
		if !strings.ContainsRune("IVXLCDM", r) {
			return false
		}
	}
	return true
}

func isParticle(s string) bool {
	switch s {
	case "de", "da", "do", "das", "dos", "e", "o", "a", "os", "as",
		"em", "no", "na", "of", "the", "and", "in", "on", "to":
		return true
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func headingDepth(title string) int {
	i := 0
	for i < len(title) && title[i] >= '0' && title[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0
	}

	dots := 0
	for i < len(title) && title[i] == '.' {
		if i+1 >= len(title) || title[i+1] < '0' || title[i+1] > '9' {
			break
		}
		dots++
		i += 2
		for i < len(title) && title[i] >= '0' && title[i] <= '9' {
			i++
		}
	}
	return dots
}
