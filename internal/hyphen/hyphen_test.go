package hyphen

import (
	"strings"
	"testing"
)

// show writes word with its break points as hyphens.
func show(h *Hyphenator, word string) string {
	rs := []rune(word)
	var b strings.Builder
	at := h.Points(rs)
	for i, r := range rs {
		if len(at) > 0 && at[0] == i {
			b.WriteByte('-')
			at = at[1:]
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestPoints(t *testing.T) {
	for _, c := range []struct{ lang, word, want string }{
		// Portuguese syllables, with the last three letters kept together
		{"pt", "delírio", "de-lí-rio"},
		{"pt", "agradecerá", "agra-de-cerá"},
		{"pt", "ninguém", "nin-guém"},
		{"pt", "Memórias", "Me-mó-rias"},
		{"pt", "transparente", "trans-pa-rente"},
		// English, including an exception from the .hyp file
		{"en", "hyphenation", "hy-phen-ation"},
		{"en", "table", "ta-ble"},
		{"en", "associate", "as-so-ciate"},
		{"en", "tables", "ta-bles"},
		// too short to break with 2 before and 3 after
		{"pt", "ruas", "ruas"},
		{"pt", "casa", "casa"},
	} {
		h := For(c.lang)
		if h == nil {
			t.Fatalf("no patterns for %q", c.lang)
		}
		if got := show(h, c.word); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.lang, c.word, got, c.want)
		}
	}
}

func TestEveryLanguageLoads(t *testing.T) {
	for lang := range file {
		h := For(lang)
		if h == nil || len(h.pats) < 100 {
			t.Errorf("%s: patterns missing", lang)
		}
	}
	if For("xx") != nil {
		t.Error("a language without patterns should give nil")
	}
	var none *Hyphenator
	if none.Points([]rune("palavra")) != nil {
		t.Error("a nil hyphenator should find no points")
	}
}
