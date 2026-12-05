package dict

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Page sources as the Portuguese Wiktionary has them (trimmed).
var wikcionarioPages = map[string]string{
	"déspota": `={{-pt-}}=
== Substantivo ==
{{flex.pt|s=déspota|p=déspotas}}
# [[indivíduo]] que [[governa]] com [[poder]] absoluto.<ref>Dicionário</ref>
#: ''O déspota caiu.''
=== Sinônimos ===
* [[tirano]]
==Anagramas==
# [[espótade]]
=={{etimologia|pt}}==
{{etimo2|grc|δεσπότης|pt|despótēs|mestre}}
[[Categoria:Substantivo (Português)]]`,
	"abanou": `={{-pt-}}=
==Forma verbal==
#[[terceira pessoa]] do [[singular]] do [[pretérito perfeito]] do [[modo indicativo]] do verbo '''[[abanar]]'''`,
	"abanar": `={{-pt-}}=
=={{Verbo|pt}}==
# {{escopo|pt|Figurado}} [[agitar]] o [[ar]] com [[leque]] ou [[abano]]
# [[sacudir]]
={{-gl-}}=
==Verbo==
# abanar (galego)`,
	"rosa": `={{-pt-}}=
==Substantivo==
# [[flor]] da [[roseira]]
={{-la-}}=
==Substantivo==
# {{escopo2|Botânica}} [[rosa]]`,
}

func wikcionarioServer(t *testing.T, calls *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		*calls = append(*calls, page)
		if r.URL.Path != "/w/api.php" || r.URL.Query().Get("prop") != "wikitext" {
			t.Errorf("unexpected request %s", r.URL)
		}
		text, ok := wikcionarioPages[page]
		if !ok {
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "missingtitle"}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"parse": map[string]string{"wikitext": text}})
	}))
}

func TestWikcionario(t *testing.T) {
	var calls []string
	srv := wikcionarioServer(t, &calls)
	defer srv.Close()
	w := &Wikcionario{BaseURL: srv.URL}
	ctx := context.Background()

	es, err := w.Lookup(ctx, "déspota", "pt")
	if err != nil || len(es) != 1 {
		t.Fatalf("déspota: %v %+v", err, es)
	}
	e := es[0]
	if e.PartOfSpeech != "Substantivo" || e.LangCode != "pt" || e.Language != "Português" || e.Source != "Wikcionário" ||
		len(e.Definitions) != 1 || e.Definitions[0] != "indivíduo que governa com poder absoluto." {
		t.Errorf("déspota: %+v", e)
	}

	// An inflected form brings its base word's meanings, in Portuguese.
	calls = nil
	es, _ = w.Lookup(ctx, "abanou", "pt")
	if len(es) != 2 || es[0].PartOfSpeech != "Forma verbal" || !strings.HasSuffix(es[0].Definitions[0], "do verbo abanar") {
		t.Fatalf("abanou: %+v", es)
	}
	if es[1].PartOfSpeech != "Verbo · abanar" || es[1].Definitions[0] != "(Figurado) agitar o ar com leque ou abano" || len(es[1].Definitions) != 2 {
		t.Errorf("abanar's meanings: %+v", es[1])
	}
	if strings.Join(calls, ",") != "abanou,abanar" {
		t.Errorf("requests %v", calls)
	}

	// Every language section is read; Latin is named in Portuguese.
	es, _ = w.Lookup(ctx, "rosa", "pt")
	if len(es) != 2 || es[1].LangCode != "la" || es[1].Language != "Latim" || es[1].Definitions[0] != "(Botânica) rosa" {
		t.Errorf("rosa: %+v", es)
	}

	// A missing page is no entry, not an error; other books' languages
	// are left to the English Wiktionary, without a request.
	if es, err := w.Lookup(ctx, "inexistente", "pt"); err != nil || es != nil {
		t.Errorf("missing page: %v %v", es, err)
	}
	calls = nil
	if es, _ := w.Lookup(ctx, "déspota", "en"); es != nil || len(calls) != 0 {
		t.Errorf("an English book asked the Portuguese Wiktionary: %v %v", es, calls)
	}
}

// TestLookupPortugueseFirst: for a Portuguese book the Portuguese
// Wiktionary answers before the English one.
func TestLookupPortugueseFirst(t *testing.T) {
	var calls []string
	srv := wikcionarioServer(t, &calls)
	defer srv.Close()
	en := &fakeDictionary{name: "Wiktionary", online: true, results: map[string][]Entry{
		"déspota": {{Word: "déspota", PartOfSpeech: "Noun", Definitions: []string{"despot"}, LangCode: "pt"}},
	}}
	es, src, err := Lookup(context.Background(), []Dictionary{&Wikcionario{BaseURL: srv.URL}, en}, "déspota", "pt")
	if err != nil || src != "Wikcionário" || len(es) == 0 || es[0].Definitions[0] == "despot" {
		t.Errorf("got %q from %s (%v)", es, src, err)
	}
}

func TestCleanWikitext(t *testing.T) {
	for in, want := range map[string]string{
		" [[governar#{{gl}}|governar]] e [[casa]]s": "governar e casas",
		"{{escopo|pt|Política|Brasil}} [[tirano]]":   "(Política, Brasil) tirano",
		"{{l|pt|palavra}} {{desusado}}":              "palavra",
		"'''[[abanar]]''' <!-- nota -->":             "abanar",
		"[[Categoria:Verbo (Português)]]":            "",
	} {
		if got := cleanWikitext(in); got != want {
			t.Errorf("cleanWikitext(%q) = %q, want %q", in, got, want)
		}
	}
}
