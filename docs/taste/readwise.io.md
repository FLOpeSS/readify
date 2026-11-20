# Design Map

## Spacing Scale
4, 8, 12, 16 (most frequent, 90 uses), 24, 32 px — 8px base with 4px half-steps

## Font Hierarchy
- 58px / 600 / -1.16px tracking — hero
- 40px / 600 — section titles
- 22px / 400 — subheads
- 16px / 400 — body (57 uses, the most common size)
- 13px / 500 / +1.54px / uppercase — labels ("DOCUMENT NOTE", "HIGHLIGHTS")

## Color Palette
- #000000 — page (40.6% of surface)
- #0C1117, #151C23, #1C242C, #2A353F — surface steps, darkest to lightest
- #FFFFFF — primary text; #BEC9D6 — secondary text (gray tinted toward blue)
- #E4938E — accent (salmon): current nav item, one headline phrase, primary button
- Hero backdrop: black → magenta radial gradient

## Image Ratios
- Product mockups bleeding below the fold (~2.4:1 visible crop)
- Document thumbnails ~1.1:1, 56px wide

## Component Tokens
- Radius: 8px controls/rows, 16px panels, 18px small buttons, 46px pill CTA, 50% avatars
- Shadows: 0 10px 20px rgba(0,0,0,.08); inset 0 1px 0 rgba(255,255,255,.11) top highlight
- Grid: 3 columns, 34px gutter, full-bleed 1440px
- Motion: transform 150ms, opacity 400–500ms

---

# Taste DNA

### The accent works like a highlighter pen
- **Trigger**: When choosing where the salmon brand color may appear
- **Decision**: #E4938E on only the current nav item, one headline phrase and the primary button, over color on links, icons and headings
- **Reason**: A reader's eye goes to marked text first; if everything is marked, nothing is
- **Evidence**: 7 of 441 text nodes; one filled CTA per viewport; only "Reader" colored in the nav

### Depth from lighter surfaces, not shadows
- **Trigger**: When stacking panels on a black page
- **Decision**: Four surface steps (#0C1117 → #2A353F) plus a 1px inner top highlight, over drop shadows
- **Reason**: A shadow on black is invisible; on dark screens nearer things read as lighter
- **Evidence**: drop shadows at 8% black; inset 0 1px 0 rgba(255,255,255,.11); sections split by background change, no rules

### A reading product that does not dress up as a book
- **Trigger**: When picking type for an app about reading
- **Decision**: One sans family (Inter, 300–600) over a serif display face that signals "books"
- **Reason**: The interface is the shelf, not the page; the documents' own typography carries the voice
- **Evidence**: Inter on all 441 text nodes; h1 -1.16px tracking at 58px

### The product is the illustration
- **Trigger**: When filling the first screen
- **Decision**: Real app screenshots bleeding off the fold over illustrations or photography
- **Reason**: People judging a reader want to see the reading surface, not a metaphor for it
- **Evidence**: mockups start at y≈500 of 900px; no illustrations in any capture
