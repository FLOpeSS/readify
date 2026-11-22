// Package librarian keeps the library up to date in the background:
// it scans watched folders for new or changed PDFs, imports their metadata,
// generates cover thumbnails and indexes their text for search.
package librarian

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sneto/reader/internal/covers"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/ocr"
	"github.com/sneto/reader/internal/pdf"
)

// Status describes what the librarian is doing, for display.
type Status struct {
	Busy    bool
	Phase   string // "Scanning folders", "Adding books", "Making covers", "Indexing"
	Current string // title of the book being processed
	Done    int    // progress inside the phase (books, or pages while indexing)
	Total   int
}

// Librarian runs one background goroutine. All methods are safe for
// concurrent use.
type Librarian struct {
	db       *library.DB
	onChange func()

	mu         sync.Mutex
	status     Status
	lastNotify time.Time
	gen        uint64         // bumps whenever books change, so the UI knows to reload
	reindex    map[int64]bool // books whose text must be indexed again (e.g. after OCR)

	kick   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	done   sync.WaitGroup
}

// New starts the librarian. onChange is called (from its goroutine) when
// the status or the set of books changes; it must be cheap (e.g. invalidate
// the window).
func New(db *library.DB, onChange func()) *Librarian {
	ctx, cancel := context.WithCancel(context.Background())
	l := &Librarian{db: db, onChange: onChange, kick: make(chan struct{}, 1), ctx: ctx, cancel: cancel}
	l.done.Add(1)
	go l.loop()
	return l
}

// Close stops background work and waits for it to finish.
func (l *Librarian) Close() {
	l.cancel()
	l.done.Wait()
}

// Rescan asks for a new pass over folders, covers and the index.
func (l *Librarian) Rescan() {
	select {
	case l.kick <- struct{}{}:
	default: // a pass is already pending
	}
}

// Status returns the current status.
func (l *Librarian) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Generation changes whenever books were added or updated.
func (l *Librarian) Generation() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.gen
}

// AddFile adds (or refreshes) a single file in the library right away and
// schedules its cover and indexing. It opens the PDF, which takes a few
// milliseconds, so it may be called from the UI goroutine.
func (l *Librarian) AddFile(path string) (library.Book, error) {
	if err := l.db.Unexclude(path); err != nil {
		return library.Book{}, err
	}
	b, err := l.importFile(path, nil)
	if err == nil {
		l.Rescan()
	}
	return b, err
}

// AddOpen is AddFile for a document the caller already opened, so the
// file is not parsed twice. doc stays owned by the caller.
func (l *Librarian) AddOpen(path string, doc *pdf.Document) (library.Book, error) {
	if err := l.db.Unexclude(path); err != nil {
		return library.Book{}, err
	}
	b, err := l.importFile(path, doc)
	if err == nil {
		l.Rescan()
	}
	return b, err
}

func (l *Librarian) setStatus(s Status, force bool) {
	l.mu.Lock()
	l.status = s
	notify := force || time.Since(l.lastNotify) > 100*time.Millisecond
	if notify {
		l.lastNotify = time.Now()
	}
	l.mu.Unlock()
	if notify {
		l.onChange()
	}
}

func (l *Librarian) changed() {
	l.mu.Lock()
	l.gen++
	l.mu.Unlock()
	l.onChange()
}

func (l *Librarian) loop() {
	defer l.done.Done()
	for {
		l.pass()
		l.setStatus(Status{}, true)
		select {
		case <-l.kick:
		case <-l.ctx.Done():
			return
		}
	}
}

func (l *Librarian) stopped() bool { return l.ctx.Err() != nil }

// pass does one full round of work. Each step tolerates broken files.
func (l *Librarian) pass() {
	// 1. Folders -> new or changed files.
	folders, err := l.db.Folders()
	if err != nil {
		log.Printf("librarian: folders: %v", err)
	}
	var todo []string
	for i, dir := range folders {
		if l.stopped() {
			return
		}
		l.setStatus(Status{Busy: true, Phase: "Scanning folders", Current: dir, Done: i, Total: len(folders)}, false)
		paths, err := library.ScanFolder(dir)
		if err != nil {
			log.Printf("librarian: scan %s: %v", dir, err)
			continue
		}
		for _, p := range paths {
			if l.needsImport(p) {
				todo = append(todo, p)
			}
		}
	}
	for i, p := range todo {
		if l.stopped() {
			return
		}
		l.setStatus(Status{Busy: true, Phase: "Adding books", Current: filepath.Base(p), Done: i, Total: len(todo)}, false)
		if _, err := l.importFile(p, nil); err != nil {
			log.Printf("librarian: import %s: %v", p, err)
		}
	}

	// 2. Covers for every book that lacks one.
	books, err := l.db.Books(library.Query{Sort: library.SortRecent})
	if err != nil {
		log.Printf("librarian: books: %v", err)
	}
	var noCover []library.Book
	for _, b := range books {
		if !covers.Exists(covers.Path(b.Path, b.Size, b.ModTime)) {
			noCover = append(noCover, b)
		}
	}
	for i, b := range noCover {
		if l.stopped() {
			return
		}
		l.setStatus(Status{Busy: true, Phase: "Making covers", Current: b.Title, Done: i, Total: len(noCover)}, false)
		if err := l.makeCover(b); err != nil {
			log.Printf("librarian: cover %s: %v", b.Path, err)
			continue
		}
		l.changed()
	}

	// 3. Full-text index: books asked for explicitly first (just OCR'd),
	// then all books never indexed.
	l.mu.Lock()
	again := l.reindex
	l.reindex = nil
	l.mu.Unlock()
	for id := range again {
		if l.stopped() {
			return
		}
		if b, err := l.db.Get(id); err == nil {
			if err := l.index(b); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("librarian: reindex %s: %v", b.Path, err)
			}
		}
	}
	pending, err := l.db.NeedsIndex()
	if err != nil {
		log.Printf("librarian: needs index: %v", err)
	}
	for _, b := range pending {
		if l.stopped() {
			return
		}
		if err := l.index(b); err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			log.Printf("librarian: index %s: %v", b.Path, err)
		}
	}
}

func (l *Librarian) needsImport(path string) bool {
	excluded, err := l.db.Excluded(path)
	if err != nil {
		log.Printf("librarian: excluded %s: %v", path, err)
		return false
	}
	if excluded {
		return false
	}
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	b, ok, err := l.db.ByPath(path)
	if err != nil || !ok {
		return err == nil
	}
	return b.Size != st.Size() || b.ModTime.Unix() != st.ModTime().Unix()
}

// importFile reads metadata and upserts the book. When the file is
// unchanged since the last import, it returns the stored book.
// doc may be an already-open document of path, or nil.
func (l *Librarian) importFile(path string, doc *pdf.Document) (library.Book, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	st, err := os.Stat(path)
	if err != nil {
		return library.Book{}, err
	}
	if b, ok, err := l.db.ByPath(path); err == nil && ok &&
		b.Size == st.Size() && b.ModTime.Unix() == st.ModTime().Unix() {
		return b, nil
	}
	if doc == nil {
		d, err := pdf.Open(path)
		if err != nil {
			return library.Book{}, err
		}
		defer d.Close()
		doc = d
	}
	b := library.Book{
		Path:    path,
		Title:   BookTitle(doc.Title, path),
		Author:  doc.Author,
		Pages:   doc.PageCount(),
		Size:    st.Size(),
		ModTime: st.ModTime().Truncate(time.Second),
	}
	id, err := l.db.Upsert(b)
	if err != nil {
		return library.Book{}, err
	}
	l.changed()
	return l.db.Get(id)
}

func (l *Librarian) makeCover(b library.Book) error {
	doc, err := pdf.Open(b.Path)
	if err != nil {
		return err
	}
	defer doc.Close()
	return covers.Generate(doc, covers.Path(b.Path, b.Size, b.ModTime))
}

// Reindex indexes a book's text again in the background, e.g. after a
// searchable copy was made with OCR.
func (l *Librarian) Reindex(id int64) {
	// Recorded in the database (not only in memory), so a quit or crash
	// before the indexer gets to it doesn't leave the book unsearchable.
	if err := l.db.ResetIndex(id); err != nil {
		log.Printf("librarian: reindex %d: %v", id, err)
		l.mu.Lock()
		if l.reindex == nil {
			l.reindex = map[int64]bool{}
		}
		l.reindex[id] = true
		l.mu.Unlock()
	}
	l.Rescan()
}

func (l *Librarian) index(b library.Book) error {
	// Scanned books have their text in the OCR copy.
	src := b.Path
	if p, ok := ocr.CopyFor(b.Path); ok {
		src = p
	}
	doc, err := pdf.Open(src)
	if err != nil {
		return err
	}
	defer doc.Close()
	err = l.db.IndexBook(l.ctx, b.ID, doc, func(done, total int) {
		l.setStatus(Status{Busy: true, Phase: "Indexing", Current: b.Title, Done: done, Total: total}, done == total)
	})
	if err == nil {
		l.changed() // lets the UI notice the book became searchable
	}
	return err
}

// BookTitle picks a display title: the PDF's own title when it looks like a
// real one, otherwise the cleaned-up file name.
func BookTitle(meta, path string) string {
	t := strings.TrimSpace(meta)
	low := strings.ToLower(t)
	junk := t == "" || low == "untitled" || strings.HasPrefix(low, "microsoft word") ||
		strings.HasSuffix(low, ".doc") || strings.HasSuffix(low, ".docx") ||
		strings.HasSuffix(low, ".pdf") || strings.HasSuffix(low, ".indd") ||
		strings.HasSuffix(low, ".tex") || strings.HasSuffix(low, ".dvi")
	if !junk {
		return t
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	name = strings.NewReplacer("_", " ", "  ", " ").Replace(name)
	return CleanTitle(name)
}

// CleanTitle removes file-name noise from a title, such as a trailing
// " - PDF" or "(pdf)".
func CleanTitle(t string) string {
	t = strings.TrimSpace(t)
	for {
		low := strings.ToLower(t)
		cut := ""
		for _, suf := range []string{"(pdf)", "[pdf]", " pdf", "-pdf", "–pdf", "- pdf", "– pdf"} {
			if strings.HasSuffix(low, suf) && len(t) > len(suf)+3 {
				cut = suf
				break
			}
		}
		if cut == "" {
			return t
		}
		t = strings.TrimRight(strings.TrimSpace(t[:len(t)-len(cut)]), " -–")
	}
}

// SplitTitle reads "Title - Author Name - extra" file-name titles: when
// the second part looks like a person's name (2–4 capitalized words), it
// is returned as the author and the rest stays the title ("Gramática
// Latina · Com respostas"). Other titles come back unchanged.
func SplitTitle(t string) (title, author string) {
	parts := strings.Split(t, " - ")
	if len(parts) < 2 || len(parts) > 4 {
		return t, ""
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return t, ""
		}
	}
	if !looksLikeName(parts[1]) {
		return t, ""
	}
	rest := append([]string{parts[0]}, parts[2:]...)
	return strings.Join(rest, " · "), parts[1]
}

// looksLikeName: 2–4 words, each starting with a capital letter (particles
// like "de", "da", "van" allowed between them), letters only.
func looksLikeName(s string) bool {
	words := strings.Fields(s)
	if len(words) < 2 || len(words) > 5 {
		return false
	}
	switch strings.ToLower(words[0]) { // titles start with articles; names don't
	case "the", "a", "an", "o", "os", "as", "um", "uma", "el", "la", "los", "las", "le", "les", "der", "die", "das":
		return false
	}
	for _, w := range words {
		switch strings.ToLower(strings.Trim(w, ".")) {
		case "guide", "edition", "edição", "volume", "vol", "book", "livro", "complete", "completo",
			"introduction", "introdução", "manual", "handbook", "notes", "notas", "part", "parte":
			return false
		}
	}
	caps := 0
	for i, w := range words {
		for _, r := range w {
			if !unicode.IsLetter(r) && r != '.' && r != '\'' {
				return false
			}
		}
		r, _ := utf8.DecodeRuneInString(w)
		switch {
		case unicode.IsUpper(r):
			caps++
		case i > 0 && i < len(words)-1 && len(w) <= 3: // "de", "da", "van"
		default:
			return false
		}
	}
	return caps >= 2 && caps <= 4
}
