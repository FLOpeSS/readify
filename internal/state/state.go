// Package state persists per-book reading positions and app preferences as
// JSON.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// BookState records a reading position for a single book.
type BookState struct {
	Page       int         `json:"page"`            // page at the top edge of the view (the scroll anchor, with Offset)
	Shown      int         `json:"shown,omitempty"` // page the reader showed as current, 1-based (0 = not recorded)
	Offset     float64     `json:"offset"`
	Zoom       float64     `json:"zoom"`
	Crop       bool        `json:"crop"`
	Spread     bool        `json:"spread,omitempty"`    // two pages side by side
	Reflow     bool        `json:"reflow,omitempty"`    // reading in reflow mode
	ReflowAt   int         `json:"reflowAt,omitempty"`  // first visible reflow block
	ReflowOff  int         `json:"reflowOff,omitempty"` // pixels scrolled into it
	PaceSPP    float64     `json:"paceSpp,omitempty"`   // learned reading pace (seconds per page)
	PaceN      int         `json:"paceN,omitempty"`     // samples behind it
	PageCount  int         `json:"pageCount"`
	ScanNotice bool        `json:"scanNotice,omitempty"` // the "text from a scan" notice was dismissed
	Typo       *Typography `json:"typo,omitempty"`       // this book's Reflow text settings
	Title      string      `json:"title"`
	LastOpened time.Time   `json:"lastOpened"`
}

// Prefs holds application preferences.
type Prefs struct {
	Theme   int  `json:"theme"`
	TOCOpen bool `json:"tocOpen"`
	// SpeechRate is the read-aloud speed (1.0 = normal; 0 = not set).
	SpeechRate float64 `json:"speechRate,omitempty"`
	// Reflow mode text settings (0 = default).
	ReflowSize  float64 `json:"reflowSize,omitempty"`  // font size in sp
	ReflowLine  float64 `json:"reflowLine,omitempty"`  // line height multiplier
	ReflowWidth float64 `json:"reflowWidth,omitempty"` // column width in dp
	ReflowSans  bool    `json:"reflowSans,omitempty"`
	// ReflowMeasure is the column width in characters (it replaces
	// ReflowWidth, kept to carry an old choice over).
	ReflowMeasure float64 `json:"reflowMeasure,omitempty"`
	ReflowIndent  bool    `json:"reflowIndent,omitempty"` // first-line indents, no space between paragraphs
	ReflowJustify bool    `json:"reflowJustify,omitempty"`
	ReflowHyphens bool    `json:"reflowHyphens,omitempty"` // break words at line ends
	// HighlightColor is the last highlight color picked (H uses it).
	HighlightColor int `json:"highlightColor,omitempty"`
}

// Typography is how Reflow sets a book's text. Each book keeps its own,
// and a book read for the first time starts from the last one used.
type Typography struct {
	Size    float64 `json:"size,omitempty"`    // sp
	Line    float64 `json:"line,omitempty"`    // line height multiplier
	Measure float64 `json:"measure,omitempty"` // column width in characters
	Sans    bool    `json:"sans,omitempty"`
	Indent  bool    `json:"indent,omitempty"`
	Justify bool    `json:"justify,omitempty"`
	Hyphens bool    `json:"hyphens,omitempty"`
}

// RecentEntry is a book state paired with its on-disk path.
type RecentEntry struct {
	Path string
	BookState
}

// fileFormat is the on-disk JSON layout of the store.
type fileFormat struct {
	Books map[string]BookState `json:"books"`
	Prefs Prefs                `json:"prefs"`
}

// maxBooks caps the number of stored book states.
const maxBooks = 500

// Store persists book states and preferences. It is safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	path  string
	books map[string]BookState
	prefs Prefs
}

// DefaultPath returns the default location of the state file.
func DefaultPath() string {
	dir, err := os.UserConfigDir()
	if err == nil {
		return filepath.Join(dir, "pdfreader", "state.json")
	}
	home, err := os.UserHomeDir()
	if err == nil {
		return filepath.Join(home, ".config", "pdfreader", "state.json")
	}
	return filepath.Join(".config", "pdfreader", "state.json")
}

// Load reads the store at path. A missing file yields an empty store and a
// nil error; corrupt JSON yields an empty store and a non-nil error.
func Load(path string) (*Store, error) {
	s := &Store{path: path, books: make(map[string]BookState)}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	var ff fileFormat
	if err := json.Unmarshal(data, &ff); err != nil {
		return s, err
	}
	if ff.Books != nil {
		s.books = ff.Books
	}
	s.prefs = ff.Prefs
	return s, nil
}

// key returns the canonical key for a PDF path.
func key(pdfPath string) string {
	abs, err := filepath.Abs(pdfPath)
	if err != nil {
		abs = pdfPath
	}
	return filepath.Clean(abs)
}

// Book returns the stored state for pdfPath and whether it exists.
func (s *Store) Book(pdfPath string) (BookState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.books[key(pdfPath)]
	return b, ok
}

// SetBook stores the state for pdfPath.
func (s *Store) SetBook(pdfPath string, b BookState) {
	s.mu.Lock()
	s.books[key(pdfPath)] = b
	s.mu.Unlock()
}

// Prefs returns the stored preferences.
func (s *Store) Prefs() Prefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prefs
}

// SetPrefs stores the preferences.
func (s *Store) SetPrefs(p Prefs) {
	s.mu.Lock()
	s.prefs = p
	s.mu.Unlock()
}

// Recent returns up to n recent entries sorted by LastOpened descending,
// skipping files that no longer exist on disk.
func (s *Store) Recent(n int) []RecentEntry {
	s.mu.Lock()
	books := make(map[string]BookState, len(s.books))
	for k, v := range s.books {
		books[k] = v
	}
	s.mu.Unlock()

	entries := make([]RecentEntry, 0, len(books))
	for p, b := range books {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		entries = append(entries, RecentEntry{Path: p, BookState: b})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].LastOpened.After(entries[j].LastOpened)
	})
	if n <= 0 {
		return nil
	}
	if n < len(entries) {
		entries = entries[:n]
	}
	return entries
}

// Save writes the store to disk atomically. It creates the parent directory
// and caps the number of stored books, dropping the oldest by LastOpened.
func (s *Store) Save() error {
	s.mu.Lock()
	books := make(map[string]BookState, len(s.books))
	for k, v := range s.books {
		books[k] = v
	}
	prefs := s.prefs
	s.mu.Unlock()

	if len(books) > maxBooks {
		type kv struct {
			k string
			b BookState
		}
		list := make([]kv, 0, len(books))
		for k, v := range books {
			list = append(list, kv{k, v})
		}
		sort.Slice(list, func(i, j int) bool {
			return list[i].b.LastOpened.Before(list[j].b.LastOpened)
		})
		for i := 0; i < len(list)-maxBooks; i++ {
			delete(books, list[i].k)
		}
	}

	data, err := json.Marshal(fileFormat{Books: books, Prefs: prefs})
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

// CurrentPage is the 0-based page the reader showed as current: what the
// library reports as the place in the book. The scroll anchor (Page) is
// often the end of the page before, when a page starts just below the top.
func (b BookState) CurrentPage() int {
	if b.Shown > 0 {
		return b.Shown - 1
	}
	return b.Page
}
