# Reading experience audit

December 2026, at commit `8da0f18` (findings) through `3ff0ffd` (fixes). The proposals were then built through `aaf6abb`; see [Proposals built](#proposals-built).

Every feature was used on three books:

- **Brás Cubas**: a 334-page typeset novel with no table of contents.
- **FAQ padrão**: 29 short pages with emoji.
- **Gramática Latina**: a 554-page scan with a poor, old OCR layer.

The yardsticks are Apple Books, Kindle, Readwise Reader, KOReader and Zotero.

Screens come from `TestSnapshots` and the new `TestAuditSnapshots`. To render them yourself:

```
mkdir -p /tmp/shots && SNAPSHOT_DIR=/tmp/shots READER_TEST_PDF=book.pdf go test ./internal/ui -run Snapshots -v
```

That run also logs the open and analysis timings. In the evidence column, names ending in `.png` are files in this folder; bare names such as `a07-define` are scenes that run renders. A review of highlights, notes, export and keyboard, delegated to a second Claude agent, found the bugs marked *(review)*.

Verdicts:

- ✅ works well
- ⚠️ works but awkward
- ❌ broken (each one is fixed here, and its commit is named)
- ➕ missing
- ✂️ candidate to cut

Effort: **S** < half a day, **M** 1–3 days, **L** a week or more.

---

## 1. Page view

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ❌→✅ | **Fit width fitted the widest page in the book.** The scan's 23 landscape answer-key spreads (842 pt, pp. 532–554) shrank its 531 portrait pages (~380 pt) to 45 % of the window, with body text about 9 px tall. This was the worst readability problem found. | `fit-width-scan-before-after.png`; `pdfinfo` page sizes | Fixed in `4a39032`. Fit width uses the median page width; pages wider than that are shrunk on their own and rendered at their own DPI. Test: `TestFitWidthIgnoresOversizedPages`. |
| ✅ | Themes recolor the page and keep pictures recognizable. Sepia and dark read well. | `2-reader-sepia`, `5-immersive-reflow` | — |
| ✅ | Smooth zoom with a preview, separate crop for left and right pages, and a position that survives zoom and resize. | manual, `viewer_test.go` | — |
| ⚠️ | The first page shows blank paper for a moment before the first render arrives, with no low-resolution placeholder. | `a01-selection-popup` (scene taken right after opening) | Render a quick low-DPI pass first, as `Best()` already allows (S). |
| ➕ | **Two-page spread.** Apple Books, Kindle, Zotero and KOReader all offer it, and it suits landscape screens and the scan's facing pages. | — | A spread mode that pairs pages by parity and respects the cover page (M). |
| ➕ | **Printed page numbers.** The scan's p. 42 is printed "41". Kindle shows the print edition's page numbers where it has them, and Zotero uses the PDF's page labels. | `2-reader-sepia` (header "41"), page box "42" | Read `/PageLabels` through PDFium (`FPDF_GetPageLabel`); show them in the page box, Notes and export, and accept them in Go to page (S–M). |

## 2. Reflow

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ✅ | Paragraphs, dialogue dashes, drop caps ("Q|ue" becomes "Que") and hyphen joins are rebuilt; running headers and page numbers are gone. On a clean book it reads like an e-book. | `reflow-immersive-dark.png` | — |
| ❌→✅ | **A jump put its block under the top bar.** Opening a chapter from Contents hid the heading ("7. O DELÍRIO" was cut off). | `reflow-jump-before-after.png` | Fixed in `a41ac67` and `85232f6`. Jumps leave the bar's height above their block, as page jumps do. |
| ❌→✅ | **Contents went to the previous chapter.** A chapter starting mid-page (most of Brás Cubas) opened on the last paragraph of the chapter before. | `a13-reflow-chapter-jump` | Fixed in `a41ac67`. Contents jumps open at the first heading that starts on that page. Test: `TestReflowBlockLookups`. |
| ❌→✅ | **On scans, the jump landed behind the scan notice.** Lição 50 opened on the second line of its title. The page box said 215 instead of 216, and "2 min left in chapter" described Lição 49. | `scan-reflow-chapter-jump.png` | Fixed in `fc3c077`. Jumps clear the notice too. The page box, time left and the switch back to pages follow the first block visible below the bar. Test: `TestFirstBelow`. |
| ❌→✅ | **→ / ← did nothing in Reflow.** | `reflowKey` | Fixed in `5207029`. They turn the screen, as in Kindle, Apple Books and KOReader. Test: `TestReflowArrowKeys`. |
| ❌→✅ | Switching to Reflow kept the page view's selection and popup *(review)*. The bars stayed pinned and Ctrl+C copied hidden text. | — | Fixed in `3b7eafd`. Test: `TestReflowSwitchDropsPageViewState`. |
| ⚠️ | **Measure.** At 19 sp, Medium (680 dp) gives about 74 characters per line, the top of the comfortable 45–75 range. Wide (900 dp) gives about 100, too long for prose. | `5-immersive-reflow` | Presets of 560, 640 and 760 dp (about 60, 68 and 82 characters), or a width set in characters so it follows the font size (S). |
| ⚠️ | Text is ragged right with no hyphenation, and paragraphs are separated by space, not first-line indents. That is acceptable on screen, but Apple Books and KOReader offer justified, hyphenated text. Gio's labels have neither. | — | Custom line breaking with Knuth–Liang patterns (pt, la, en) and justification as an option (L). Indents instead of paragraph space as a style choice (S). |
| ⚠️ | Headings use the body face at 1.45×, left-aligned, so a chapter opening barely stands out. | `scan-reflow-chapter-jump.png` | Center chapter headings, add space above, and set a separate "Chapter 7" line in small caps when the number is known (S). |
| ➕ | **No highlights, selection, Define or copy in Reflow.** Highlights made in the page view aren't drawn there, so a reader who prefers Reflow loses all their marks. Kindle and Apple Books highlight in reflowable text. | `read-aloud-reflow-no-mark.png` (no marks) | Lay out Reflow with selectable rich text, keep a map from text offsets to (page, char), and draw and create marks through it (L). This is the largest gap in the app. |
| ➕ | Per-book typography: font, size and width are global. Apple Books keeps them global too, but KOReader remembers them per book, which matters for a Latin grammar next to a novel. | — | Store them in `BookState` as an override (S). |

## 3. Navigation and progress

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ✅ | The chapter-segmented progress track with a hover label (the page, plus the chapter once chapters are known), and time left in the chapter learned from your pace. This matches Kindle's and is better than Apple Books'. (The scene shows "Page 134" alone because it was taken before chapter detection finished.) | `2b-track-hover`, `faq-reflow-emoji.png` | — |
| ✅ | The contents list reads like a book's (a number column, opens at the current chapter). Detection is honest: 161 chapters on the novel, 96 on the scan, and no list when the headings are unreliable. | `5c-reflow-contents` | OCR noise in scan titles ("1.' Conjugação Ativa", "2,' Declinação") would be fixed by "Read the text again". |
| ❌→✅ | **The library was a page behind the reader.** "Continue reading" said "Page 41 of 334" while the reader's page box said 42: the saved scroll anchor is often the tail of the previous page. The percentage and the finished check were off by one too. | `library.png` | Fixed in `953d700`. The page the reader shows is saved as well and used by the library. Test: `TestCurrentPage`. |
| ✅ | Link history (← p. 12 button, Alt+←, Backspace). | — | Link previews weren't exercised: none of the three books has internal links. |
| ➕ | No keys for the next or previous chapter. Kindle and KOReader have them. | — | `[` and `]`, or Ctrl+↓ / Ctrl+↑ (S). |

## 4. Highlights and notes

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ❌→✅ | **Text under highlights was hard to read.** Gio blends in linear light, so a 41 % mark lifts dark ink far more than intended. Highlighted text measured 2.9:1 on light, 2.4:1 on sepia and 2.8:1 on dark; plain text is 12–19:1 and WCAG AA asks for 4.5:1. The passages a reader marks were the hardest to read. | `highlight-contrast-before-after.png` | Fixed in `d9fe2e7`. The fill is 25 % on light and 16 % on sepia and dark, so text stays at 4.5:1 or better for every color, and a solid underline keeps the mark visible. `TestMarkContrast` models Gio's blend and reproduces the measured 2.9:1. |
| ⚠️ | That fix is a compromise: the fills are pale, and yellow on sepia shows mostly through its underline. Apple Books and Kindle multiply the mark into the page, so ink stays black and the color stays strong. | same | **Multiply blend on the CPU.** Keep the page's RGBA, which the `ImageOp` already holds, multiply the mark color into the highlighted rectangles, and cache the patches per mark and DPI (M). |
| ❌→✅ | **A note being typed was lost** when the book closed (Ctrl+W, Ctrl+O, the library button, closing the window) *(review)*. | repro: highlight → Note → type → Ctrl+W | Fixed in `3b7eafd`. Test: `TestNoteKeptWhenBookCloses`. |
| ❌→✅ | With the note editor open, a toolbar click took its focus, and the next letters changed the theme, switched to Reflow and so on *(review)*. | — | Fixed in `3b7eafd`. Shortcuts wait and focus returns to the note. Test: `TestShortcutsWaitWhileNoteOpen`. |
| ❌→✅ | Jumping from the Notes tab or the library's Highlights view landed at the top of the page, or at the saved Reflow position, instead of on the highlight *(review)*. | — | Fixed in `a41ac67` and `3b7eafd` (`goToRange`). Test: `TestOpenAtPageInReflowBook`. |
| ⚠️ | **Esc and Cancel discard a typed note with no confirmation** *(review)*. The editor says "Esc to cancel", so it is intended, but Apple Books and Kindle save when the editor is dismissed. | `a03-note-editor` | Decision for you: Esc saves when the text changed and Cancel discards, or a one-step undo. Either is S. |
| ⚠️ | Overlapping highlights pile up *(review)*: double-clicking a word inside a highlight and picking a color adds a second one on top. | — | Merge or recolor on overlap, as Apple Books does (M). |
| ❌→✅ | The Highlights view says "newest first" but sorted by the last edit, so recoloring an old highlight or editing its note moved it to the top *(review)*. | — | Fixed in `643a94f`. It sorts by creation. Test: `TestHighlightsNewestFirst`. |
| ➕ | A highlight can't cross a page break *(review)*: a selection is limited to one page, while a novel's sentences often run onto the next. | `viewer_text.go` (`dragText`) | Let a selection span pages, and store a highlight as one annotation with per-page ranges (M). |
| ⚠️ | Deleting a highlight has no undo; the selection popup's "Note" always makes a yellow highlight; changing color drops the save error *(review)*. | `annotate.go` | An undo toast, and remember the last color (S). |
| ✅ | The selection popup (five colors, Note, Copy, Define), the note editor (quote, page, Ctrl+Enter hint), the bookmark ribbon, and a Notes tab with colored dots, quote and note. | `notes-tab.png`, `a01`–`a04` | — |
| ➕ | **Effort to highlight.** It takes 2 steps (drag, then a swatch); Readwise Reader takes 1 (H, or highlight on release). Highlight + note takes 4 plus typing. | review's effort table | Keys while a selection exists: **H** (last color), **1–5** (colors), **N** (note), **Del** (on a highlight) (S). |
| ➕ | **Notes tab and Highlights view** are flat lists: no grouping by chapter (the export has it), no filter by color or book, no search, no edit or delete in place. | `highlights-view.png` | Group by chapter, filter pills for color, book and "has note", search, and inline actions (M). |
| ➕ | **Highlight review**: Readwise's resurfacing of old highlights. | — | A "Review" view in the library that shows 5 random highlights a day, each with its book and a jump to it (M). |

## 5. Export

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ❌→✅ | Books without a table of contents exported every quote under the title, ignoring the detected chapters *(review)*. | — | Fixed in `681bb92`. Test: `TestExportUsesDetectedChapters`. |
| ❌→✅ | Out-of-order outlines put quotes under the wrong chapter. Quoted "12.", "1)", "===", "```" and "<b>" turned into structure, and the old `\1.` escape showed a backslash in Obsidian *(review, plus one found here)*. | — | Fixed in `681bb92`. Test: `TestExportMarkdownEdgeCases`. |
| ❌→✅ | Without zenity, Export did nothing at all; a second request opened a second dialog later *(review)*. | — | Fixed in `681bb92`. |
| ➕ | No "Copy as Markdown" to the clipboard (one click, no dialog), no export from the library, and no Obsidian front matter (title, author, source, date). | — | All S. |

## 6. Search

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ✅ | In-book and library search are instant, ignore accents, match prefixes and highlight snippets. "saltar" found "saltarem"; the scan's 50 pages for "fosse" came back at once. | `search-in-book.png`, `a15-library-search` | — |
| ⚠️ | **A result opens the top of its page with nothing marked.** "saltarem" is somewhere on p. 81. Kindle, Apple Books and KOReader mark every match and center the one chosen. | `search-hit-unmarked.png` | Find the words in the page's `TextLayout`, `ShowRange` to them, and mark them in a search color until Esc. Add Enter / Shift+Enter for the next and previous match (M). |
| ⚠️ | Results are one row per page, so a page with 5 matches is 1 row. | same | Fine for books; show "· 5" on the row (S). |
| ⚠️ | The index keeps line-break hyphens as "galgá- lo", so a search for "galgá-lo" fails. | `a15-library-search` | Join hyphenated words in the text given to FTS, as `TextLayout.Text` already does (S). |

## 7. Read aloud, Define, ruler

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ❌→✅ | **In Reflow, read aloud scrolled the hidden page view.** The voice moved on while the text stood still, and it started at the top of the page rather than the paragraph on screen. | — | Fixed in `a41ac67`. It starts at the first paragraph shown and scrolls the text along. |
| ❌→✅ | The read-aloud bar's close button was "✕", which no bundled or Inter font has, so it drew an empty box; ⏮ and ⏭ came from the emoji font. | `read-aloud-bar-before-after.png` | Fixed in `dd51364`. It uses the design system's own icons. |
| ➕ | **No sentence highlight in Reflow** while reading aloud (the page view has one). | `read-aloud-reflow-no-mark.png` | Comes with the Reflow text-offset map (§2); M after that. |
| ✂️ | The engine name ("espeak-ng") in the bar is noise for a reader. | `a09-read-aloud` | Move it to a tooltip or remove it (S). |
| ❌→✅ | The Define card was always 360 dp tall, so two short senses hid the page around the word. | `define-card.png` | Fixed in `57b8a2a`. |
| ⚠️ | Define needs a double-click and then the Define button; Kindle and Apple Books define on a long press or a single word selection. No StarDict dictionary is installed here, so every lookup goes online. | — | Show the definition inline in the selection popup when one word is selected (S). Document a Portuguese and Latin StarDict pack (S). |
| ✅ | The ruler dims all but the current line and J/K move it, as in KOReader. | `ruler.png` | — |

## 8. Scanned books

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ✅ | Scans with a poor OCR layer are recognized, the notice offers "Read the text again" and "Page view", and highlights snap to the printed words. | `scan-reflow-ocr-text.png`, `a04` (scan) | — |
| ⚠️ | **OCR progress is a bare timer** ("Recognizing the text of this scan… 1:35"). On 554 pages that is many minutes with no sense of how long remains. | `ocr-running.png` | Parse OCRmyPDF's page progress (run with `-v1`, or count `page N` lines) and show "page 120 of 554 · about 9 min left" (M). |
| ⚠️ | The notice floats over the Reflow text, so it hides two lines while you read until it is dismissed. Jumps now clear it. | `scan-reflow-chapter-jump.png` | Make it the first item of the text, so it scrolls away, instead of an overlay (S). |
| ⚠️ | Reflow of a scan is only as good as its OCR ("Poetae ama"t", "objelo"). That is expected, and the notice says so. | `scan-reflow-ocr-text.png` | — |

## 9. Library

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ✅ | The "Continue reading" band in the cover's color, large serif titles, theme picker and instant search. | `library.png` | — |
| ⚠️ | "Reading now" shows only "58 %". Kindle and Apple Books add when you last read and how much is left. | `reading-now.png` | "2 days ago · p. 194 of 334 · 3 h left" under each cover (S, since the data is in `BookState`). |
| ✂️ | "Reading now" repeats the home band and the "All books" grid with a filter. | — | Keep it if it grows the line above; otherwise make it a sort or filter of "All books" (S). |
| ➕ | **Reading statistics or goals**: Kindle's reading insights, Apple Books' daily goal and streak. `pace.Tracker` already measures time per page. | — | Record daily minutes and pages per book, then a quiet weekly strip and a per-book "time spent" (M). |
| ⚠️ | The library has few keys *(review)*: Ctrl+K only; no Esc to clear the search, no arrows or Enter to open a book, and "?" opens the shortcut sheet only inside a book. | — | S. |

## 10. Keyboard

| | Item | Evidence | Fix / proposal |
|---|---|---|---|
| ✅ | Coverage of reading keys (J/K, Space, arrows, Home/End, Ctrl+G, V, L, R, T, D, C) is broad, and toolbar tooltips teach their keys. | `6-shortcuts`, `2c-tooltip` | — |
| ❌→✅ | The shortcut sheet left out PgDn/PgUp, Alt+→ and Ctrl+Enter. | `6-shortcuts` | Fixed in `5d23281`; the README table was updated too. |
| ➕ | No keys for: highlight (H, 1–5), note (N), the Notes tab, next/previous chapter, next/previous search match, delete highlight. | §4, §6, §3 | S each. |
| ? | Unconfirmed *(review)*: whether Shift+/ reaches Gio as "?" on X11 with every layout. The filter expects the name "?". | `app.go` key filters | Try it on a real X11 keyboard; if it fails, also accept "/" with Shift (S). |

## 11. Speed

| Book | Open to first frame | Text analysis (Reflow and chapters), every open |
|---|---|---|
| Brás Cubas, 334 pp. | 79–81 ms | 1.2 s |
| FAQ, 29 pp. | 70 ms | 0.4 s |
| Gramática Latina, 554-page scan | 86 ms | **8.0–8.9 s** |

- Opening is instant.
- The scan's analysis reruns on every open. With single-threaded PDFium it competes with page renders for those 8–9 s, and the contents list stays empty until it finishes.
- **Proposal: cache the reflow blocks and the detected outline on disk**, keyed like the OCR copy (path, size, mtime), so the scan's contents appear at once from the second open on (M).
- The full suite with `-race` takes 71 s.
- `TestRedoReplacesOldText` fails when `READER_TEST_PDF` is a scan. That is by design: it asserts the test book is typeset. It passes with the novel and the FAQ.

## 12. Edge cases

- **FAQ (29 short pages, emoji):** Reflow, emoji, chapter segments ("Intenção 13 — …"), a highlight on the 13-word last page, and export all work. `faq-reflow-emoji.png`
- **Scan:** see §1, §2 and §8. Every flow runs. The weak points are OCR text quality and the analysis time.
- **Cover pages without text:** read aloud starts at the next sentence in the book, and selection needs a page with a text layer. Both behave.

## 13. Standards checklist

| Standard | readify | Note |
|---|---|---|
| Night or warm light | ⚠️ Dark only | Add a warm "Night" theme (amber ink on near-black) for evening reading (S). |
| Two-page spread | ➕ | §1 (M) |
| Per-book typography | ➕ | §2 (S) |
| Reading stats or goals | ➕ | §9 (M) |
| Search result context | ⚠️ | Snippets yes; marks on the page no (§6) |
| Highlight review | ➕ | §4 (M) |
| Import / export | ⚠️ | Markdown export yes; no clipboard export; no import (Kindle "My Clippings.txt" or Readwise CSV would be L and rarely needed for PDFs) |

---

## Top 10 priorities

1. **Highlights, selection, Define and copy in Reflow (L).** Reflow is the best way to read this app's books, and it drops every mark. It also enables #6.
2. **Mark search matches on the page, with next and previous match (M).** Search is fast but stops one step short of the words.
3. **Multiply-blended highlights (M).** Ink stays black and colors stay strong; this replaces today's pale-fill compromise.
4. **Cache the text analysis and contents per file (M).** It removes the scan's 8–9 s on every open and its competition with page renders.
5. **Highlight keys and undo (S): H, 1–5, N, Del, and an undo toast.** This brings highlighting down to Readwise's single step.
6. **Read-aloud sentence highlight in Reflow (M, after #1).**
7. **OCR progress with pages and time left (M).** The scan's main path today is a bare timer.
8. **Notes and Highlights views: group by chapter, filters, search, Copy as Markdown (M).**
9. **Reflow typography (S, then L):** saner width presets now; justified and hyphenated text as an option later.
10. **Printed page labels (S–M)** in the page box, Notes, export and Go to page, so citations match the book.

Decisions taken:

- Esc saves a note whose text changed; Cancel still discards (§4, `0f269ed`).
- "Reading now" stays a separate view, now with when, which page and time left under each book (§9, `267fc13`).

## Fixes made during the audit

| Commit | Fix |
|---|---|
| `4a39032` | Fit width to the typical page, not the widest |
| `953d700` | The library shows the page the reader showed |
| `a41ac67` | Reflow jumps land below the bar and on the chapter; read aloud follows in Reflow; the Notes tab jumps to the highlight |
| `d9fe2e7` | Text under highlights stays readable (paler fill and an underline) |
| `85232f6` | The Reflow top gap also applies on the first switch |
| `dd51364` | Read-aloud bar uses real icons instead of missing glyphs |
| `57b8a2a` | The Define card sizes to its definitions |
| `fc3c077` | Reflow jumps clear the scan notice; the page box follows what is read |
| `5207029` | → / ← turn the screen in Reflow |
| `681bb92` | Export: detected chapters, page order, safe Markdown, missing zenity |
| `3b7eafd` | Notes: never drop a typed note; no stray state across modes |
| `5d23281` | The shortcut sheet lists every key |
| `3ff0ffd` | Snapshot scenes for every reading flow |
| `643a94f` | The Highlights view sorts by creation, as it says |

## Proposals built

Everything in the top 10 and every S and M item above was built, each with tests, and then the L item too: justified and hyphenated Reflow text. Work done by delegated Claude agents came in on branches and was merged into `main`.

### Top 10

| # | Proposal | Commit(s) | Tests |
|---|---|---|---|
| 1 | Highlights, selection, Define and Copy in Reflow. Each rune of a block is aligned back to its (page, char): 0 % unmatched on all three books. | `45c6415` | `TestAlignBlock`, `TestReflowHighlight` |
| 2 | Search matches marked on the page; Enter / Shift+Enter, F3 / Shift+F3 step through them; rows show "· 5" | `aa85b2a` | `TestFindMatches`, `TestStepFind`, `TestFindOnBook` |
| 3 | Multiply-blended highlights: ink stays dark, colors stay strong | `5d6413b` | `TestTint`, `TestMarkFillContrast` |
| 4 | Text analysis and contents cached per file (path, size, mtime), so the scan's contents appear at once from the second open on | `d25aa04`, `b407a15` | `TestCacheRoundTripAndStaleKeys`, `TestReopenUsesAnalysisCache` |
| 5 | Highlight keys H, 1–5, N, Del, Ctrl+Z; undo toast; last color remembered; overlaps merge or recolor | `0f269ed` | `TestHighlightKeys`, `TestHighlightOverlapMerges`, `TestEscSavesNote`, `TestRestoreAnnotation` |
| 6 | Read-aloud sentence highlight in Reflow | `45c6415` | `TestReflowHighlight` |
| 7 | OCR progress: "page 120 of 554 · about 9 min left" | `3453716` | `TestPageLogCountsDonePages`, `TestOCRProgress` |
| 8 | Notes tab and Highlights view: by chapter, color and "has note" filters, search, row actions with undo; Copy as Markdown; export from the library with YAML front matter | `b7e10a8` (merged in `f5cc830`), `4b1d5b4` | `TestNotesTabGroupsFiltersAndActs`, `TestHighlightsViewByBookAndEdit`, `TestCopyAsMarkdown`, `TestFrontMatter` |
| 9 | Reflow typography: width set in characters (about 60, 68 and 82 per line, measured), first-line indents as an option, centred chapter openings, all per book | `c6808aa` | `reflow_type_test.go` |
| 9 (L) | Justified and hyphenated Reflow text: lines chosen per paragraph (Knuth–Plass total fit), gaps spelled with U+2002–U+200A spaces since Gio can't justify, TeX's Liang patterns for pt, en, es, fr, it and de, never a word's tail alone on the last line. A broken word still selects, copies and highlights as one. | "Reflow: justified and hyphenated text" | `TestReflowJustified`, `TestReflowHighlight/justified`, `internal/linebreak`, `internal/hyphen` |
| 10 | Printed page labels in the page box, Notes, export and Go to page | `24db14f` | `TestPageLabels`, `TestPrintedPageNumbers` |

### Other S and M items

| § | Item | Commit |
|---|---|---|
| 1 | Quick low-resolution page before the sharp one | `137ab1e` |
| 1 | Two-page spread | `c3a59da` |
| 2 | Per-book typography (with #9) | `c6808aa` |
| 3, 10 | `[` and `]` for the previous and next chapter | `c7ebb48` |
| 4 | A selection, and so a highlight, can run across a page break. It is stored as one highlight per page, not one annotation with per-page ranges. | `53824dd` |
| 4 | Highlight review: five highlights a day in the library | `0dc2f65` |
| 4 | The selection popup appears after every drag and double-click (reported by you during this work) | `1b8f546` |
| 6 | Hyphenated words closed up in the search index | `98f093f` |
| 7 | Engine name moved to the Listen tooltip | `0d271bb` |
| 7 | The selection popup shows a one-word meaning from offline dictionaries (StarDict sources listed in the README) | `613adee` |
| 8 | The scan notice is part of the Reflow text and scrolls away | `9b76949` |
| 9 | Reading now: when, which page, time left | `267fc13` |
| 9 | Reading statistics: minutes and pages per day and book, a weekly strip, time spent per book | `436bdec` |
| 9, 10 | Library keys (arrows, Enter, Esc, ?) and a library shortcut sheet; "?" also accepted as Shift+/ | `cc6a13b` |
| 13 | Night theme: amber ink on warm near-black | `fcfdc8c` |

### Not built

- **One annotation spanning pages.** A cross-page highlight is saved as one highlight per page. They are drawn and exported together, but they are deleted and recolored one page at a time.
- **Latin hyphenation.** The language detector doesn't know Latin, so the grammar is hyphenated as Portuguese, which its prose is; its Latin examples get Portuguese breaks.
- **Import** of Kindle "My Clippings.txt" or Readwise CSV (L, rarely needed for PDFs).
- **Shift+/ on a real X11 keyboard** is still unconfirmed by hand. The "/" fallback is in place.

### State at `aaf6abb`

- `go vet ./...` and `make build` are clean.
- `go test -race ./...` passes on the novel and on the FAQ.
- On the scan, everything passes except `TestRedoReplacesOldText`, which fails by design (§11).
