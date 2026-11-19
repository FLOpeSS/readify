package textproc

import (
	"strings"
	"testing"
)

const sampleInput = "MEMÓRIAS PÓSTUMAS DE BRÁS CUBAS \r\n11 superficial, isso é o que devia ter feito. Mas eu já dei o \r\nmotivo da indiscrição masculina:\r\nantes daquele interesse, vinha das entra\x02nhas do sujeito. Deixa lá dizer Pascal que o homem é um caniço pensante. Não; é uma errata pensante, isso sim.\r\n— Mas, dirás tu, como é que podes assim discernir a verdade? \r\nAh! indiscreta! ah! ignorantona!"

func TestSentencesSample(t *testing.T) {
	text := []rune(sampleInput)
	want := []string{
		"MEMÓRIAS PÓSTUMAS DE BRÁS CUBAS 11 superficial, isso é o que devia ter feito.",
		"Mas eu já dei o motivo da indiscrição masculina: antes daquele interesse, vinha das entranhas do sujeito.",
		"Deixa lá dizer Pascal que o homem é um caniço pensante.",
		"Não; é uma errata pensante, isso sim.",
		"— Mas, dirás tu, como é que podes assim discernir a verdade?",
		"Ah! indiscreta! ah! ignorantona!",
	}
	got := Sentences(text)
	if len(got) != len(want) {
		t.Fatalf("got %d sentences, want %d: %#v", len(got), len(want), got)
	}
	for i, s := range got {
		if s.Start < 0 || s.End > len(text) || s.Start >= s.End {
			t.Fatalf("sentence %d has invalid range %#v", i, s)
		}
		if cleaned := Clean(text, s.Start, s.End); cleaned != want[i] {
			t.Errorf("sentence %d clean = %q, want %q", i, cleaned, want[i])
		}
		wr := []rune(want[i])
		if text[s.Start] != wr[0] {
			t.Errorf("sentence %d starts with %q, want %q", i, text[s.Start], wr[0])
		}
		if text[s.End-1] != wr[len(wr)-1] {
			t.Errorf("sentence %d ends with %q, want %q", i, text[s.End-1], wr[len(wr)-1])
		}
	}
}

func TestSentencesCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "abbreviation",
			in:   "O Sr. Cubas chegou. Ele saiu.",
			want: []string{"O Sr. Cubas chegou.", "Ele saiu."},
		},
		{
			name: "initials",
			in:   "J. R. R. Tolkien escreveu. Fim.",
			want: []string{"J. R. R. Tolkien escreveu.", "Fim."},
		},
		{
			name: "decimal",
			in:   "Custa 3.5 reais. Sim.",
			want: []string{"Custa 3.5 reais.", "Sim."},
		},
		{
			name: "ellipsis lowercase",
			in:   "Ele disse... e saiu. Depois voltou.",
			want: []string{"Ele disse... e saiu.", "Depois voltou."},
		},
		{
			name: "stars only",
			in:   "* * *",
			want: nil,
		},
		{
			name: "number only",
			in:   "12",
			want: nil,
		},
		{
			name: "empty",
			in:   "",
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := []rune(tc.in)
			got := Sentences(text)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d sentences %#v, want %d", len(got), got, len(tc.want))
			}
			for i, s := range got {
				if cleaned := Clean(text, s.Start, s.End); cleaned != tc.want[i] {
					t.Errorf("sentence %d = %q, want %q", i, cleaned, tc.want[i])
				}
			}
		})
	}
}

func TestLongSentenceSplit(t *testing.T) {
	input := strings.Repeat("abcdefghi,", 90)
	text := []rune(input)
	got := Sentences(text)
	if len(got) < 3 {
		t.Fatalf("got %d pieces, want at least 3", len(got))
	}
	for i, s := range got {
		if s.End-s.Start > 400 {
			t.Errorf("piece %d has length %d, want <= 400", i, s.End-s.Start)
		}
		if Clean(text, s.Start, s.End) == "" {
			t.Errorf("piece %d is empty", i)
		}
	}
}

func TestCleanJoinedWord(t *testing.T) {
	text := []rune("as entra\x02\r\nnhas verdes")
	if got := Clean(text, 0, len(text)); got != "as entranhas verdes" {
		t.Errorf("got %q", got)
	}
	text = []rune("as entra\x02nhas")
	if got := Clean(text, 0, len(text)); got != "as entranhas" {
		t.Errorf("got %q", got)
	}
	text = []rune("a\u00a0 b\x00c  d")
	if got := Clean(text, 0, len(text)); got != "a bc d" {
		t.Errorf("got %q", got)
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := []struct {
		lang   string
		sample string
	}{
		{"pt", strings.Repeat("não que de uma um os as do da dos das em no na com para se é você ao mas foi isso ", 2)},
		{"es", strings.Repeat("el los las que de una un del en con para por es pero se al lo como ", 2)},
		{"en", strings.Repeat("the and of to a in is that it was for with as his he ", 2)},
		{"fr", strings.Repeat("le la les de des et un une est que pas je il dans pour ", 2)},
		{"de", strings.Repeat("der die das und ist nicht ein eine zu den mit sich auf für ", 2)},
		{"it", strings.Repeat("il lo la gli le di che è e un una non per con del della ", 2)},
		{"", ""},
		{"", "the and of to a in is that it"},
	}
	for _, tc := range cases {
		if got := DetectLanguage(tc.sample); got != tc.lang {
			t.Errorf("DetectLanguage(%q...) = %q, want %q", firstWords(tc.sample, 5), got, tc.lang)
		}
	}
}

func firstWords(s string, n int) string {
	fields := strings.Fields(s)
	if len(fields) > n {
		fields = fields[:n]
	}
	return strings.Join(fields, " ")
}

func TestVoiceFor(t *testing.T) {
	cases := map[string]string{
		"pt":    "pt-br",
		"pt-BR": "pt-br",
		"pt_BR": "pt-br",
		"PT-br": "pt-br",
		"pt-PT": "pt",
		"en":    "en-us",
		"en-US": "en-us",
		"en-GB": "en-gb",
		"es":    "es",
		"fr":    "fr",
		"de":    "de",
		"it":    "it",
		"xx":    "en-us",
		"":      "en-us",
	}
	for lang, want := range cases {
		if got := VoiceFor(lang); got != want {
			t.Errorf("VoiceFor(%q) = %q, want %q", lang, got, want)
		}
	}
}

func TestOneLetterWordEndsSentence(t *testing.T) {
	text := []rune("Isso é. Depois veio a outra. Era a. Fim.")
	got := Sentences(text)
	if len(got) != 4 {
		var parts []string
		for _, s := range got {
			parts = append(parts, Clean(text, s.Start, s.End))
		}
		t.Fatalf("got %d sentences %q, want 4", len(got), parts)
	}
}
