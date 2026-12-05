// Package ocr makes scanned books searchable. It runs OCRmyPDF (which uses
// Tesseract) to write a copy of the PDF with an invisible text layer on top
// of the original page images. The original file is never modified; the
// reader opens the copy instead, so search, selection, highlights, read
// aloud and reflow all work on scans.
package ocr

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/sneto/reader/internal/pdf"
)

// InstallHint tells the user how to get OCR on Fedora.
const InstallHint = "sudo dnf install ocrmypdf tesseract tesseract-langpack-por"

// ErrNotInstalled means OCRmyPDF or Tesseract is missing.
var ErrNotInstalled = errors.New("OCR is not installed (" + InstallHint + ")")

// Dir is where searchable copies are stored.
func Dir() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "pdfreader", "ocr")
}

// CopyPath is where the searchable copy of a given file version goes. A
// changed file (size or modification time) gets a new copy.
func CopyPath(src string, size int64, mod time.Time) string {
	v := sha1.Sum(fmt.Appendf(nil, "%d\x00%d", size, mod.UnixNano()))
	return filepath.Join(Dir(), fileKey(src)+"-"+hex.EncodeToString(v[:8])+".pdf")
}

// fileKey identifies the original file; every version of it shares it.
func fileKey(src string) string {
	h := sha1.Sum([]byte(src))
	return hex.EncodeToString(h[:10])
}

// legacyCopyPath is how copies were named before versions shared a key.
func legacyCopyPath(src string, size int64, mod time.Time) string {
	h := sha1.Sum(fmt.Appendf(nil, "%s\x00%d\x00%d", src, size, mod.UnixNano()))
	return filepath.Join(Dir(), hex.EncodeToString(h[:])+".pdf")
}

// PruneOld removes searchable copies of older versions of src, keeping
// keep (the current copy). It returns how many files it removed.
func PruneOld(src, keep string) int {
	old, _ := filepath.Glob(filepath.Join(Dir(), fileKey(src)+"-*.pdf"))
	n := 0
	for _, p := range old {
		if p != keep && os.Remove(p) == nil {
			n++
		}
	}
	return n
}

// CopyFor returns the searchable copy of src if one exists.
func CopyFor(src string) (string, bool) {
	st, err := os.Stat(src)
	if err != nil {
		return "", false
	}
	for _, p := range []string{CopyPath(src, st.Size(), st.ModTime()), legacyCopyPath(src, st.Size(), st.ModTime())} {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
	}
	return "", false
}

// Languages returns the Tesseract language packs to use, best first:
// those among the reader's preferred languages that are installed.
func Languages() ([]string, error) {
	if _, err := exec.LookPath("ocrmypdf"); err != nil {
		return nil, ErrNotInstalled
	}
	out, err := exec.Command("tesseract", "--list-langs").CombinedOutput()
	if err != nil {
		return nil, ErrNotInstalled
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var langs []string
	for _, l := range []string{"por", "eng", "spa", "fra", "deu", "ita"} {
		if have[l] {
			langs = append(langs, l)
		}
	}
	if len(langs) == 0 {
		return nil, errors.New("no Tesseract language packs installed (" + InstallHint + ")")
	}
	// More languages make OCR slower and less accurate; two is plenty.
	return langs[:min(2, len(langs))], nil
}

// NeedsOCR reports whether a document looks scanned: most sampled pages
// have (almost) no text. It reads up to 8 pages spread over the book.
func NeedsOCR(doc *pdf.Document) bool {
	n := doc.PageCount()
	samples, empty := 0, 0
	step := max(1, n/8)
	for i := 0; i < n && samples < 8; i += step {
		l, err := doc.TextLayout(i)
		if err != nil {
			continue
		}
		samples++
		letters := 0
		for _, c := range l.Chars {
			if unicode.IsLetter(c.R) {
				letters++
			}
		}
		if letters < 20 {
			empty++
		}
	}
	return samples > 0 && empty*4 >= samples*3 // at least 75% empty
}

// Progress is told how many pages are done, each time one is.
type Progress func(done int)

// Run writes a searchable copy of src to dst. Pages that already have text
// are kept as they are. It can take minutes; cancel ctx to stop. progress
// may be nil.
func Run(ctx context.Context, src, dst string, langs []string, progress Progress) error {
	return run(ctx, src, dst, langs, "--skip-text", progress)
}

// Redo writes a copy of src to dst with every page read again from its
// image, replacing the text layer it came with. It is for scans whose
// pages are single images (see ScannedWithText): OCRmyPDF's --redo-ocr
// mistakes an old scanner's text layer for typeset text and keeps it, so
// the pages are rasterized and recognized anew (--force-ocr).
func Redo(ctx context.Context, src, dst string, langs []string, progress Progress) error {
	return run(ctx, src, dst, langs, "--force-ocr", progress)
}

func run(ctx context.Context, src, dst string, langs []string, mode string, progress Progress) error {
	bin, err := exec.LookPath("ocrmypdf")
	if err != nil {
		return ErrNotInstalled
	}
	if len(langs) == 0 {
		return errors.New("no OCR languages")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".part"
	defer os.Remove(tmp)
	// OCRmyPDF keeps page images in a temp dir; give it its own, removed
	// afterwards even when the run is cancelled.
	work, err := os.MkdirTemp(filepath.Dir(dst), "work-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	cmd := exec.CommandContext(ctx, bin,
		mode,                   // --skip-text: leave pages that have text alone
		"--output-type", "pdf", // no PDF/A conversion: faster, needs no Ghostscript
		"--optimize", "0", // keep the original images untouched
		"--jobs", fmt.Sprint(max(1, runtime.NumCPU()-1)),
		"--language", strings.Join(langs, "+"),
		"-v1", // logs each page as it is done (see pageLog)
		src, tmp)
	cmd.Env = append(os.Environ(), "TMPDIR="+work)
	// Run in its own process group and stop the whole group on cancel:
	// OCRmyPDF starts Tesseract/Ghostscript workers that would otherwise
	// keep running.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	log := &pageLog{progress: progress}
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ocrmypdf: %v: %s", err, log.last) // the last line is the useful one
	}
	// Make sure the data is on disk before the copy appears under its name.
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
