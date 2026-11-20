# Design Map

## Spacing Scale
4, 8, 12, 24 (tile gutters), 40 (tile padding), 150 px (between sections)

## Font Hierarchy
- 72px / 700 / -0.648px, SF Pro Display — hero
- 24px / 600 — intro paragraph
- 21px / 600 — tile lead sentence
- 17px / 400, SF Pro Text — body (272 uses)
- 12–14px — nav, captions, cover titles and authors

## Color Palette
- #F5F5F7 — page (34.1%); #FFFFFF — tiles (24%)
- #1D1D1F — primary text; #86868B — secondary text
- #0066CC — links
- Orange gradient — app icon only

## Image Ratios
- Book covers 2:3 with cast shadows
- Device lineups ~2:1

## Component Tokens
- Radius: 6px small controls, 10px, 18px, ~30px tiles, 980px pills
- Shadows: 0 0 0 1px rgba(0,0,0,.08) — the only one in CSS
- Grid: 12 columns, 24px gutter
- Motion: 240–320ms cubic-bezier(.4,0,.6,1) on color/background/border

---

# Taste DNA

### Only objects cast shadows
- **Trigger**: When separating content tiles and showing books
- **Decision**: White tiles on #F5F5F7 with no drop shadow; real shadows only on covers and devices
- **Reason**: A book is a thing you could pick up and a tile is not
- **Evidence**: only shadow token is a 1px 8% ring; tiles ~30px radius, 24px gutters

### The covers bring the color
- **Trigger**: When coloring a store full of books
- **Decision**: A neutral interface with one link blue over a themed brand palette
- **Reason**: Each book already has a designed cover; an interface color would compete with all of them
- **Evidence**: #0066CC on 8 text nodes; orange only in the app icon

### Heading and paragraph in one breath
- **Trigger**: When introducing a feature inside a tile
- **Decision**: A dark semibold lead sentence followed by gray text over a separate heading block
- **Reason**: It reads as one thought; the gray marks the detail
- **Evidence**: "Pick up where you left off." #1D1D1F 600 then #86868B

### Two cuts of one family by size
- **Trigger**: When the same family must work at 12px and 72px
- **Decision**: SF Pro Display for large sizes, SF Pro Text at 17px and below, over one cut everywhere
- **Reason**: Small text needs wider spacing, large text tighter spacing
- **Evidence**: Text 1754 nodes, Display 83; -0.648px tracking at 72px
