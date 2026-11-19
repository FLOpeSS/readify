// Package covers creates and caches small cover thumbnails of books.
//
// Thumbnails are PNG files in $XDG_CACHE_HOME/pdfreader/covers, named after
// the book's path, size and modification time, so an edited file gets a new
// cover automatically and stale ones are simply never read again.
package covers

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/sneto/reader/internal/pdf"
)

// Width is the thumbnail width in pixels (enough for a sharp grid card on
// a 2x display).
const Width = 320

// Dir returns the cache directory.
func Dir() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, ".cache")
		} else {
			base = os.TempDir()
		}
	}
	return filepath.Join(base, "pdfreader", "covers")
}

// Path returns where the cover of the given file version is stored.
func Path(file string, size int64, mod time.Time) string {
	h := sha1.Sum(fmt.Appendf(nil, "%s\x00%d\x00%d", file, size, mod.Unix()))
	return filepath.Join(Dir(), hex.EncodeToString(h[:])+".png")
}

// Exists reports whether a cover is already cached.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Generate renders the first page of doc into a thumbnail at dst.
func Generate(doc *pdf.Document, dst string) error {
	s := doc.PageSize(0)
	dpi := float64(Width) / s.W * 72
	img, err := doc.Render(0, dpi, pdf.Crop{})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".cover-*")
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(tmp, img); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// Load decodes a cached cover.
func Load(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}
