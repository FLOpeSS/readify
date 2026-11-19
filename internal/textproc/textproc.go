package textproc

import (
	"strings"
	"unicode"
)

type Sentence struct{ Start, End int }

const (
	softHyphen = '\u0002'
	nullRune   = '\u0000'
	maxRunes   = 400
)

var abbreviations = map[string]bool{
	"Sr": true, "Sra": true, "Srta": true, "Dr": true, "Dra": true,
	"D": true, "Prof": true, "Profa": true, "Exmo": true, "Ilmo": true,
	"V": true, "Exa": true, "pág": true, "p": true, "pp": true,
	"cap": true, "vol": true, "ed": true, "etc": true, "nº": true,
	"Mr": true, "Mrs": true, "Ms": true, "St": true, "vs": true,
	"Jr": true, "Inc": true, "Ltd": true, "No": true, "Fig": true,
	"fig": true, "Eq": true, "e.g": true, "i.e": true,
}

func Sentences(text []rune) []Sentence {
	return splitLongSentences(text, scanSentences(text))
}

func scanSentences(text []rune) []Sentence {
	n := len(text)
	out := make([]Sentence, 0)
	i := 0
	for {
		i = skipSpace(text, i)
		if i >= n {
			break
		}
		start := i
		end := -1
		j := i
		for j < n {
			r := text[j]
			if r == softHyphen {
				j++
				for j < n && (text[j] == '\r' || text[j] == '\n') {
					j++
				}
				continue
			}
			if r == '\n' {
				k := j + 1
				for k < n && (text[k] == ' ' || text[k] == '\t' || text[k] == '\r') {
					k++
				}
				if k < n && (text[k] == '\u2014' || text[k] == '\u2013') {
					end = j
					break
				}
				j++
				continue
			}
			if isTerminal(r) {
				k := j
				for k < n && isTerminal(text[k]) {
					k++
				}
				for k < n && isCloser(text[k]) {
					k++
				}
				if endsSentence(text, j, k) {
					end = k
					break
				}
				j = k
				continue
			}
			j++
		}
		if end < 0 {
			end = n
		}
		end = trimRightSpace(text, start, end)
		if end > start && containsLetter(text, start, end) {
			out = append(out, Sentence{Start: start, End: end})
		}
		if end > start {
			i = end
		} else {
			i = start + 1
		}
	}
	return out
}

func splitLongSentences(text []rune, sents []Sentence) []Sentence {
	out := make([]Sentence, 0, len(sents))
	for _, s := range sents {
		start, end := s.Start, s.End
		for end-start > maxRunes {
			cut := -1
			limit := start + maxRunes
			for k := limit - 1; k >= start; k-- {
				r := text[k]
				if r == '\n' || r == ';' || r == ',' {
					cut = k
					break
				}
			}
			if cut < 0 {
				break
			}
			pieceEnd := cut
			if text[cut] == ';' || text[cut] == ',' {
				pieceEnd = cut + 1
			}
			pieceEnd = trimRightSpace(text, start, pieceEnd)
			if pieceEnd > start && containsLetter(text, start, pieceEnd) {
				out = append(out, Sentence{Start: start, End: pieceEnd})
			}
			start = skipSpace(text, cut+1)
			if start >= end {
				start = end
				break
			}
		}
		if start < end {
			end = trimRightSpace(text, start, end)
			if end > start && containsLetter(text, start, end) {
				out = append(out, Sentence{Start: start, End: end})
			}
		}
	}
	return out
}

func cleanRunes(text []rune, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	if start >= end {
		return ""
	}
	var b strings.Builder
	pendingSpace := false
	wrote := false
	for i := start; i < end; {
		r := text[i]
		if r == nullRune {
			i++
			continue
		}
		if r == softHyphen {
			i++
			for i < end && (text[i] == '\r' || text[i] == '\n') {
				i++
			}
			continue
		}
		if unicode.IsSpace(r) {
			pendingSpace = true
			i++
			continue
		}
		if pendingSpace && wrote {
			b.WriteRune(' ')
		}
		pendingSpace = false
		b.WriteRune(r)
		wrote = true
		i++
	}
	return b.String()
}

func Clean(text []rune, start, end int) string {
	return cleanRunes(text, start, end)
}

func endsSentence(text []rune, dotIdx, after int) bool {
	if text[dotIdx] == '.' && isDotException(text, dotIdx) {
		return false
	}
	n := len(text)
	k := after
	for k < n && (unicode.IsSpace(text[k]) || text[k] == nullRune) {
		k++
	}
	if k >= n {
		return true
	}
	r := text[k]
	return unicode.IsUpper(r) || unicode.IsDigit(r) || isOpening(r) || isDash(r)
}

func isDotException(text []rune, dot int) bool {
	if dot > 0 && dot+1 < len(text) && unicode.IsDigit(text[dot-1]) && unicode.IsDigit(text[dot+1]) {
		return true
	}
	word := wordBefore(text, dot)
	if word == "" {
		return false
	}
	if abbreviations[word] {
		return true
	}
	// Initials ("J. R. R. Tolkien") are single uppercase letters; lowercase
	// one-letter words such as Portuguese "é" or "a" can end a sentence.
	runes := []rune(word)
	return len(runes) == 1 && unicode.IsUpper(runes[0])
}

func wordBefore(text []rune, idx int) string {
	j := idx - 1
	for j >= 0 {
		r := text[j]
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' {
			j--
			continue
		}
		break
	}
	if j+1 >= idx {
		return ""
	}
	return string(text[j+1 : idx])
}

func isTerminal(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '\u2026'
}

func isCloser(r rune) bool {
	switch r {
	case '\u00bb', '\u201d', '"', '\u2019', '\'', ')', ']':
		return true
	}
	return false
}

func isOpening(r rune) bool {
	switch r {
	case '\u00ab', '\u201c', '"', '\'':
		return true
	}
	return false
}

func isDash(r rune) bool {
	return r == '\u2014' || r == '\u2013' || r == '-'
}

func skipSpace(text []rune, i int) int {
	for i < len(text) {
		r := text[i]
		if unicode.IsSpace(r) || r == nullRune {
			i++
			continue
		}
		if r == softHyphen {
			i++
			for i < len(text) && (text[i] == '\r' || text[i] == '\n') {
				i++
			}
			continue
		}
		break
	}
	return i
}

func trimRightSpace(text []rune, start, end int) int {
	for end > start && (unicode.IsSpace(text[end-1]) || text[end-1] == nullRune) {
		end--
	}
	return end
}

func containsLetter(text []rune, start, end int) bool {
	for i := start; i < end; i++ {
		if unicode.IsLetter(text[i]) {
			return true
		}
	}
	return false
}

type language struct {
	name  string
	words map[string]bool
}

func makeLanguage(name string, words string) language {
	m := make(map[string]bool)
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return language{name: name, words: m}
}

var languages = []language{
	makeLanguage("pt", "não que de uma um os as do da dos das em no na com para se é você ao mas foi isso"),
	makeLanguage("es", "el los las que de una un del en con para por es pero se al lo como"),
	makeLanguage("en", "the and of to a in is that it was for with as his he"),
	makeLanguage("fr", "le la les de des et un une est que pas je il dans pour"),
	makeLanguage("de", "der die das und ist nicht ein eine zu den mit sich auf für"),
	makeLanguage("it", "il lo la gli le di che è e un una non per con del della"),
}

func DetectLanguage(sample string) string {
	words := tokenizeWords(sample)
	if len(words) < 20 {
		return ""
	}
	counts := make([]int, len(languages))
	for _, w := range words {
		lower := strings.ToLower(w)
		for i := range languages {
			if languages[i].words[lower] {
				counts[i]++
			}
		}
	}
	best := 0
	for i := range counts {
		if counts[i] > counts[best] {
			best = i
		}
	}
	if counts[best] == 0 {
		return ""
	}
	second := 0
	for i := range counts {
		if i != best && counts[i] > second {
			second = counts[i]
		}
	}
	if float64(counts[best]) >= 1.5*float64(second) {
		return languages[best].name
	}
	return ""
}

func tokenizeWords(sample string) []string {
	words := make([]string, 0)
	var current []rune
	for _, r := range sample {
		if unicode.IsLetter(r) {
			current = append(current, r)
			continue
		}
		if len(current) > 0 {
			words = append(words, string(current))
			current = current[:0]
		}
	}
	if len(current) > 0 {
		words = append(words, string(current))
	}
	return words
}

func VoiceFor(lang string) string {
	switch strings.ToLower(lang) {
	case "pt", "pt-br", "pt_br":
		return "pt-br"
	case "pt-pt":
		return "pt"
	case "en", "en-us":
		return "en-us"
	case "en-gb":
		return "en-gb"
	case "es":
		return "es"
	case "fr":
		return "fr"
	case "de":
		return "de"
	case "it":
		return "it"
	default:
		return "en-us"
	}
}
