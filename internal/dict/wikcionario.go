package dict

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const wikcionarioDefaultURL = "https://pt.wiktionary.org"

// Wikcionario looks words up in the Portuguese Wiktionary, whose
// definitions are written in Portuguese, for books in Portuguese. (The
// English Wiktionary describes Portuguese words in English: "déspota" is
// "despot".) It has no definitions API, so the page's wikitext is read:
// a language section "={{-pt-}}=", part-of-speech headings, and "# "
// definition lines.
//
// An inflected form ("abanou", "palavras") only points to its base word,
// so that word's meanings are fetched as well and shown after it.
type Wikcionario struct {
	BaseURL string
	Client  *http.Client
}

func (w *Wikcionario) Name() string { return "Wikcionário" }

func (w *Wikcionario) Online() bool { return true }

// Lookup answers only for books in Portuguese; others keep the English
// Wiktionary.
func (w *Wikcionario) Lookup(ctx context.Context, word, lang string) ([]Entry, error) {
	if word == "" || baseLang(lang) != "pt" {
		return nil, nil
	}
	text, err := w.wikitext(ctx, word)
	if err != nil || text == "" {
		return nil, err
	}
	entries, lemmas := wikcionarioEntries(word, text)
	// An inflected Portuguese form: add its base word's meanings.
	if lemma := formOf(entries, lemmas, "pt"); lemma != "" && !strings.EqualFold(lemma, word) {
		if lt, err := w.wikitext(ctx, lemma); err == nil && lt != "" {
			more, _ := wikcionarioEntries(lemma, lt)
			for _, e := range more {
				if e.LangCode == "pt" {
					e.PartOfSpeech = strings.TrimSpace(e.PartOfSpeech + " · " + lemma)
					entries = append(entries, e)
				}
			}
		}
	}
	return entries, nil
}

func (w *Wikcionario) wikitext(ctx context.Context, title string) (string, error) {
	base := w.BaseURL
	if base == "" {
		base = wikcionarioDefaultURL
	}
	q := url.Values{
		"action": {"parse"}, "page": {title}, "prop": {"wikitext"},
		"format": {"json"}, "formatversion": {"2"}, "redirects": {"1"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/w/api.php?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "pdf-reader/0.1 (desktop app)")
	req.Header.Set("Accept", "application/json")
	client := w.Client
	if client == nil {
		client = wiktionaryClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("wikcionário: %s", resp.Status)
	}
	var data struct {
		Parse struct {
			Wikitext string `json:"wikitext"`
		} `json:"parse"`
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&data); err != nil {
		return "", fmt.Errorf("wikcionário: decode: %w", err)
	}
	if data.Error != nil {
		if data.Error.Code == "missingtitle" {
			return "", nil
		}
		return "", fmt.Errorf("wikcionário: %s", data.Error.Code)
	}
	return data.Parse.Wikitext, nil
}

var (
	wkLangRe    = regexp.MustCompile(`^=\s*\{\{-([a-z]{2,3}(?:-[a-z]+)?)-\}\}\s*=\s*$`)
	wkHeadingRe = regexp.MustCompile(`^(={2,})\s*(.*?)\s*={2,}\s*$`)
)

// wikcionarioLanguages names the languages a reader of a Portuguese book
// meets most, as the Wikcionário names them.
var wikcionarioLanguages = map[string]string{
	"pt": "Português", "la": "Latim", "en": "Inglês", "es": "Espanhol",
	"fr": "Francês", "it": "Italiano", "de": "Alemão", "gl": "Galego",
	"grc": "Grego antigo", "el": "Grego",
}

// wikcionarioEntries reads the meaning groups out of a page's wikitext,
// one per language and part of speech, in page order. lemmas[i] is the
// last word linked in entry i's first definition: the base word, when the
// entry is an inflected form.
func wikcionarioEntries(word, text string) (out []Entry, lemmas []string) {
	lang, pos := "", ""
	cur := -1
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if m := wkLangRe.FindStringSubmatch(line); m != nil {
			lang, pos, cur = m[1], "", -1
			continue
		}
		if m := wkHeadingRe.FindStringSubmatch(line); m != nil {
			pos, cur = headingName(m[2]), -1
			if notMeanings[strings.ToLower(pos)] {
				pos = "" // its "# " lines are lists, not meanings
			}
			continue
		}
		if lang == "" || pos == "" || !strings.HasPrefix(line, "#") || len(line) < 2 || strings.ContainsRune(":*#", rune(line[1])) {
			continue // not a definition: an example (#:), a quotation (#*), a sub-sense (##)
		}
		def := cleanWikitext(line[1:])
		if def == "" {
			continue
		}
		if cur < 0 {
			name := wikcionarioLanguages[lang]
			if name == "" {
				name = lang
			}
			out = append(out, Entry{Word: word, Source: "Wikcionário", PartOfSpeech: pos, Language: name, LangCode: lang})
			lemma := ""
			if ls := wkLemmaRe.FindAllStringSubmatch(line, -1); len(ls) > 0 {
				lemma = strings.TrimSpace(ls[len(ls)-1][1])
			}
			lemmas = append(lemmas, lemma)
			cur = len(out) - 1
		}
		if len(out[cur].Definitions) < 8 {
			out[cur].Definitions = append(out[cur].Definitions, def)
		}
	}
	return out, lemmas
}

// notMeanings are the headings under which "# " lines aren't meanings.
var notMeanings = map[string]bool{
	"anagramas": true, "sinônimos": true, "sinónimos": true, "antônimos": true, "antónimos": true,
	"tradução": true, "traduções": true, "ver também": true, "etimologia": true, "pronúncia": true,
	"expressões": true, "verbetes derivados": true, "termos derivados": true, "referências": true,
	"ligação externa": true, "ligações externas": true, "fontes": true, "conjugação": true,
	"declinação": true, "descendentes": true, "hipônimos": true, "hiperônimos": true,
	"parônimos": true, "homônimos": true, "cognatos": true, "notas": true, "citações": true,
}

// headingName is a heading's text: "{{Forma verbal|pt}}" is "Forma
// verbal"; "{{PEPB|Sinónimos|Sinônimos|inline=1}}" is "Sinônimos".
func headingName(h string) string {
	if strings.HasPrefix(h, "{{") && strings.HasSuffix(h, "}}") {
		args := strings.Split(h[2:len(h)-2], "|")
		if strings.EqualFold(args[0], "PEPB") && len(args) > 2 {
			return args[2]
		}
		h = args[0]
	}
	h = strings.TrimSpace(cleanWikitext(h))
	if h == "" {
		return ""
	}
	return strings.ToUpper(h[:1]) + h[1:]
}

var (
	wkRefRe     = regexp.MustCompile(`(?s)<ref[^>]*/>|<ref[^>]*>.*?</ref>`)
	wkCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	wkTmplRe    = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	wkLinkRe    = regexp.MustCompile(`\[\[([^\[\]|]*)(?:\|([^\[\]]*))?\]\]`)
)

// cleanWikitext turns a line of wikitext into plain text: links become
// their words, "{{escopo|pt|Política}}" becomes "(Política)", other
// templates and references go.
func cleanWikitext(s string) string {
	s = wkRefRe.ReplaceAllString(s, "")
	s = wkCommentRe.ReplaceAllString(s, "")
	for prev := ""; prev != s; { // templates nest: innermost first
		prev = s
		s = wkTmplRe.ReplaceAllStringFunc(s, func(m string) string {
			args := strings.Split(m[2:len(m)-2], "|")
			name := strings.ToLower(strings.TrimSpace(args[0]))
			var vals []string
			for _, a := range args[1:] {
				if a = strings.TrimSpace(a); a != "" && !strings.Contains(a, "=") { // named parameters are settings
					vals = append(vals, a)
				}
			}
			if len(vals) > 1 && wkCodeRe.MatchString(vals[0]) {
				vals = vals[1:] // {{escopo|pt|Política}}, {{l|pt|palavra}}: the language comes first
			}
			switch {
			case strings.HasPrefix(name, "escopo") || name == "regional" || name == "figurado":
				if len(vals) == 0 {
					return ""
				}
				return "(" + strings.Join(vals, ", ") + ")"
			case name == "l" || name == "link" || name == "link preto" || name == "ll" || name == "w" || name == "termo":
				if len(vals) > 0 {
					return vals[len(vals)-1]
				}
			}
			return ""
		})
	}
	s = wkLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		p := wkLinkRe.FindStringSubmatch(m)
		if strings.Contains(p[1], ":") && !strings.HasPrefix(p[1], ":") {
			return "" // a category, a file or another wiki
		}
		if p[2] != "" {
			return p[2]
		}
		if i := strings.IndexByte(p[1], '#'); i >= 0 {
			return p[1][:i]
		}
		return p[1]
	})
	s = strings.NewReplacer("'''", "", "''", "").Replace(s)
	return collapseSpace(stripMarkup(s))
}

var wkCodeRe = regexp.MustCompile(`^[a-z]{2,3}(-[a-z]+)?$`)

var wkLemmaRe = regexp.MustCompile(`\[\[([^\[\]|#]+)(?:#[^\[\]|]*)?(?:\|[^\[\]]*)?\]\]`)

// formOf returns the base word that a page's entries in lang point to
// when they are all inflected forms ("Forma verbal", "Forma de
// substantivo"), or "" when the word has meanings of its own.
func formOf(entries []Entry, lemmas []string, lang string) string {
	lemma := ""
	for i, e := range entries {
		if e.LangCode != lang {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(e.PartOfSpeech), "forma") {
			return "" // a word of its own
		}
		if lemma == "" {
			lemma = lemmas[i]
		}
	}
	return lemma
}
