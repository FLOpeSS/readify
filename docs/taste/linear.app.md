# Design Map

## Spacing Scale
2, 4, 6, 8 (132 uses), 12, 24 px for components; 72px top padding; 224px between sections — 4px base

## Font Hierarchy
- 64px / 510 / -1.408px — hero
- 48px / 510 / -1.056px — section titles
- 24px / 400 — lead paragraphs
- 15, 14, 13px / 400–510 — interface text (most of the page)
- 12px / 400 — metadata
- 13px Berkeley Mono — code and identifiers

## Color Palette
- #08090A — page (64.5%); #0F1011 — panels (20.6%)
- Text tones: #F7F8F8, #E2E4E7, #D0D6E0, #8A8F98 (most used), #62666D
- Hairlines: rgba(255,255,255,.05–.08)
- Color only inside product UI: status yellow, label pink #F79CE0, blue #4EA7FC

## Image Ratios
- Product frame ~1.9:1 (232px sidebar + 1072px content), cropped at the fold

## Component Tokens
- Radius: 4px tags, 6px inputs, 8px buttons/rows, 12px panels, 9999px pills
- Shadows: 0 0 0 1px rgba(0,0,0,.2) (border role); inset 0 0 0 .5px rgba(255,255,255,.08); 0 2px 32px rgba(0,0,0,.25) for floating frames
- Motion: 100ms / 160ms, cubic-bezier(.25,.46,.45,.94), color/background/border only; reduced motion respected

---

# Taste DNA

### Importance by gray tone, not by size
- **Trigger**: When a dense tool screen must show many items of different importance
- **Decision**: Five gray tones at nearly one size (12–15px) over a ladder of font sizes
- **Reason**: In a list you scan, secondary facts should fade back without getting smaller and harder to read
- **Evidence**: 12–15px on ~90% of text; #8A8F98 is the most used color; weights 510/590

### No brand color in the chrome
- **Trigger**: When styling navigation and calls to action
- **Decision**: One white pill as the only filled control, gray links, over a colored brand button
- **Reason**: Color in a work tool is reserved for state and must stay meaningful there
- **Evidence**: nav #8A8F98; one #F7F8F8 pill; color only in product status icons

### Hairlines instead of borders and drop shadows
- **Trigger**: When separating panels on a near-black page
- **Decision**: 0.5–1px translucent rings over solid gray borders; one 32px shadow for the floating frame
- **Reason**: A translucent edge matches any surface it sits on
- **Evidence**: inset .5px rgba(255,255,255,.08); 0 2px 32px rgba(0,0,0,.25) only on the app frame

### Feedback faster than the hand
- **Trigger**: When animating hover and state changes
- **Decision**: 100–160ms color fades with ease-out-quad over 300ms+ transforms
- **Reason**: Hover feedback that trails the cursor makes a fast tool feel slow
- **Evidence**: 0.1s/0.16s cubic-bezier(.25,.46,.45,.94); reduced motion and :focus-visible present
