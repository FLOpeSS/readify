package dict

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

type starDict struct {
	name          string
	idxPath       string
	data          io.ReaderAt
	sameType      string
	idxOffsetBits int
	wordCount     int

	once    sync.Once
	loadErr error
	entries []sdEntry
	byLower []int
	byFold  []int
}

type sdEntry struct {
	word   string
	offset uint64
	size   uint32
	lower  string
	fold   string
}

func (d *starDict) Name() string { return d.name }

func (d *starDict) Online() bool { return false }

func (d *starDict) Lookup(ctx context.Context, word, lang string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := d.load(); err != nil {
		return nil, err
	}
	if word == "" || len(d.entries) == 0 {
		return nil, nil
	}

	key := strings.ToLower(word)
	matches := findMatches(d.entries, d.byLower, func(e *sdEntry) string { return e.lower }, key)
	if len(matches) == 0 {
		key = foldKey(word)
		matches = findMatches(d.entries, d.byFold, func(e *sdEntry) string { return e.fold }, key)
	}
	if len(matches) == 0 {
		return nil, nil
	}

	var out []Entry
	var lastErr error
	for _, index := range matches {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := &d.entries[index]
		record, err := d.readData(entry)
		if err != nil {
			lastErr = err
			continue
		}
		parsed := parseStarDictEntry(d.name, d.sameType, entry.word, record)
		if len(parsed.Definitions) == 0 {
			continue
		}
		out = append(out, parsed)
	}
	if len(out) > 0 {
		return out, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

func (d *starDict) load() error {
	d.once.Do(func() {
		d.entries, d.loadErr = d.readIndex()
		if d.loadErr != nil {
			return
		}
		d.byLower = make([]int, len(d.entries))
		d.byFold = make([]int, len(d.entries))
		for i := range d.entries {
			d.byLower[i] = i
			d.byFold[i] = i
		}
		sort.SliceStable(d.byLower, func(i, j int) bool {
			a, b := &d.entries[d.byLower[i]], &d.entries[d.byLower[j]]
			if a.lower != b.lower {
				return a.lower < b.lower
			}
			if a.word != b.word {
				return a.word < b.word
			}
			return a.offset < b.offset
		})
		sort.SliceStable(d.byFold, func(i, j int) bool {
			a, b := &d.entries[d.byFold[i]], &d.entries[d.byFold[j]]
			if a.fold != b.fold {
				return a.fold < b.fold
			}
			if a.lower != b.lower {
				return a.lower < b.lower
			}
			if a.word != b.word {
				return a.word < b.word
			}
			return a.offset < b.offset
		})
	})
	return d.loadErr
}

func (d *starDict) readIndex() ([]sdEntry, error) {
	data, err := readIndexFile(d.idxPath)
	if err != nil {
		return nil, err
	}

	offsetSize := 4
	if d.idxOffsetBits == 64 {
		offsetSize = 8
	}

	capHint := d.wordCount
	if capHint < 0 || capHint > len(data)/5 {
		capHint = len(data) / 5
	}
	entries := make([]sdEntry, 0, capHint)

	pos := 0
	for pos < len(data) {
		n := bytes.IndexByte(data[pos:], 0)
		if n < 0 {
			return nil, fmt.Errorf("stardict: truncated word at index offset %d", pos)
		}
		word := string(data[pos : pos+n])
		pos += n + 1
		if pos+offsetSize+4 > len(data) {
			return nil, fmt.Errorf("stardict: truncated index record for %q", word)
		}

		var offset uint64
		if offsetSize == 8 {
			offset = binary.LittleEndian.Uint64(data[pos:])
		} else {
			offset = uint64(binary.LittleEndian.Uint32(data[pos:]))
		}
		pos += offsetSize
		size := binary.LittleEndian.Uint32(data[pos:])
		pos += 4

		entries = append(entries, sdEntry{
			word:   word,
			offset: offset,
			size:   size,
			lower:  strings.ToLower(word),
			fold:   foldKey(word),
		})
	}

	if len(entries) == 0 && d.wordCount > 0 {
		return nil, fmt.Errorf("stardict: index %s has no entries", d.idxPath)
	}
	return entries, nil
}

func readIndexFile(path string) ([]byte, error) {
	if !strings.HasSuffix(strings.ToLower(path), ".gz") {
		return os.ReadFile(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func (d *starDict) readData(entry *sdEntry) ([]byte, error) {
	if entry.size == 0 {
		return nil, nil
	}
	buf := make([]byte, int(entry.size))
	n, err := d.data.ReadAt(buf, int64(entry.offset))
	if err != nil && !(err == io.EOF && n == len(buf)) {
		return nil, fmt.Errorf("stardict: read %q: %w", entry.word, err)
	}
	return buf[:n], nil
}

func findMatches(entries []sdEntry, sorted []int, keyOf func(*sdEntry) string, key string) []int {
	i := sort.Search(len(sorted), func(i int) bool {
		return keyOf(&entries[sorted[i]]) >= key
	})
	var out []int
	for ; i < len(sorted); i++ {
		entry := &entries[sorted[i]]
		if keyOf(entry) != key {
			break
		}
		out = append(out, sorted[i])
	}
	return out
}

// LoadStarDicts finds and opens StarDict dictionaries below dirs.
func LoadStarDicts(dirs []string) ([]Dictionary, []error) {
	var dictionaries []Dictionary
	var errs []error
	seen := make(map[string]bool)

	for _, dir := range dirs {
		for _, ifoPath := range findIfos(dir) {
			if seen[ifoPath] {
				continue
			}
			seen[ifoPath] = true
			d, err := openStarDict(ifoPath)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", ifoPath, err))
				continue
			}
			dictionaries = append(dictionaries, d)
		}
	}
	return dictionaries, errs
}

func findIfos(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path == dir {
				return nil
			}
			rel, relErr := filepath.Rel(dir, path)
			if relErr == nil && strings.ContainsRune(rel, filepath.Separator) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".ifo") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

type ifoInfo struct {
	bookname      string
	sameType      string
	wordCount     int
	idxOffsetBits int
}

func openStarDict(ifoPath string) (*starDict, error) {
	info, err := parseIfo(ifoPath)
	if err != nil {
		return nil, err
	}

	base := strings.TrimSuffix(ifoPath, filepath.Ext(ifoPath))
	idxPath, ok := firstFile(base+".idx", base+".idx.gz")
	if !ok {
		return nil, fmt.Errorf("missing .idx or .idx.gz")
	}
	dataPath, ok := firstFile(base+".dict", base+".dict.dz")
	if !ok {
		return nil, fmt.Errorf("missing .dict or .dict.dz")
	}

	var data io.ReaderAt
	if strings.HasSuffix(strings.ToLower(dataPath), ".dz") {
		f, err := os.Open(dataPath)
		if err != nil {
			return nil, err
		}
		dz, err := newDictzipReader(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		data = dz
	} else {
		f, err := os.Open(dataPath)
		if err != nil {
			return nil, err
		}
		data = f
	}

	return &starDict{
		name:          info.bookname,
		idxPath:       idxPath,
		data:          data,
		sameType:      info.sameType,
		idxOffsetBits: info.idxOffsetBits,
		wordCount:     info.wordCount,
	}, nil
}

func firstFile(paths ...string) (string, bool) {
	for _, path := range paths {
		st, err := os.Stat(path)
		if err == nil && !st.IsDir() {
			return path, true
		}
	}
	return "", false
}

func parseIfo(path string) (*ifoInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info := &ifoInfo{idxOffsetBits: 32}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	first := true

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if first {
			first = false
			if !strings.Contains(line, "=") {
				continue
			}
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') ||
				(value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		switch key {
		case "bookname":
			info.bookname = value
		case "sametypesequence":
			info.sameType = value
		case "wordcount":
			if n, err := strconv.Atoi(value); err == nil {
				info.wordCount = n
			}
		case "idxoffsetbits":
			n, err := strconv.Atoi(value)
			if err != nil || (n != 32 && n != 64) {
				return nil, fmt.Errorf("invalid idxoffsetbits %q", value)
			}
			info.idxOffsetBits = n
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if info.bookname == "" {
		return nil, fmt.Errorf("missing bookname")
	}
	return info, nil
}

func parseStarDictEntry(source, sameType, word string, record []byte) Entry {
	var definitions []string
	phonetic := ""

	addField := func(kind rune, data []byte) {
		switch kind {
		case 'm':
			definitions = append(definitions, splitDefinitions(string(data))...)
		case 'g', 'h':
			definitions = append(definitions, splitMarkup(string(data))...)
		case 'x':
			definitions = append(definitions, splitXDXF(string(data))...)
		case 't':
			if p := collapseSpace(stripMarkup(string(data))); p != "" {
				phonetic = p
			}
		}
	}

	if sameType != "" {
		pos := 0
		for _, kind := range sameType {
			data, next, ok := readField(record, pos, unicode.IsUpper(kind))
			if !ok {
				break
			}
			pos = next
			addField(kind, data)
		}
	} else {
		pos := 0
		for pos < len(record) {
			kind := rune(record[pos])
			pos++
			data, next, ok := readField(record, pos, unicode.IsUpper(kind))
			if !ok {
				break
			}
			pos = next
			addField(kind, data)
		}
	}

	if phonetic != "" {
		if strings.HasPrefix(phonetic, "[") && strings.HasSuffix(phonetic, "]") {
			phonetic = strings.TrimSpace(phonetic[1 : len(phonetic)-1])
		}
		definitions = append([]string{"[" + phonetic + "]"}, definitions...)
	}
	if len(definitions) > 8 {
		definitions = definitions[:8]
	}

	return Entry{
		Word:        word,
		Source:      source,
		Definitions: definitions,
	}
}

func readField(record []byte, pos int, upper bool) ([]byte, int, bool) {
	if pos < 0 || pos > len(record) {
		return nil, pos, false
	}
	if upper {
		if pos+4 > len(record) {
			return nil, pos, false
		}
		n := int(binary.LittleEndian.Uint32(record[pos:]))
		pos += 4
		if n < 0 || n > len(record)-pos {
			return nil, pos, false
		}
		return record[pos : pos+n], pos + n, true
	}
	i := bytes.IndexByte(record[pos:], 0)
	if i < 0 {
		return record[pos:], len(record), true
	}
	return record[pos : pos+i], pos + i + 1, true
}
