// Package hyphen finds where a word may be broken across lines, with
// Frank Liang's algorithm (the one TeX uses) and the TeX hyph-utf8
// patterns for the languages readify detects.
package hyphen

import (
	"bufio"
	"bytes"
	"embed"
	"strings"
	"sync"
	"unicode"
)

//go:embed patterns/*.txt
var files embed.FS

// file names the pattern set for each language code the reader detects.
var file = map[string]string{
	"pt": "hyph-pt",
	"en": "hyph-en-us",
	"es": "hyph-es",
	"fr": "hyph-fr",
	"it": "hyph-it",
	"de": "hyph-de-1996",
}

// Hyphenator holds one language's patterns.
type Hyphenator struct {
	pats   map[string][]uint8 // letters → the digit before each letter, and after the last
	maxLen int                // longest pattern, in runes
	exc    map[string][]int   // whole words with their break points
	// At least Left runes stay before a break and Right after it. The
	// patterns' own minimums are 2 and 2 or 3; 3 after a break everywhere
	// keeps a line from starting with a two-letter scrap.
	Left, Right int
}

var (
	mu     sync.Mutex
	loaded = map[string]*Hyphenator{}
)

// For returns the hyphenator for a language code ("pt", "en", …), or nil
// when there are no patterns for it.
func For(lang string) *Hyphenator {
	name, ok := file[lang]
	if !ok {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if h, ok := loaded[lang]; ok {
		return h
	}
	pat, err := files.ReadFile("patterns/" + name + ".pat.txt")
	if err != nil {
		loaded[lang] = nil
		return nil
	}
	hyp, _ := files.ReadFile("patterns/" + name + ".hyp.txt") // optional
	h := Parse(pat, hyp)
	loaded[lang] = h
	return h
}

// Parse builds a hyphenator from patterns ("1ba", ".ab3c") and exceptions
// ("ta-ble"), one per line or separated by spaces.
func Parse(patterns, exceptions []byte) *Hyphenator {
	h := &Hyphenator{pats: map[string][]uint8{}, exc: map[string][]int{}, Left: 2, Right: 3}
	sc := bufio.NewScanner(bytes.NewReader(patterns))
	sc.Split(bufio.ScanWords)
	for sc.Scan() {
		var letters []rune
		digits := []uint8{0}
		for _, r := range sc.Text() {
			if r >= '0' && r <= '9' {
				digits[len(digits)-1] = uint8(r - '0')
				continue
			}
			letters = append(letters, r)
			digits = append(digits, 0)
		}
		if len(letters) == 0 {
			continue
		}
		h.pats[string(letters)] = digits
		h.maxLen = max(h.maxLen, len(letters))
	}
	sc = bufio.NewScanner(bytes.NewReader(exceptions))
	sc.Split(bufio.ScanWords)
	for sc.Scan() {
		var word []rune
		var at []int
		for _, r := range sc.Text() {
			if r == '-' {
				at = append(at, len(word))
				continue
			}
			word = append(word, r)
		}
		h.exc[string(word)] = at
	}
	return h
}

// Points returns where word may be broken: k means between word[k-1] and
// word[k]. word should be letters only.
func (h *Hyphenator) Points(word []rune) []int {
	n := len(word)
	if h == nil || n < h.Left+h.Right {
		return nil
	}
	lower := []rune(strings.ToLower(string(word)))
	if len(lower) != n {
		return nil // a case mapping that changes the length: leave it whole
	}
	var out []int
	keep := func(k int) {
		if k >= h.Left && n-k >= h.Right {
			out = append(out, k)
		}
	}
	if at, ok := h.exc[string(lower)]; ok {
		for _, k := range at {
			keep(k)
		}
		return out
	}
	w := make([]rune, 0, n+2)
	w = append(append(append(w, '.'), lower...), '.')
	// levels[i] is the value before w[i]; break before word[k] = w[k+1].
	levels := make([]uint8, len(w)+1)
	for i := range w {
		for j := i + 1; j <= len(w) && j-i <= h.maxLen; j++ {
			d, ok := h.pats[string(w[i:j])]
			if !ok {
				continue
			}
			for k, v := range d {
				if v > levels[i+k] {
					levels[i+k] = v
				}
			}
		}
	}
	for k := 1; k < n; k++ {
		if levels[k+1]%2 == 1 {
			keep(k)
		}
	}
	return out
}

// IsWordRune reports whether r belongs inside a hyphenatable word: a
// letter, or a combining mark on one.
func IsWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.Is(unicode.Mn, r)
}
