package dict

import (
	"html"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var xdxfHeadword = regexp.MustCompile(`(?is)<k\b[^>]*>.*?</k\s*>`)

func foldKey(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func splitDefinitions(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = trimNumberPrefix(strings.TrimSpace(line))
		line = collapseSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
		if len(out) == 8 {
			break
		}
	}
	return out
}

func trimNumberPrefix(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(s) {
		return s
	}
	if s[i] != '.' && s[i] != ')' {
		return s
	}
	if s[i] == '.' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
		return s
	}
	j := i + 1
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	return s[j:]
}

func splitMarkup(s string) []string {
	return splitDefinitions(stripMarkup(s))
}

func splitXDXF(s string) []string {
	s = xdxfHeadword.ReplaceAllString(s, "")
	return splitDefinitions(stripMarkup(s))
}

func stripMarkup(s string) string {
	var b strings.Builder
	b.Grow(len(s))

	for i := 0; i < len(s); {
		if s[i] != '<' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "<!--") {
			if j := strings.Index(s[i+4:], "-->"); j >= 0 {
				i += 4 + j + 3
				continue
			}
			break
		}
		if i+1 >= len(s) || !isTagStart(s[i+1]) {
			b.WriteByte('<')
			i++
			continue
		}

		j := i + 1
		var quote byte
		for j < len(s) {
			c := s[j]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
			} else if c == '"' || c == '\'' {
				quote = c
			} else if c == '>' {
				break
			}
			j++
		}
		if j >= len(s) {
			break
		}

		name := tagName(s[i+1 : j])
		if name == "br" || isBlockTag(name) {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
		i = j + 1
	}

	return html.UnescapeString(b.String())
}

func isTagStart(c byte) bool {
	return c == '/' || c == '!' || c == '?' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func tagName(tag string) string {
	t := strings.TrimSpace(tag)
	if strings.HasPrefix(t, "/") {
		t = strings.TrimSpace(t[1:])
	}
	if i := strings.IndexAny(t, " \t\r\n/"); i >= 0 {
		t = t[:i]
	}
	return strings.ToLower(t)
}

func isBlockTag(name string) bool {
	switch name {
	case "p", "div", "li", "tr", "hr", "ul", "ol", "table",
		"tbody", "thead", "tfoot", "section", "article", "blockquote",
		"pre", "dd", "dt", "h1", "h2", "h3", "h4", "h5", "h6",
		"def", "k", "ex":
		return true
	}
	return false
}
