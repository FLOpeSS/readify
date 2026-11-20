# Design taste references

Analyses made with the [taste skill](https://github.com/senlindesign/taste-skill)
(1440×900 capture, the skill's `extract.js`, its four analysis steps and its
anti-slop checks). Each site has a `.md` (Design Map + Taste DNA) and a `.json`.

| Site | Why it's here |
|---|---|
| [readwise.io.md](readwise.io.md) | A reading app: how it uses color and dark surfaces |
| [linear.app.md](linear.app.md) | Application chrome: gray tones, hairlines, fast feedback |
| [apple.com.md](apple.com.md) | Apple Books: books as objects, covers as the color |

## What readify takes from them

| Principle | Source | In readify |
|---|---|---|
| Only objects cast shadows | Apple | Covers, pages and floating menus have shadows; the "Continue reading" card, highlight cards and tiles are flat, told apart by fill and a hairline |
| The covers bring the color | Apple, Readwise | The interface stays neutral; "Continue reading" is a deep band in the book's own cover color with white type, the cover lifted off it and a white pill to resume |
| Headings as a magazine would set them | Apple | Library pages open with a large serif title (34) and a gray line of counts; "All books" is a serif section heading |
| The interface steps back | Linear | The sidebar shares the page's ground, divided by a hairline, instead of being a gray panel |
| One colored action per screen | Linear, Readwise | "Resume reading" is the only filled accent button; "Add books" is neutral; the selected sidebar row is a neutral fill with only its icon in the accent |
| Importance by gray tone | Linear | Three text tones: text, secondary (`barMuted`) and faint (`faint`: counts, shortcut hints) |
| Hairlines instead of borders | Linear | Surfaces and inputs are edged with a translucent hairline (`edge`) that suits any background |
| Depth from lighter surfaces | Readwise | In the dark theme, raised surfaces catch 1px of light along their top edge (`topLight`) |
| Feedback faster than the hand | Linear | Hover highlights fade in and out in 110 ms; nothing moves when the desktop turns animations off |

Not taken: Readwise's uppercase tracked labels (Gio can't add letter
spacing, and small capitals without it look cramped), and Apple's
Display/Text optical sizes (Inter is used at one optical size).
