package reflow

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCacheRoundTripAndStaleKeys(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	file := filepath.Join(t.TempDir(), "book.pdf")
	if err := os.WriteFile(file, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCache(file); ok {
		t.Fatal("hit before anything was saved")
	}
	an := Analysis{
		Blocks:   []Block{{Kind: Heading, Text: "Capítulo I", Spans: []Span{{Page: 3, Start: 0, End: 10}}}},
		Chapters: []Chapter{{Title: "Capítulo I", Page: 3, Num: "I"}},
	}
	if err := SaveCache(file, an); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadCache(file)
	if !ok || len(got.Blocks) != 1 || got.Blocks[0].Text != "Capítulo I" || got.Blocks[0].Spans[0].Page != 3 || got.Chapters[0].Num != "I" {
		t.Fatalf("LoadCache = %+v, %v; want what was saved", got, ok)
	}

	// Another file with the same size and time is not this one.
	other := filepath.Join(filepath.Dir(file), "other.pdf")
	os.WriteFile(other, []byte("v1"), 0o644)
	st, _ := os.Stat(file)
	os.Chtimes(other, st.ModTime(), st.ModTime())
	if _, ok := LoadCache(other); ok {
		t.Error("another file hit this file's cache")
	}

	// A changed file misses, and saving it drops the old version's entry.
	later := st.ModTime().Add(time.Minute)
	os.Chtimes(file, later, later)
	if _, ok := LoadCache(file); ok {
		t.Error("a file with a new modification time hit the old analysis")
	}
	if err := SaveCache(file, an); err != nil {
		t.Fatal(err)
	}
	if old, _ := filepath.Glob(filepath.Join(CacheDir(), cacheKey(file)+"-*")); len(old) != 1 {
		t.Errorf("%d cache files for one book, want 1 (the current version)", len(old))
	}

	DropCache(file)
	if _, ok := LoadCache(file); ok {
		t.Error("hit after DropCache")
	}
}

// TestCacheVersionMisses: an analysis written by another format version
// is not read, even at the current key's path.
func TestCacheVersionMisses(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	file := filepath.Join(t.TempDir(), "book.pdf")
	os.WriteFile(file, []byte("v1"), 0o644)
	if err := SaveCache(file, Analysis{Blocks: []Block{{Text: "x"}}}); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(file)
	path := cachePath(file, st.Size(), st.ModTime())
	c := cacheFile{CacheVersion - 1, file, st.Size(), st.ModTime().UnixNano(), Analysis{}}
	if err := writeCacheFile(path, &c); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCache(file); ok {
		t.Error("an analysis from an older format version was used")
	}
	os.WriteFile(path, []byte("not gzip"), 0o644)
	if _, ok := LoadCache(file); ok {
		t.Error("a damaged cache file was used")
	}
}
