package dict

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const wiktionaryDefaultURL = "https://en.wiktionary.org"

var wiktionaryClient = &http.Client{Timeout: 6 * time.Second}

// Wiktionary looks words up through the Wikimedia REST API.
type Wiktionary struct {
	BaseURL string
	Client  *http.Client
}

func (w *Wiktionary) Name() string { return "Wiktionary" }

func (w *Wiktionary) Online() bool { return true }

type wiktionaryResponse map[string][]wiktionaryGroup

type wiktionaryGroup struct {
	PartOfSpeech string                 `json:"partOfSpeech"`
	Language     string                 `json:"language"`
	Definitions  []wiktionaryDefinition `json:"definitions"`
}

type wiktionaryDefinition struct {
	Definition string `json:"definition"`
}

func (w *Wiktionary) Lookup(ctx context.Context, word, lang string) ([]Entry, error) {
	if word == "" {
		return nil, nil
	}

	base := w.BaseURL
	if base == "" {
		base = wiktionaryDefaultURL
	}
	base = strings.TrimRight(base, "/")

	requestURL := base + "/api/rest_v1/page/definition/" + url.PathEscape(word)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pdf-reader/0.1 (desktop app)")
	req.Header.Set("Accept", "application/json")

	client := w.Client
	if client == nil {
		client = wiktionaryClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wiktionary: %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, nil
	}

	var data wiktionaryResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("wiktionary: decode: %w", err)
	}
	return wiktEntries(word, lang, data), nil
}

func wiktEntries(word, lang string, data wiktionaryResponse) []Entry {
	keys := selectLanguages(data, lang)
	var out []Entry
	for _, key := range keys {
		for _, group := range data[key] {
			var definitions []string
			for _, definition := range group.Definitions {
				text := collapseSpace(stripMarkup(definition.Definition))
				if text == "" {
					continue
				}
				definitions = append(definitions, text)
				if len(definitions) == 8 {
					break
				}
			}
			if len(definitions) == 0 {
				continue
			}
			out = append(out, Entry{
				Word:         word,
				Source:       "Wiktionary",
				PartOfSpeech: group.PartOfSpeech,
				Definitions:  definitions,
				Language:     group.Language,
				LangCode:     strings.ToLower(key),
			})
		}
	}
	return out
}

func selectLanguages(data wiktionaryResponse, lang string) []string {
	lang = strings.ToLower(lang)
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	if lang != "" {
		if key, ok := findLanguageKey(data, lang); ok {
			return []string{key}
		}
	}

	// The book's language has no entry: show the closest relatives first
	// (for a Portuguese book, Galician or Spanish meanings are far more
	// useful than Esperanto), then English, then everything else.
	var keys []string
	used := map[string]bool{}
	for _, want := range append(relatedLanguages[lang], "en") {
		if key, ok := findLanguageKey(data, want); ok && !used[key] {
			keys = append(keys, key)
			used[key] = true
		}
	}
	var rest []string
	for key := range data {
		if !used[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

// relatedLanguages lists, per language, the languages whose dictionary
// entries are most likely to help a reader of that language.
var relatedLanguages = map[string][]string{
	"pt": {"gl", "es", "it", "fr", "ca", "la"},
	"es": {"gl", "pt", "ca", "it", "fr", "la"},
	"it": {"es", "fr", "pt", "la"},
	"fr": {"it", "es", "ca", "pt", "la"},
	"de": {"nl", "en"},
	"en": {},
}

func findLanguageKey(data wiktionaryResponse, lang string) (string, bool) {
	for key := range data {
		if strings.EqualFold(key, lang) {
			return key, true
		}
	}
	return "", false
}
