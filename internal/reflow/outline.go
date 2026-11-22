package reflow

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chapter is one entry of a generated table of contents.
type Chapter struct {
	Title string
	Page  int // 0-based page where the heading is
	Depth int // 0 = top level

	Num  string // "3", "IV" for numbered chapters; "" for front/back matter
	Name string // the title without its number ("Dativo")
}

// candidate is a heading block that could be a contents entry.
type candidate struct {
	text string // whitespace collapsed, not yet title-cased
	page int
	pos  int // order in the book
}

// Outline builds a table of contents from the Heading blocks.
//
// Books number their chapters, so the first choice is a numbered series:
// "Capítulo IV", "Lição 3 Dativo", "7. O Delírio", "INTENÇÃO 5: ...". Each
// number is taken once, at its first page in reading order, which skips
// running headers repeating it and printed contents pages listing them.
// Front and back matter (preface, index...) is added around the series
// only when it reads cleanly. Without a series, headings that read like
// titles are used, one per page; when even those are too many or too
// noisy (a bad scan), there is no outline: none beats a wrong one.
func Outline(blocks []Block) []Chapter {
	var cands []candidate
	pages := 0
	for i, b := range blocks {
		if len(b.Spans) > 0 {
			pages = max(pages, b.Spans[len(b.Spans)-1].Page+1)
		}
		if b.Kind != Heading || len(b.Spans) == 0 {
			continue
		}
		t := strings.Join(strings.Fields(b.Text), " ")
		if t == "" || !hasLetter(t) || utf8.RuneCountInString(t) > 120 || hasLeaders(t) || strings.HasSuffix(t, ":") {
			continue
		}
		cands = append(cands, candidate{text: t, page: b.Spans[0].Page, pos: i})
	}
	if ch := seriesOutline(cands); len(ch) > 0 {
		return ch
	}
	return plainOutline(cands, pages)
}

// plainOutline is the outline of a book without numbered chapters.
func plainOutline(cands []candidate, pages int) []Chapter {
	pageSets := make(map[string]map[int]struct{})
	for _, c := range cands {
		if pageSets[c.text] == nil {
			pageSets[c.text] = make(map[int]struct{})
		}
		pageSets[c.text][c.page] = struct{}{}
	}
	var chapters []Chapter
	noisy := 0
	bare := false // the last entry is a bare "CHAPTER N"
	for _, c := range cands {
		if len(pageSets[c.text]) >= 3 { // a running header
			continue
		}
		if !readsAsTitle(c.text) {
			noisy++
			continue
		}
		if n := len(chapters); n > 0 && chapters[n-1].Page == c.page {
			// "CAPÍTULO I" with its title on the line below; anything
			// else on the same page is a subheading.
			if bare && !strings.Contains(chapters[n-1].Title, " — ") {
				chapters[n-1].Title += " — " + cleanTitle(c.text)
			}
			continue
		}
		chapters = append(chapters, Chapter{Title: cleanTitle(c.text), Page: c.page})
		it, isItem := parseSeries(c)
		bare = isItem && it.rest == ""
	}
	if len(chapters) < 2 {
		return nil
	}
	// A heading every few pages, most of them junk: the "headings" are
	// scan noise or table cells, not a structure worth showing.
	if len(chapters) > max(40, pages/3) || noisy > 2*len(chapters) {
		return nil
	}
	for i := range chapters {
		chapters[i].Depth = headingDepth(chapters[i].Title)
	}
	return chapters
}

// seriesItem is a heading that numbers a chapter.
type seriesItem struct {
	candidate
	key  string // folded first word, or "#" for "7. Title"
	word string // the first word as printed
	num  int
	rest string // the title after the number
}

// chapterWords are the words books put before chapter numbers (folded:
// lower case, no accents).
var chapterWords = []string{
	"capitulo", "chapter", "licao", "lesson", "leccion", "lecon", "chapitre",
	"kapitel", "parte", "part", "livro", "book", "unidade", "unit", "tema",
	"secao", "section", "seccion", "aula", "modulo", "module", "canto", "ato", "act",
}

func seriesOutline(cands []candidate) []Chapter {
	var items []seriesItem
	byKey := map[string]map[int]bool{}
	for _, c := range cands {
		it, ok := parseSeries(c)
		if !ok {
			continue
		}
		items = append(items, it)
		if byKey[it.key] == nil {
			byKey[it.key] = map[int]bool{}
		}
		byKey[it.key][it.num] = true
	}
	// Pick the series: a chapter word wins (lessons over the exercises in
	// them), otherwise the longest one.
	best, bestN, bestWord := "", 0, false
	for k, nums := range byKey {
		isWord := k != "#" && slices.Contains(chapterWords, k)
		if len(nums) < 4 {
			continue
		}
		if (isWord && !bestWord) || (isWord == bestWord && len(nums) > bestN) {
			best, bestN, bestWord = k, len(nums), isWord
		}
	}
	if best == "" || (!bestWord && bestN < 5) {
		return nil
	}

	// Pages listing many numbers are printed contents or index pages.
	perPage := map[int]map[int]bool{}
	for _, it := range items {
		if it.key != best {
			continue
		}
		if perPage[it.page] == nil {
			perPage[it.page] = map[int]bool{}
		}
		perPage[it.page][it.num] = true
	}
	pagesOf := map[int][]seriesItem{}
	var nums []int
	for _, it := range items {
		if it.key != best || len(perPage[it.page]) >= 4 {
			continue
		}
		if _, ok := pagesOf[it.num]; !ok {
			nums = append(nums, it.num)
		}
		pagesOf[it.num] = append(pagesOf[it.num], it)
	}
	slices.Sort(nums)

	// Number by number, the first page not before the previous chapter's.
	var chosen []seriesItem
	prevPage := -1
	for _, n := range nums {
		var pick *seriesItem
		for i := range pagesOf[n] {
			it := &pagesOf[n][i]
			if it.page < prevPage {
				continue
			}
			if pick == nil || it.page < pick.page || (it.page == pick.page && titleNoise(it.rest) < titleNoise(pick.rest)) {
				pick = it
			}
		}
		if pick == nil {
			continue
		}
		chosen = append(chosen, *pick)
		prevPage = pick.page
	}
	if len(chosen) < 4 {
		return nil
	}

	word := displayWord(items, best)
	roman := 0
	for _, it := range chosen {
		if it.isRoman() {
			roman++
		}
	}
	numText := func(n int) string { // one style for the whole list
		if 2*roman > len(chosen) {
			return romanNumeral(n)
		}
		return strconv.Itoa(n)
	}
	var out []Chapter
	// Printed contents pages: they list the chapters (garbled or not).
	contents := map[int]bool{}
	for p, nums := range perPage {
		if len(nums) >= 4 {
			contents[p] = true
		}
	}
	for _, c := range cands {
		if f := strings.Fields(c.text); garbledChapterWord(f[0], best) {
			if _, isItem := parseSeries(c); !isItem {
				contents[c.page] = true
			}
		}
	}
	seen := map[string]bool{}
	addMatter := func(from, to int, back bool) {
		last := -1
		for _, c := range cands {
			if c.page < from || c.page >= to || c.page == last || contents[c.page] {
				continue
			}
			if _, isItem := parseSeries(c); isItem {
				continue
			}
			if !readsAsMatter(c.text) || digitCount(c.text) >= 4 {
				continue
			}
			if f := strings.Fields(c.text); garbledChapterWord(f[0], best) {
				continue // "Liçxo Irção": a garbled chapter word without its number
			}
			title := cleanTitle(c.text)
			if back {
				kind := backMatterKind(c.text)
				if kind == "" || seen[kind] {
					continue // the index's running header on each of its pages
				}
				seen[kind] = true
				if head, _, ok := strings.Cut(c.text, " - "); ok && utf8.RuneCountInString(head) >= 4 {
					title = cleanTitle(head) // "Índice - Os números indicam parágrafos..."
				}
			}
			out = append(out, Chapter{Title: title, Page: c.page})
			last = c.page
		}
	}
	addMatter(0, chosen[0].page, false)
	for _, it := range chosen {
		rest := it.rest
		if rest == "" {
			rest = followingTitle(cands, it.candidate)
		}
		var title, name string
		switch {
		case best == "#":
			name = cleanTitle(rest)
			title = fmt.Sprintf("%d. %s", it.num, name)
		case rest == "":
			title = fmt.Sprintf("%s %s", word, numText(it.num))
			name = title
		default:
			name = cleanTitle(rest)
			title = fmt.Sprintf("%s %s — %s", word, numText(it.num), name)
		}
		out = append(out, Chapter{Title: strings.TrimSpace(title), Page: it.page, Num: numText(it.num), Name: strings.TrimSpace(name)})
	}
	addMatter(chosen[len(chosen)-1].page+1, 1<<30, true)
	slices.SortStableFunc(out, func(a, b Chapter) int { return a.Page - b.Page })
	return out
}

// isRoman reports whether this heading wrote its number in Roman numerals.
func (it seriesItem) isRoman() bool {
	f := strings.Fields(it.text)
	return len(f) > 1 && isRomanWord(strings.TrimRight(f[1], ".:"))
}

// romanNumeral writes n (1..3999) in Roman numerals.
func romanNumeral(n int) string {
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

// parseSeries reads "Word N rest" or "N. rest".
func parseSeries(c candidate) (seriesItem, bool) {
	f := strings.Fields(c.text)
	if len(f) == 0 {
		return seriesItem{}, false
	}
	it := seriesItem{candidate: c}
	// "7. Title"
	if n, ok := strings.CutSuffix(f[0], "."); ok {
		if v, err := strconv.Atoi(n); err == nil && v > 0 && v < 1000 && len(f) > 1 && startsWithLetter(f[1]) {
			it.key, it.num, it.rest = "#", v, cleanRest(strings.Join(f[1:], " "))
			return it, true
		}
	}
	if len(f) < 2 {
		return seriesItem{}, false
	}
	key := fold(lettersOf(f[0]))
	if utf8.RuneCountInString(key) < 3 || !startsWithLetter(f[0]) {
		return seriesItem{}, false
	}
	n, ok := parseNumber(strings.TrimRight(f[1], ".:,"))
	if !ok {
		return seriesItem{}, false
	}
	for _, w := range chapterWords { // OCR: "LrçAo", "Liçxo" are still lessons
		if len(key) >= 5 && editDistance(key, w) == 1 {
			key = w
		}
	}
	it.key, it.word, it.num = key, f[0], n
	it.rest = cleanRest(strings.Join(f[2:], " "))
	return it, true
}

func parseNumber(s string) (int, bool) {
	if v, err := strconv.Atoi(s); err == nil {
		return v, v > 0 && v < 1000
	}
	if s == "" || len(s) > 7 || s != strings.ToUpper(s) || !isRomanWord(s) || lettersOf(s) != s {
		return 0, false
	}
	vals := map[rune]int{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'D': 500, 'M': 1000}
	total, prev := 0, 0
	for i := len(s) - 1; i >= 0; i-- {
		v := vals[rune(s[i])]
		if v < prev {
			total -= v
		} else {
			total += v
			prev = v
		}
	}
	return total, total > 0
}

// cleanRest trims what follows a chapter number: separators, references
// in parentheses ("(§ 26)", "(Exs. 9, 10)") and trailing page numbers.
func cleanRest(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	var f []string
	for _, w := range strings.Fields(b.String()) {
		if strings.Trim(w, "_~*•·.,;:'\"<>") == "" {
			continue // scan specks: "_", "_.", "•"
		}
		f = append(f, w)
	}
	for len(f) > 0 && !hasLetter(f[0]) && !startsWithDigitWord(f[0]) {
		f = f[1:]
	}
	for len(f) > 0 && isPlainNumber(f[0]) { // a page number before the title
		f = f[1:]
		for len(f) > 0 && !hasLetter(f[0]) {
			f = f[1:]
		}
	}
	// A page number or the chapter word again inside the title is a
	// running header that was read into the same line: stop there.
	for i := 1; i < len(f); i++ {
		if isPlainNumber(f[i]) || slices.Contains(chapterWords, fold(lettersOf(f[i]))) {
			f = f[:i]
			break
		}
	}
	f = leadingCapsRun(f)
	for len(f) > 0 && !hasLetter(f[len(f)-1]) {
		f = f[:len(f)-1]
	}
	out := strings.Join(f, " ")
	return strings.TrimSpace(strings.TrimLeft(out, "-–—:.·,_ "))
}

// leadingCapsRun keeps "OUTRAS PARTICULARIDADES DA ORAÇÃO" of "OUTRAS
// PARTICULARIDADES DA ORAÇÃO Ablativo absoluto": a title set in capitals
// followed by the start of the text.
func leadingCapsRun(f []string) []string {
	caps := 0
	for i, w := range f {
		l := lettersOf(w)
		if l == "" {
			continue
		}
		if l == strings.ToUpper(l) {
			caps++
			continue
		}
		if caps >= 2 && utf8.RuneCountInString(l) >= 3 {
			return f[:i]
		}
		return f
	}
	return f
}

func isPlainNumber(w string) bool {
	w = strings.Trim(w, ".,;:")
	if w == "" {
		return false
	}
	for _, r := range w {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func startsWithDigitWord(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.IsDigit(r) && hasLetter(w) || unicode.IsDigit(r) && strings.ContainsAny(w, ".'ºª")
}

// titleNoise scores how scan-damaged a title looks (lower is cleaner).
func titleNoise(s string) int {
	if s == "" {
		return 1000
	}
	n := 0
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsSpace(r) {
			n += 3
		}
	}
	return n + utf8.RuneCountInString(s)/10
}

// followingTitle is the heading right after a bare "CHAPTER IV" on the
// same page, which books often set on its own line below.
func followingTitle(cands []candidate, c candidate) string {
	for _, o := range cands {
		if o.pos <= c.pos || o.page != c.page {
			continue
		}
		if _, isItem := parseSeries(o); !isItem && readsAsTitle(o.text) {
			return o.text
		}
		break
	}
	return ""
}

// displayWord is the series word as the book spells it most often
// correctly ("Lição", from LIÇÃO / LiÇÃO / Lição).
func displayWord(items []seriesItem, key string) string {
	counts := map[string]int{}
	for _, it := range items {
		if it.key == key && fold(lettersOf(it.word)) == key {
			counts[capitalizeWord(lettersOf(it.word))]++
		}
	}
	best, n := "", 0
	for w, c := range counts {
		if c > n || (c == n && w < best) {
			best, n = w, c
		}
	}
	if best == "" {
		return capitalizeWord(key)
	}
	return best
}

// readsAsTitle rejects headings that are scan noise, list markers or
// fragments: "bcll", "b) c) d)", "/ Gramática", "denomina OBJETO...".
func readsAsTitle(s string) bool {
	first, _ := utf8.DecodeRuneInString(s)
	if !(unicode.IsUpper(first) || unicode.IsDigit(first) || strings.ContainsRune("\"“«¿¡'", first)) {
		return false
	}
	letters, other := 0, 0
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			letters++
		case !unicode.IsSpace(r):
			other++
		}
	}
	if letters < 2 || float64(letters) < 0.6*float64(letters+other) {
		return false
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "isbn") || strings.Contains(low, "copyright") || strings.ContainsRune(s, '©') {
		return false
	}
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) })
	short, voweless, long := 0, 0, 0
	for _, w := range words {
		n := utf8.RuneCountInString(w)
		switch {
		case n <= 2:
			short++
		default:
			long++
			if !hasVowel(w) {
				voweless++
			}
		}
	}
	if len(words) >= 2 && 2*short > len(words) {
		return false
	}
	return long == 0 || 2*voweless < long
}

// readsAsMatter is stricter, for front and back matter outside the
// numbered chapters: short, and with a real capitalized word in it.
func readsAsMatter(s string) bool {
	if !readsAsTitle(s) || utf8.RuneCountInString(s) > 80 {
		return false
	}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if r, _ := utf8.DecodeRuneInString(w); unicode.IsUpper(r) && utf8.RuneCountInString(w) >= 4 {
			return true
		}
	}
	return false
}

var backMatter = []string{
	"indice", "index", "bibliograf", "referencia", "references", "apendice", "appendix",
	"anexo", "glossar", "notas", "notes", "sobre o autor", "about the author", "posfacio",
	"afterword", "epilogo", "epilogue", "conclus", "agradecimento", "acknowledg", "respostas",
	"answers", "solucoes", "solutions", "vocabulario", "vocabulary", "sobre os",
}

// backMatterKind is the back-matter word s contains ("indice"), or "".
func backMatterKind(s string) string {
	f := fold(strings.ToLower(s))
	for _, w := range backMatter {
		if strings.Contains(f, w) {
			return w
		}
	}
	return ""
}

func digitCount(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// garbledChapterWord reports a word that is the series' chapter word,
// misread ("Liçxo" for "Lição").
func garbledChapterWord(w, key string) bool {
	l := fold(lettersOf(w))
	return key != "#" && utf8.RuneCountInString(l) >= 4 && editDistance(l, key) <= 1
}

func hasVowel(w string) bool {
	return strings.ContainsAny(fold(strings.ToLower(w)), "aeiouy")
}

func startsWithLetter(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r)
}

// fold lowercases and drops accents: "LIÇÃO" → "licao".
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'â', 'ã', 'ä', 'å':
			r = 'a'
		case 'é', 'è', 'ê', 'ë':
			r = 'e'
		case 'í', 'ì', 'î', 'ï':
			r = 'i'
		case 'ó', 'ò', 'ô', 'õ', 'ö':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ç':
			r = 'c'
		case 'ñ':
			r = 'n'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// hasLeaders reports dot leaders ("Title ....... 12", "quote......."):
// such lines are printed contents entries or pull-quotes, not headings.
func hasLeaders(s string) bool {
	run := 0
	for _, r := range s {
		switch r {
		case '.':
			run++
		case '…':
			run += 3
		default:
			run = 0
		}
		if run >= 4 {
			return true
		}
	}
	return false
}

func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return s
	}
	if !isAllCaps(s) {
		if !mostlyCaps(s) {
			return s
		}
		// "QUANTIDADE - Virgílio": soften the words set in capitals
		words := strings.Fields(s)
		first := true
		for i, w := range words {
			if l := lettersOf(w); utf8.RuneCountInString(l) >= 2 && l == strings.ToUpper(l) {
				words[i] = titleWord(w, first)
			}
			if hasLetter(w) {
				first = false
			}
		}
		return strings.Join(words, " ")
	}

	words := strings.Fields(s)
	first := true
	for i, w := range words {
		words[i] = titleWord(w, first)
		if hasLetter(w) {
			first = false
		}
	}
	return strings.Join(words, " ")
}

// isAllCaps reports text set in capitals; scans mix in a few lower-case
// misreadings ("LiÇÃO", "ABrA TlVO"), so 80% capitals is enough.
func isAllCaps(s string) bool {
	letters, upper := 0, 0
	for _, r := range s {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if unicode.IsUpper(r) {
			upper++
		}
	}
	return letters > 3 && upper*5 >= letters*4
}

func mostlyCaps(s string) bool {
	letters, upper := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	return letters > 3 && upper*2 >= letters
}

func titleWord(w string, first bool) string {
	if isRomanWord(w) {
		return w
	}
	core := strings.ToLower(lettersOf(w))
	if !first && isParticle(core) {
		return mapLetters(w, unicode.ToLower)
	}
	return capitalizeWord(w)
}

func capitalizeWord(w string) string {
	seen := false
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) {
			return r
		}
		if !seen {
			seen = true
			return unicode.ToUpper(r)
		}
		return unicode.ToLower(r)
	}, w)
}

func mapLetters(w string, f func(rune) rune) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return f(r)
		}
		return r
	}, w)
}

func lettersOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isRomanWord(w string) bool {
	letters := lettersOf(w)
	if letters == "" {
		return false
	}
	for _, r := range letters {
		if !strings.ContainsRune("IVXLCDM", r) {
			return false
		}
	}
	return true
}

func isParticle(s string) bool {
	switch s {
	case "de", "da", "do", "das", "dos", "e", "o", "a", "os", "as",
		"em", "no", "na", "of", "the", "and", "in", "on", "to":
		return true
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func headingDepth(title string) int {
	i := 0
	for i < len(title) && title[i] >= '0' && title[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0
	}

	dots := 0
	for i < len(title) && title[i] == '.' {
		if i+1 >= len(title) || title[i+1] < '0' || title[i+1] > '9' {
			break
		}
		dots++
		i += 2
		for i < len(title) && title[i] >= '0' && title[i] <= '9' {
			i++
		}
	}
	return dots
}
