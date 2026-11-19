// Package dict looks up word definitions in local StarDict dictionaries and
// online Wiktionary, with simple handling of inflected forms.
package dict

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Entry is one meaning group of a word in one dictionary.
type Entry struct {
	Word         string
	Source       string
	PartOfSpeech string
	Definitions  []string
	Language     string // language name, e.g. "Portuguese"; "" when the dictionary doesn't say
	LangCode     string // ISO 639-1 code, e.g. "pt"; "" when unknown
}

// Dictionary looks words up. Implementations must be safe for concurrent use.
type Dictionary interface {
	Name() string
	Online() bool
	Lookup(ctx context.Context, word, lang string) ([]Entry, error)
}

var portugueseEnclitics = map[string]bool{
	"me": true, "te": true, "se": true, "nos": true, "vos": true,
	"o": true, "a": true, "os": true, "as": true,
	"lhe": true, "lhes": true,
	"lo": true, "la": true, "los": true, "las": true,
	"no": true, "na": true, "nas": true,
	"mo": true, "ma": true, "mos": true, "mas": true,
	"to": true, "ta": true, "tos": true, "tas": true,
	"lho": true, "lha": true, "lhos": true, "lhas": true,
}

// Candidates returns the spellings to try for a word clicked in a book, best
// first, without duplicates.
func Candidates(word, lang string) []string {
	word = strings.TrimFunc(word, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSpace(r)
	})
	if word == "" {
		return nil
	}

	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	add(word)
	add(strings.ToLower(word))

	if isPortuguese(lang) {
		for _, c := range append([]string(nil), out...) {
			for {
				base, ok := stripEnclitic(c)
				if !ok {
					break
				}
				add(base)
				c = base
			}
		}
	}

	for _, c := range append([]string(nil), out...) {
		r := []rune(c)
		if len(r) > 3 && r[len(r)-1] == 's' {
			add(string(r[:len(r)-1]))
		}
	}

	return out
}

func isPortuguese(lang string) bool {
	lang = strings.ToLower(lang)
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	return lang == "pt"
}

func stripEnclitic(word string) (string, bool) {
	i := strings.LastIndex(word, "-")
	if i <= 0 || i == len(word)-1 {
		return "", false
	}
	if !portugueseEnclitics[strings.ToLower(word[i+1:])] {
		return "", false
	}
	return word[:i], true
}

// StarDictDirs lists the standard StarDict dictionary locations.
func StarDictDirs() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "stardict", "dic"))
	} else if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "stardict", "dic"))
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".stardict", "dic"))
	}
	dirs = append(dirs, "/usr/share/stardict/dic")

	seen := make(map[string]bool)
	out := dirs[:0]
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, dir)
	}
	return out
}

// Lookup tries offline dictionaries before online ones and returns the first
// dictionary and candidate spelling that produce any entries.
func Lookup(ctx context.Context, dicts []Dictionary, word, lang string) (entries []Entry, source string, err error) {
	candidates := Candidates(word, lang)
	if len(candidates) == 0 {
		return nil, "", nil
	}

	// Results are cached per (dictionary, spelling) so the second pass
	// doesn't repeat network requests.
	type key struct {
		d    int
		word string
	}
	cache := map[key][]Entry{}
	var lastErr error
	// Pass 1 accepts only entries in the book's language (or entries whose
	// language is unknown, as in most StarDict files), trying every
	// spelling; pass 2 accepts any language. So "palavras" finds the
	// Portuguese "palavra" before an unrelated foreign "palavras".
	for pass := 0; pass < 2; pass++ {
		for _, online := range []bool{false, true} {
			for di, d := range dicts {
				if d == nil || d.Online() != online {
					continue
				}
				for _, candidate := range candidates {
					if e := ctx.Err(); e != nil {
						return nil, "", e
					}
					found, ok := cache[key{di, candidate}]
					if !ok {
						var lookupErr error
						found, lookupErr = d.Lookup(ctx, candidate, lang)
						if lookupErr != nil {
							lastErr = lookupErr
						}
						cache[key{di, candidate}] = found
					}
					if pass == 0 && isLangCode(lang) {
						found = inLanguage(found, lang)
					}
					if len(found) > 0 {
						return found, d.Name(), nil
					}
				}
			}
		}
		if !isLangCode(lang) {
			break // no language to prefer: pass 2 would repeat pass 1
		}
	}
	return nil, "", lastErr
}

// inLanguage keeps entries in lang or of unknown language.
func inLanguage(es []Entry, lang string) []Entry {
	base := baseLang(lang)
	var out []Entry
	for _, e := range es {
		if e.LangCode == "" || strings.EqualFold(e.LangCode, base) {
			out = append(out, e)
		}
	}
	return out
}

func baseLang(lang string) string {
	lang = strings.ToLower(lang)
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	return lang
}

func isLangCode(lang string) bool { return baseLang(lang) != "" }
