package reflow

import (
	"compress/gzip"
	"crypto/sha1"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// CacheVersion is part of every cache key. Bump it when Build or Outline
// change what they return, so books are analyzed again.
const CacheVersion = 1

// Analysis is the text analysis of a whole book: what Build and Outline
// return. It is cached on disk per file version, since a long scan takes
// seconds to analyze.
type Analysis struct {
	Blocks   []Block
	Chapters []Chapter
}

// Analyze builds the blocks of pages and the contents they suggest.
func Analyze(pages []Page) Analysis {
	blocks := Build(pages)
	return Analysis{Blocks: blocks, Chapters: Outline(blocks)}
}

// cacheFile is what is stored: the analysis and the key it was made for.
type cacheFile struct {
	Version int
	File    string
	Size    int64
	Mod     int64
	Analysis
}

// CacheDir is where analyses are stored.
func CacheDir() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, ".cache")
		} else {
			base = os.TempDir()
		}
	}
	return filepath.Join(base, "pdfreader", "text")
}

// cacheKey identifies a file; every version of it shares it.
func cacheKey(file string) string {
	h := sha1.Sum([]byte(file))
	return hex.EncodeToString(h[:10])
}

// cachePath is where the analysis of one version of file goes.
func cachePath(file string, size int64, mod time.Time) string {
	v := sha1.Sum(fmt.Appendf(nil, "%d\x00%d\x00%d", size, mod.UnixNano(), CacheVersion))
	return filepath.Join(CacheDir(), cacheKey(file)+"-"+hex.EncodeToString(v[:8])+".gob.gz")
}

// LoadCache returns the cached analysis of file as it is now on disk. A
// changed file, or one analyzed by an older version, misses.
func LoadCache(file string) (Analysis, bool) {
	st, err := os.Stat(file)
	if err != nil {
		return Analysis{}, false
	}
	f, err := os.Open(cachePath(file, st.Size(), st.ModTime()))
	if err != nil {
		return Analysis{}, false
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return Analysis{}, false
	}
	var c cacheFile
	if gob.NewDecoder(zr).Decode(&c) != nil {
		return Analysis{}, false
	}
	if c.Version != CacheVersion || c.File != file || c.Size != st.Size() || c.Mod != st.ModTime().UnixNano() {
		return Analysis{}, false
	}
	return c.Analysis, true
}

// SaveCache stores the analysis of file as it is now on disk, replacing
// those of its older versions.
func SaveCache(file string, an Analysis) error {
	st, err := os.Stat(file)
	if err != nil {
		return err
	}
	dst := cachePath(file, st.Size(), st.ModTime())
	c := cacheFile{CacheVersion, file, st.Size(), st.ModTime().UnixNano(), an}
	if err := writeCacheFile(dst, &c); err != nil {
		return err
	}
	dropCache(file, dst)
	return nil
}

// writeCacheFile writes c to dst atomically.
func writeCacheFile(dst string, c *cacheFile) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "part-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	zw := gzip.NewWriter(tmp)
	err = gob.NewEncoder(zw).Encode(c)
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// DropCache removes every cached analysis of file (its text changed).
func DropCache(file string) { dropCache(file, "") }

func dropCache(file, keep string) {
	old, _ := filepath.Glob(filepath.Join(CacheDir(), cacheKey(file)+"-*.gob.gz"))
	for _, p := range old {
		if p != keep {
			os.Remove(p)
		}
	}
}
