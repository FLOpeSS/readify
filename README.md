# readify

A fast desktop PDF reader for books, written in Go with [Gio](https://gioui.org) and [PDFium](https://pdfium.googlesource.com/pdfium/).

## Build

Fedora dependencies (other distros: the same libraries under their names):

```
sudo dnf install golang gcc wayland-devel libX11-devel libxkbcommon-x11-devel \
    mesa-libEGL-devel libXcursor-devel vulkan-headers zenity espeak-ng pipewire-utils \
    ocrmypdf tesseract tesseract-langpack-por   # optional: OCR for scanned books
```

Then:

```
make build                        # downloads PDFium the first time
make run FILE=~/Books/book.pdf    # or just ./bin/readify to open your library
make test
```

Install it as the `readify` command (per user, no sudo: `~/.local/bin/readify`, its PDFium copy in `~/.local/lib/readify`, and an app-menu entry that can open PDFs):

```
make install      # then: readify   or   readify book.pdf
make uninstall    # removes the program; your library and notes stay
```

## Features

**Design**

- Quiet reading screen: an icon bar on top and progress at the bottom that fade away a few seconds after you stop moving the mouse, leaving only the page and a hairline progress bar
- One “Aa” panel for everything visual: theme, pages or reflowed text, zoom, crop, ruler, text size, font, spacing and column width
- Bottom bar: page box, progress track split at chapters (hover to see the page and chapter, click to jump) and time left in the chapter, learned from your own reading pace
- Toolbar buttons explain themselves and their shortcut when you rest the pointer on them; panels and menus open with a short animation (off when the desktop's Animations setting is off)
- Emoji in books display in reflow and search (monochrome Noto Emoji, bundled under the SIL Open Font License: `internal/ui/fonts/OFL.txt`)
- Contents generated from chapter headings for PDFs without a table of contents: numbered chapters (“Capítulo IV”, “Lição 3”, “7. O Delírio”) are found once each, in order, with running headers, printed contents pages and scan noise left out; preface, index and other front/back matter are kept when they read cleanly. When the headings are too noisy to trust, no list is shown rather than a wrong one
- The contents list reads like a book's: a column of chapter numbers, one line per chapter, and it opens at the chapter you are in
- Titles from file names like “Title - Author Name - extra” show the author separately
- Library home with “Continue reading” (tinted with the book's cover color), Reading now, a Highlights view across all books, and a theme picker; interface font Inter

**Library**

- Start screen with a cover grid, reading progress per book, sort by recent, title or date added
- Collections (right-click a book to add or remove it) and watched folders that are scanned for new PDFs
- Search across all books: matching titles plus every page where the words appear, with the matches highlighted; accents and case don't matter (`memorias` finds “Memórias”), the last word matches as a prefix, `"quotes"` for exact phrases
- Search inside the open book (Ctrl+F): a result opens with every match on the page outlined and the chosen one in view; Enter / Shift+Enter (or F3 / Shift+F3) step through the matches across pages, Esc clears the marks, and a result row shows “· 5” when its page has several
- Covers and the text index are built in the background (a 334-page novel takes under a second)

**Highlights and notes**

- Drag over text to select it (double-click selects a word, even one hyphenated across lines); dragging empty space pans
- Highlight in five colors, add a note, copy; click a highlight to recolor, edit its note or delete it
- Bookmarks (Ctrl+B) shown as a ribbon on the page
- Notes tab lists every highlight and bookmark; Export… writes them as Markdown grouped by chapter (works with Obsidian)
- Notes are kept per file and survive removing a book from the library

**Reflow and scanned books**

- Reflow mode (V or “Reflow”): the book's text re-laid out as one column in your font (serif or sans), size, line spacing and width, in the current theme. Paragraphs, chapter headings, dialogue and words hyphenated across lines are rebuilt from the page layout; running headers, page numbers and margin text are dropped. Switching back and forth keeps your place, and each book remembers its mode
- Reflow text can be justified and hyphenated (two switches in “Aa”). Lines are chosen for the whole paragraph at once, as TeX does, so spacing stays even, and a word's tail is never left alone on a paragraph's last line. Hyphenation uses TeX's patterns for Portuguese, English, Spanish, French, Italian and German, chosen by the book's detected language (patterns and their licences: `internal/hyphen/patterns/NOTICE.md`). A word broken over two lines is still one word to select, copy, define and highlight
- Scanned books are detected; “Make searchable” runs OCR (OCRmyPDF + Tesseract) to create a copy with a text layer in `~/.local/share/pdfreader/ocr/`, so search, selection, highlights, read aloud and reflow work on scans. The original file is never changed, and notes and reading position stay attached to it
- Scans that came with a poor text layer (a scanner's own OCR, e.g. “comissllo” for “comissão”) are recognized by their pages being single pictures under the text. In Reflow a notice says so, with “Read the text again” (each page is read anew from its image) and “Page view”; it can be dismissed per book, and the same action stays in the ⋯ menu
- On scanned books, selections and highlights snap to the printed words: the text layer's letter positions are often a little off the page image, so each highlight's ends are moved onto the word's ink (a gap as wide as a word space stops it)

**Reading comfort**

- Read aloud (L or “Listen”): sentence by sentence with the current sentence highlighted and kept in view; pause, previous/next sentence, speed. Running headers and page numbers are skipped. Uses [Piper](https://github.com/rhasspy/piper) voices when installed (put `*.onnx` voices in `~/.local/share/piper-voices`), otherwise espeak-ng
- Define a word: select it (double-click) and choose Define. Looks in offline StarDict dictionaries first (`~/.local/share/stardict/dic`), then Wiktionary online (only the word is sent); prefers entries in the book's language. Books in Portuguese are looked up in the Portuguese Wiktionary (Wikcionário), so meanings come in Portuguese, and an inflected form (“abanou”) also shows its base word's meanings (“abanar”); other books use the English Wiktionary. With an offline dictionary installed, the popup shows the word's first meaning at once; nothing is sent online until you press Define
  - Offline dictionaries: any StarDict set (`.ifo`, `.idx`, `.dict` or `.dict.dz`) copied into that folder. For Portuguese, the Wiktionary-based monolingual dictionary from [ebook-reader-dict](https://github.com/BoboTiG/ebook-reader-dict); [Wiktionary-Dictionaries](https://github.com/Vuizur/Wiktionary-Dictionaries) has StarDict files for many languages; [FreeDict](https://freedict.org/downloads/) has bilingual ones (Latin–English, Portuguese–English and more)
- Reading ruler (R): dims everything but the current line; follows the mouse, J/K move it line by line
- Links: hover an internal link to preview where it leads; click to follow, Alt+← / Backspace to come back; web links open in the browser

**Reading**

- Continuous scrolling, smooth zoom (Ctrl + wheel zooms around the cursor), drag to pan
- Two pages side by side (S, or “Two pages side by side” in the Aa panel): facing pages as in the printed book, the cover alone, fitted to the window; pages that are already double spreads (wider than tall) stand alone. Remembered per book
- Light, Sepia, Dark and Night themes that recolor the page but keep colors recognizable
- Automatic margin cropping (separate for left and right pages)
- Table of contents sidebar that follows your position
- Remembers the page and zoom of every book; recent books on the start screen
- Pages render in the background with a memory-bounded cache; zooming shows a scaled preview until the sharp version is ready

## Keyboard

| Key | Action |
|---|---|
| J / K, ↓ / ↑ | Scroll |
| Space / Shift+Space, PgDn / PgUp | Next / previous screen |
| → / ← | Next / previous page or spread (in Reflow: next / previous screen) |
| Home / End | First / last page |
| [ / ] | Previous / next chapter |
| Ctrl+G | Go to page |
| Ctrl+F | Search in this book |
| Enter / Shift+Enter (in search), F3 / Shift+F3 | Next / previous search match |
| Ctrl+C | Copy selected text |
| Ctrl+B | Bookmark this page |
| H / 1–5 | Highlight the selection in the last color / in a color (on a highlight: recolor it) |
| N | Highlight the selection and add a note (on a highlight: edit its note) |
| Del | Delete the highlight whose popup is open (Ctrl+Z, or Undo on the notice, puts it back) |
| Ctrl+Enter / Esc | Save the note being written (Cancel discards it) |
| Esc | Close popup / clear selection / clear search marks |
| ? | Keyboard shortcuts (in a book, and the library's own on the home screen) |
| Ctrl+K | Search the library (on the home screen) |
| Esc | Clear the library search (on the home screen) |
| ← → ↑ ↓, Enter | Move between the books on the home screen; open the one in focus |
| V | Reflow mode on/off (then Ctrl + `+`/`-` change the text size) |
| S | Two pages side by side on/off |
| L | Read aloud / pause |
| R | Reading ruler (then J/K move it) |
| Alt+← / Alt+→, Backspace | Back / forward after following a link |
| Ctrl + `+` / `-`, Ctrl+0 | Zoom in / out, fit width |
| T | Table of contents |
| D | Cycle theme |
| C | Toggle margin cropping |
| F11 | Fullscreen |
| Ctrl+O / Ctrl+W | Open / close book |

## Layout

| Path | What |
|---|---|
| `cmd/readify` | Entry point |
| `internal/pdf` | PDF engine wrapper (the only code that talks to PDFium) |
| `internal/render` | Background page renderer, cache, margin analysis |
| `internal/imgproc` | Theme recoloring and content-bounds detection |
| `internal/library` | SQLite library: books, collections, folders, full-text search (FTS5) |
| `internal/librarian` | Background importer: folder scanning, covers, indexing |
| `internal/covers` | Cover thumbnail cache (`~/.cache/pdfreader/covers`) |
| `internal/speech` | Read-aloud: synthesizer engines (Piper, espeak-ng), narrator with prefetch |
| `internal/textproc` | Sentence splitting and language detection |
| `internal/dict` | Word lookup: StarDict reader, Wiktionary and Wikcionário clients |
| `internal/reflow` | Page layout analysis: paragraphs and headings for reflow mode |
| `internal/linebreak` | Sets Reflow paragraphs into lines: justified (total fit) or ragged, with hyphens |
| `internal/hyphen` | Liang hyphenation with TeX's hyph-utf8 patterns |
| `internal/ocr` | Scan detection and OCR via OCRmyPDF |
| `internal/pace` | Reading pace and time-left estimates |
| `internal/state` | Saved reading positions and preferences (`~/.config/pdfreader/state.json`) |
| `internal/ui` | Window, viewer, toolbar, sidebar, start screen |
