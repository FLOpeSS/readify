package dict

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fixtureEntry struct {
	word string
	data string
}

type fixtureOptions struct {
	idxOffsetBits int
	idxGz         bool
	dictDz        bool
	plainGzip     bool
	chunkLen      int
}

func writeFixture(tb testing.TB, dir, base, bookname, sameType string, entries []fixtureEntry, opts fixtureOptions) string {
	tb.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tb.Fatal(err)
	}
	if opts.idxOffsetBits == 0 {
		opts.idxOffsetBits = 32
	}
	if opts.chunkLen == 0 {
		opts.chunkLen = 64
	}

	var dictionary bytes.Buffer
	var index bytes.Buffer
	for _, entry := range entries {
		offset := dictionary.Len()
		dictionary.WriteString(entry.data)
		index.WriteString(entry.word)
		index.WriteByte(0)
		if opts.idxOffsetBits == 64 {
			if err := binary.Write(&index, binary.LittleEndian, uint64(offset)); err != nil {
				tb.Fatal(err)
			}
		} else {
			if err := binary.Write(&index, binary.LittleEndian, uint32(offset)); err != nil {
				tb.Fatal(err)
			}
		}
		if err := binary.Write(&index, binary.LittleEndian, uint32(len(entry.data))); err != nil {
			tb.Fatal(err)
		}
	}

	ifo := fmt.Sprintf("StarDict's dict ifo file\nversion=2.4.2\nwordcount=%d\nidxfilesize=%d\nbookname=%s\n",
		len(entries), index.Len(), bookname)
	if sameType != "" {
		ifo += "sametypesequence=" + sameType + "\n"
	}
	ifo += fmt.Sprintf("idxoffsetbits=%d\n", opts.idxOffsetBits)
	if err := os.WriteFile(filepath.Join(dir, base+".ifo"), []byte(ifo), 0o644); err != nil {
		tb.Fatal(err)
	}

	if opts.idxGz {
		writeGzipFile(tb, filepath.Join(dir, base+".idx.gz"), index.Bytes())
	} else if err := os.WriteFile(filepath.Join(dir, base+".idx"), index.Bytes(), 0o644); err != nil {
		tb.Fatal(err)
	}

	if opts.dictDz {
		path := filepath.Join(dir, base+".dict.dz")
		if opts.plainGzip {
			writeGzipFile(tb, path, dictionary.Bytes())
		} else {
			writeDictzipFile(tb, path, dictionary.Bytes(), opts.chunkLen)
		}
	} else if err := os.WriteFile(filepath.Join(dir, base+".dict"), dictionary.Bytes(), 0o644); err != nil {
		tb.Fatal(err)
	}

	return filepath.Join(dir, base+".ifo")
}

func writeGzipFile(tb testing.TB, path string, data []byte) {
	tb.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		tb.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		tb.Fatal(err)
	}
}

func writeDictzipFile(tb testing.TB, path string, data []byte, chunkLen int) {
	tb.Helper()
	var chunks [][]byte
	for i := 0; i < len(data); i += chunkLen {
		end := min(i+chunkLen, len(data))
		chunks = append(chunks, data[i:end])
	}

	compressed := make([][]byte, 0, len(chunks))
	for _, chunk := range chunks {
		var buf bytes.Buffer
		zw, err := flate.NewWriter(&buf, flate.DefaultCompression)
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := zw.Write(chunk); err != nil {
			tb.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			tb.Fatal(err)
		}
		compressed = append(compressed, buf.Bytes())
	}

	var out bytes.Buffer
	out.Write([]byte{0x1f, 0x8b, 8, 4, 0, 0, 0, 0, 0, 255})
	var extra bytes.Buffer
	extra.WriteString("RA")
	_ = binary.Write(&extra, binary.LittleEndian, uint16(6+2*len(chunks)))
	_ = binary.Write(&extra, binary.LittleEndian, uint16(1))
	_ = binary.Write(&extra, binary.LittleEndian, uint16(chunkLen))
	_ = binary.Write(&extra, binary.LittleEndian, uint16(len(chunks)))
	for _, chunk := range compressed {
		_ = binary.Write(&extra, binary.LittleEndian, uint16(len(chunk)))
	}
	_ = binary.Write(&out, binary.LittleEndian, uint16(extra.Len()))
	out.Write(extra.Bytes())
	for _, chunk := range compressed {
		out.Write(chunk)
	}
	_ = binary.Write(&out, binary.LittleEndian, crc32.ChecksumIEEE(data))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(data)))

	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		tb.Fatal(err)
	}
}

func TestCandidates(t *testing.T) {
	tests := []struct {
		word string
		lang string
		want []string
	}{
		{"casa", "", []string{"casa"}},
		{"«casa».", "", []string{"casa"}},
		{"“Casa”", "", []string{"Casa", "casa"}},
		{"palavras", "", []string{"palavras", "palavra"}},
		{"Palavras", "", []string{"Palavras", "palavras", "Palavra", "palavra"}},
		{"apaixona-se", "pt", []string{"apaixona-se", "apaixona"}},
		{"exprimi-la", "pt", []string{"exprimi-la", "exprimi"}},
		{"apaixona-se", "pt-BR", []string{"apaixona-se", "apaixona"}},
		{"guarda-chuva", "pt", []string{"guarda-chuva"}},
		{"d'água", "pt", []string{"d'água"}},
		{"—casa—", "pt", []string{"casa"}},
		{"mas", "", []string{"mas"}},
		{"", "", nil},
		{"...", "", nil},
	}

	for _, test := range tests {
		got := Candidates(test.word, test.lang)
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("Candidates(%q, %q) = %#v, want %#v", test.word, test.lang, got, test.want)
		}
	}
}

func TestStarDictDirs(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/tmp/xdg-dict-test")
	dirs := StarDictDirs()
	if len(dirs) == 0 {
		t.Fatal("no directories")
	}
	wantFirst := filepath.Join("/tmp/xdg-dict-test", "stardict", "dic")
	if dirs[0] != wantFirst {
		t.Fatalf("first directory = %q, want %q", dirs[0], wantFirst)
	}
	foundSystem := false
	for _, dir := range dirs {
		if dir == "/usr/share/stardict/dic" {
			foundSystem = true
		}
	}
	if !foundSystem {
		t.Fatalf("missing /usr/share/stardict/dic in %v", dirs)
	}
}

func TestStarDictLookup(t *testing.T) {
	root := t.TempDir()

	writeFixture(t, root, "main", "Test Dictionary", "m", []fixtureEntry{
		{"casa", "house\nhome"},
		{"memórias", "1. memories\n2) recollections"},
		{"palavra", "word"},
		{"guarda-chuva", "umbrella"},
	}, fixtureOptions{idxGz: true, dictDz: true, chunkLen: 16})

	writeFixture(t, filepath.Join(root, "sub"), "html", "HTML Dictionary", "h", []fixtureEntry{
		{"olá", "greeting<br>hello &amp; welcome"},
	}, fixtureOptions{})

	writeFixture(t, root, "xdxf", "XDXF Dictionary", "x", []fixtureEntry{
		{"adeus", "<k>adeus</k><def>goodbye</def><br>farewell"},
	}, fixtureOptions{})

	writeFixture(t, root, "big", "64-bit Dictionary", "m", []fixtureEntry{
		{"grande", "big"},
	}, fixtureOptions{idxOffsetBits: 64})

	writeFixture(t, root, "phon", "Phonetic Dictionary", "tm", []fixtureEntry{
		{"fonema", "fəˈnɛmə\x00a speech sound"},
	}, fixtureOptions{})

	writeFixture(t, filepath.Join(root, "sub2"), "fallback", "Fallback Dictionary", "m", []fixtureEntry{
		{"teste", "test"},
	}, fixtureOptions{dictDz: true, plainGzip: true})

	if err := os.MkdirAll(filepath.Join(root, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "broken", "bad.ifo"), []byte("not a stardict ifo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "broken", "missing.ifo"),
		[]byte("StarDict's dict ifo file\nbookname=Missing\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dicts, errs := LoadStarDicts([]string{root, filepath.Join(root, "does-not-exist")})
	if len(errs) != 2 {
		t.Fatalf("got %d errors, want 2: %v", len(errs), errs)
	}
	if len(dicts) != 6 {
		t.Fatalf("got %d dictionaries, want 6", len(dicts))
	}

	byName := make(map[string]Dictionary)
	for _, d := range dicts {
		byName[d.Name()] = d
	}
	for _, name := range []string{
		"Test Dictionary", "HTML Dictionary", "XDXF Dictionary",
		"64-bit Dictionary", "Phonetic Dictionary", "Fallback Dictionary",
	} {
		if byName[name] == nil {
			t.Fatalf("dictionary %q not loaded", name)
		}
	}

	lookup := func(d Dictionary, word, lang string) []Entry {
		t.Helper()
		got, err := d.Lookup(context.Background(), word, lang)
		if err != nil {
			t.Fatalf("Lookup(%q): %v", word, err)
		}
		return got
	}

	mainDict := byName["Test Dictionary"]
	got := lookup(mainDict, "casa", "")
	if len(got) != 1 || got[0].Word != "casa" || got[0].Source != "Test Dictionary" ||
		!reflect.DeepEqual(got[0].Definitions, []string{"house", "home"}) {
		t.Fatalf("casa = %#v", got)
	}

	got = lookup(mainDict, "CASA", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"house", "home"}) {
		t.Fatalf("CASA = %#v", got)
	}

	got = lookup(mainDict, "memorias", "")
	if len(got) != 1 || got[0].Word != "memórias" ||
		!reflect.DeepEqual(got[0].Definitions, []string{"memories", "recollections"}) {
		t.Fatalf("memorias = %#v", got)
	}

	if got = lookup(mainDict, "nao-existe", ""); len(got) != 0 {
		t.Fatalf("missing word = %#v", got)
	}

	got = lookup(mainDict, "guarda-chuva", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"umbrella"}) {
		t.Fatalf("guarda-chuva = %#v", got)
	}

	got = lookup(byName["HTML Dictionary"], "olá", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"greeting", "hello & welcome"}) {
		t.Fatalf("HTML = %#v", got)
	}

	got = lookup(byName["XDXF Dictionary"], "adeus", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"goodbye", "farewell"}) {
		t.Fatalf("XDXF = %#v", got)
	}

	got = lookup(byName["64-bit Dictionary"], "grande", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"big"}) {
		t.Fatalf("64-bit = %#v", got)
	}

	got = lookup(byName["Phonetic Dictionary"], "fonema", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"[fəˈnɛmə]", "a speech sound"}) {
		t.Fatalf("phonetic = %#v", got)
	}

	got = lookup(byName["Fallback Dictionary"], "teste", "")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"test"}) {
		t.Fatalf("fallback = %#v", got)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				entries, err := mainDict.Lookup(context.Background(), "memorias", "")
				if err != nil || len(entries) != 1 {
					t.Errorf("concurrent lookup: %v %v", entries, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

const wiktionarySample = `{
  "en": [
    {"partOfSpeech": "Noun", "language": "English",
     "definitions": [{"definition": "water"}]}
  ],
  "es": [
    {"partOfSpeech": "Noun", "language": "Spanish",
     "definitions": [
       {"definition": "d1"}, {"definition": "d2"}, {"definition": "d3"},
       {"definition": "d4"}, {"definition": "d5"}, {"definition": "d6"},
       {"definition": "d7"}, {"definition": "d8"}, {"definition": "d9"},
       {"definition": "d10"}
     ]}
  ],
  "fr": [
    {"partOfSpeech": "Noun", "language": "French",
     "definitions": [{"definition": "eau"}]}
  ],
  "pt": [
    {"partOfSpeech": "Noun", "language": "Portuguese",
     "definitions": [
       {"definition": "<a href=\"/wiki/água\">Água</a> é um líquido."},
       {"definition": "   "},
       {"definition": "Segunda <b>definição</b> &amp; mais."}
     ],
     "examples": [{"example": "A água ferve."}]},
    {"partOfSpeech": "Verb", "language": "Portuguese",
     "definitions": [
       {"definition": "<i>third-person</i> singular"},
       {"definition": "v2"}, {"definition": "v3"}, {"definition": "v4"},
       {"definition": "v5"}, {"definition": "v6"}, {"definition": "v7"},
       {"definition": "v8"}, {"definition": "v9"}, {"definition": "v10"}
     ]}
  ]
}`

func TestWiktionaryLookup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "pdf-reader/0.1 (desktop app)" {
			t.Errorf("User-Agent = %q", got)
		}
		if r.URL.Path != "/api/rest_v1/page/definition/água" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if !strings.Contains(r.RequestURI, "%C3%A1gua") {
			t.Errorf("request URI not escaped: %q", r.RequestURI)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, wiktionarySample)
	}))
	defer server.Close()

	w := &Wiktionary{BaseURL: server.URL + "/"}
	ctx := context.Background()

	got, err := w.Lookup(ctx, "água", "pt")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("pt entries = %#v", got)
	}
	first := got[0]
	if first.Word != "água" || first.Source != "Wiktionary" || first.PartOfSpeech != "Noun" ||
		!reflect.DeepEqual(first.Definitions, []string{"Água é um líquido.", "Segunda definição & mais."}) {
		t.Fatalf("pt first entry = %#v", first)
	}
	if len(got[1].Definitions) != 8 {
		t.Fatalf("pt second entry has %d definitions, want 8", len(got[1].Definitions))
	}

	got, err = w.Lookup(ctx, "água", "PT")
	if err != nil || len(got) != 2 {
		t.Fatalf("PT = %#v, %v", got, err)
	}

	got, err = w.Lookup(ctx, "água", "en")
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"water"}) {
		t.Fatalf("en = %#v, %v", got, err)
	}

	got, err = w.Lookup(ctx, "água", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("all languages returned %d entries: %#v", len(got), got)
	}
	if !reflect.DeepEqual(got[0].Definitions, []string{"water"}) {
		t.Fatalf("all languages first entry = %#v", got[0])
	}
	if !reflect.DeepEqual(got[2].Definitions, []string{"eau"}) {
		t.Fatalf("all languages third entry = %#v", got[2])
	}

	got, err = w.Lookup(ctx, "água", "de")
	if err != nil || len(got) != 5 {
		t.Fatalf("missing language fallback = %#v, %v", got, err)
	}

	got, err = w.Lookup(ctx, "água", "fr")
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Definitions, []string{"eau"}) {
		t.Fatalf("fr = %#v, %v", got, err)
	}
}

func TestWiktionaryErrors(t *testing.T) {
	notFound := httptest.NewServer(http.HandlerFunc(http.NotFound))
	defer notFound.Close()
	w := &Wiktionary{BaseURL: notFound.URL}
	got, err := w.Lookup(context.Background(), "água", "pt")
	if err != nil || got != nil {
		t.Fatalf("404 = %#v, %v", got, err)
	}

	serverError := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer serverError.Close()
	w = &Wiktionary{BaseURL: serverError.URL}
	if _, err := w.Lookup(context.Background(), "água", "pt"); err == nil {
		t.Fatal("expected an error for HTTP 500")
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(200 * time.Millisecond):
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, wiktionarySample)
	}))
	defer slow.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	w = &Wiktionary{BaseURL: slow.URL}
	if _, err := w.Lookup(ctx, "água", "pt"); err == nil {
		t.Fatal("expected a context timeout error")
	}
}

type fakeDictionary struct {
	name    string
	online  bool
	results map[string][]Entry
	err     error

	mu    sync.Mutex
	calls []string
}

func (f *fakeDictionary) Name() string { return f.name }

func (f *fakeDictionary) Online() bool { return f.online }

func (f *fakeDictionary) Lookup(ctx context.Context, word, lang string) ([]Entry, error) {
	f.mu.Lock()
	f.calls = append(f.calls, word)
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.results[word], nil
}

func TestLookupOrder(t *testing.T) {
	ctx := context.Background()
	casa := []Entry{{Word: "casa", Source: "offline", Definitions: []string{"house"}}}

	offline := &fakeDictionary{name: "offline", results: map[string][]Entry{"casa": casa}}
	online := &fakeDictionary{name: "online", online: true, results: map[string][]Entry{"casa": casa}}

	got, source, err := Lookup(ctx, []Dictionary{online, offline}, "casa", "")
	if err != nil || source != "offline" || len(got) != 1 {
		t.Fatalf("offline priority = %#v, %q, %v", got, source, err)
	}

	miss := &fakeDictionary{name: "offline", results: map[string][]Entry{}}
	got, source, err = Lookup(ctx, []Dictionary{miss, online}, "casa", "")
	if err != nil || source != "online" || len(got) != 1 {
		t.Fatalf("online fallback = %#v, %q, %v", got, source, err)
	}

	plural := &fakeDictionary{name: "offline", results: map[string][]Entry{
		"palavra": {{Word: "palavra", Source: "offline", Definitions: []string{"word"}}},
	}}
	onlinePlural := &fakeDictionary{name: "online", online: true, results: map[string][]Entry{
		"palavras": {{Word: "palavras", Source: "online", Definitions: []string{"words"}}},
	}}
	got, source, err = Lookup(ctx, []Dictionary{plural, onlinePlural}, "palavras", "")
	if err != nil || source != "offline" || len(got) != 1 || got[0].Word != "palavra" {
		t.Fatalf("offline candidate priority = %#v, %q, %v", got, source, err)
	}

	broken := &fakeDictionary{name: "offline", err: errors.New("offline boom"), results: map[string][]Entry{}}
	got, source, err = Lookup(ctx, []Dictionary{broken, online}, "casa", "")
	if err != nil || source != "online" || len(got) != 1 {
		t.Fatalf("error ignored on success = %#v, %q, %v", got, source, err)
	}

	got, source, err = Lookup(ctx, []Dictionary{broken, miss}, "casa", "")
	if err == nil || !strings.Contains(err.Error(), "offline boom") || source != "" || got != nil {
		t.Fatalf("error only when nothing found = %#v, %q, %v", got, source, err)
	}

	firstErr := &fakeDictionary{name: "offline", err: errors.New("first"), results: map[string][]Entry{}}
	lastErr := &fakeDictionary{name: "online", online: true, err: errors.New("last"), results: map[string][]Entry{}}
	_, _, err = Lookup(ctx, []Dictionary{firstErr, lastErr}, "casa", "")
	if err == nil || err.Error() != "last" {
		t.Fatalf("last error = %v", err)
	}

	got, source, err = Lookup(ctx, []Dictionary{miss}, "casa", "")
	if err != nil || got != nil || source != "" {
		t.Fatalf("nothing found = %#v, %q, %v", got, source, err)
	}

	punctuated := &fakeDictionary{name: "offline", results: map[string][]Entry{"casa": casa}}
	got, source, err = Lookup(ctx, []Dictionary{punctuated}, "«Casa».", "")
	if err != nil || source != "offline" || len(got) != 1 {
		t.Fatalf("candidate punctuation = %#v, %q, %v", got, source, err)
	}
}

func BenchmarkStarDictLookup(b *testing.B) {
	dir := b.TempDir()
	entries := make([]fixtureEntry, 50000)
	for i := range entries {
		word := fmt.Sprintf("word%05d", i)
		entries[i] = fixtureEntry{word: word, data: "definition of " + word}
	}
	writeFixture(b, dir, "bench", "Benchmark Dictionary", "m", entries, fixtureOptions{})

	dicts, errs := LoadStarDicts([]string{dir})
	if len(errs) > 0 {
		b.Fatal(errs)
	}
	if len(dicts) != 1 {
		b.Fatalf("got %d dictionaries", len(dicts))
	}
	d := dicts[0]
	ctx := context.Background()

	if got, err := d.Lookup(ctx, "word25000", ""); err != nil || len(got) == 0 {
		b.Fatalf("warmup lookup = %#v, %v", got, err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := d.Lookup(ctx, "word25000", "")
		if err != nil || len(got) == 0 {
			b.Fatalf("lookup = %#v, %v", got, err)
		}
	}
}

// fakeOnline answers like Wiktionary: "palavras" exists only in Esperanto,
// the singular "palavra" in Portuguese.
type fakeOnline struct{ calls map[string]int }

func (f *fakeOnline) Name() string { return "fake" }
func (f *fakeOnline) Online() bool { return true }
func (f *fakeOnline) Lookup(ctx context.Context, word, lang string) ([]Entry, error) {
	f.calls[word]++
	switch word {
	case "palavras":
		return []Entry{{Word: word, Definitions: []string{"eo sense"}, Language: "Esperanto", LangCode: "eo"}}, nil
	case "palavra":
		return []Entry{{Word: word, Definitions: []string{"word"}, Language: "Portuguese", LangCode: "pt"}}, nil
	}
	return nil, nil
}

func TestLookupPrefersBookLanguage(t *testing.T) {
	f := &fakeOnline{calls: map[string]int{}}
	got, _, err := Lookup(context.Background(), []Dictionary{f}, "palavras", "pt")
	if err != nil || len(got) != 1 || got[0].LangCode != "pt" {
		t.Fatalf("got %+v %v, want the Portuguese singular", got, err)
	}
	// Without a language, the first spelling wins whatever its language.
	got, _, _ = Lookup(context.Background(), []Dictionary{f}, "palavras", "")
	if len(got) != 1 || got[0].LangCode != "eo" {
		t.Fatalf("no-language lookup got %+v", got)
	}
	// Each spelling is fetched at most once per Lookup.
	f.calls = map[string]int{}
	Lookup(context.Background(), []Dictionary{f}, "xyzs", "pt")
	for w, n := range f.calls {
		if n > 1 {
			t.Errorf("%q looked up %d times", w, n)
		}
	}
}

func TestWiktionaryFallbackOrder(t *testing.T) {
	data := wiktionaryResponse{
		"eo": {{Language: "Esperanto", Definitions: []wiktionaryDefinition{{Definition: "x"}}}},
		"es": {{Language: "Spanish", Definitions: []wiktionaryDefinition{{Definition: "thinking"}}}},
		"fr": {{Language: "French", Definitions: []wiktionaryDefinition{{Definition: "y"}}}},
		"la": {{Language: "Latin", Definitions: []wiktionaryDefinition{{Definition: "z"}}}},
	}
	got := selectLanguages(data, "pt")
	want := []string{"es", "fr", "la", "eo"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("fallback order %v, want %v", got, want)
	}
}
