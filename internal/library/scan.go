package library

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// ScanFolder walks dir recursively and returns the absolute paths of *.pdf
// files (case-insensitive extension), sorted. It skips hidden files and
// directories (names starting with '.'), does not follow symlinked
// directories, and ignores permission errors on subdirectories.
func ScanFolder(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != dir {
				return fs.SkipDir
			}
			if path == dir {
				return err
			}
			return nil
		}
		if path != dir {
			name := d.Name()
			if strings.HasPrefix(name, ".") {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}
		// WalkDir never follows symlinks, so a symlink to a directory shows
		// up here as a non-directory entry and is simply ignored.
		if !d.Type().IsRegular() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".pdf") {
			abs := path
			if a, err := filepath.Abs(path); err == nil {
				abs = a
			}
			out = append(out, abs)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}
