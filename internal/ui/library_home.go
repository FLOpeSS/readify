package ui

// The library screen ("home"): sidebar navigation, search, "Continue
// reading", the cover grid and the Highlights view.

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/covers"
	"github.com/sneto/reader/internal/imgproc"
	"github.com/sneto/reader/internal/librarian"
	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pace"
	"github.com/sneto/reader/internal/state"
)

const (
	viewAll = iota
	viewReading
	viewHighlights
	viewCollection
)

const (
	cardW   = 164 // dp
	cardGap = 28  // dp
)

// homeUI is the redesigned library's extra state (embedded in libraryView).
type homeUI struct {
	view int

	all     []library.Book // every book, most recent first (for counts and the hero)
	hero    *library.Book
	reading int // number of books in progress
	hlRows  []*hlRow
	hlList  widget.List

	btnReading, btnHighlights, btnResume, btnAdd, mOpenPDF, mAddFolder widget.Clickable
	btnEmptyOpen, btnEmptyFolder                                       widget.Clickable
	themeClicks                                                        [3]widget.Clickable
	addMenu                                                            bool
	addScrim, addTag                                                   tag
}

type hlRow struct {
	ann   library.Annotation
	title string
	page  string // as the book prints it
	click widget.Clickable
}

// progress describes a book's reading state from the saved position.
func (a *App) progress(b library.Book) (frac float64, st state.BookState, started, finished bool) {
	st, ok := a.store.Book(b.Path)
	if !ok || st.PageCount <= 0 {
		return 0, st, false, false
	}
	cur := st.CurrentPage()
	frac = float64(cur+1) / float64(st.PageCount)
	return frac, st, true, cur+1 >= st.PageCount
}

// reloadHome refreshes the home data (called from reload).
func (v *libraryView) reloadHome() {
	a := v.a
	all, _ := a.db.Books(library.Query{Sort: library.SortRecent})
	v.all, v.hero, v.reading = all, nil, 0
	for i := range all {
		_, _, started, finished := a.progress(all[i])
		if started && !finished {
			v.reading++
			if v.hero == nil && !all[i].LastOpened.IsZero() {
				if _, err := os.Stat(all[i].Path); err == nil {
					v.hero = &all[i]
				}
			}
		}
	}
	if v.view == viewReading {
		var books []library.Book
		for _, b := range v.books {
			if _, _, started, finished := a.progress(b); started && !finished {
				books = append(books, b)
			}
		}
		v.books = books
	}
	if v.view == viewHighlights {
		v.hlRows = v.hlRows[:0]
		counts, _ := a.db.AnnotatedBooks()
		for path := range counts {
			title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			if b, ok, _ := a.db.ByPath(path); ok {
				title = librarian.CleanTitle(b.Title)
			}
			anns, _ := a.db.Annotations(path)
			labels := loadLabels(path)
			for _, an := range anns {
				if an.Kind == library.AnnotHighlight {
					v.hlRows = append(v.hlRows, &hlRow{ann: an, title: title, page: labels.Name(an.Page)})
				}
			}
		}
		sortNewestFirst(v.hlRows)
	}
}

// sortNewestFirst orders highlights by when they were made, as the view
// says: recoloring or editing a note (which bumps Updated) must not move
// an old highlight to the top.
func sortNewestFirst(rows []*hlRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].ann, rows[j].ann
		if !a.Created.Equal(b.Created) {
			return a.Created.After(b.Created)
		}
		return a.ID > b.ID
	})
}

// updateHome handles the home screen's own controls.
func (v *libraryView) updateHome(gtx layout.Context) {
	a := v.a
	if v.btnReading.Clicked(gtx) {
		v.view, v.coll, v.dirty = viewReading, 0, true
	}
	if v.btnHighlights.Clicked(gtx) {
		v.view, v.coll, v.dirty = viewHighlights, 0, true
	}
	if v.btnResume.Clicked(gtx) && v.hero != nil {
		a.openAt(v.hero.Path, -1)
		return
	}
	if v.btnAdd.Clicked(gtx) {
		v.addMenu = !v.addMenu
	}
	if v.btnEmptyOpen.Clicked(gtx) {
		a.chooseFile()
	}
	if v.btnEmptyFolder.Clicked(gtx) && !v.addingDir {
		v.addingDir = true
		v.chooseFolder()
	}
	if v.mOpenPDF.Clicked(gtx) {
		v.addMenu = false
		a.chooseFile()
	}
	if v.mAddFolder.Clicked(gtx) {
		v.addMenu = false
		if !v.addingDir {
			v.addingDir = true
			v.chooseFolder()
		}
	}
	for i, t := range []imgproc.Theme{imgproc.ThemeLight, imgproc.ThemeSepia, imgproc.ThemeDark} {
		if v.themeClicks[i].Clicked(gtx) {
			a.setTheme(t)
		}
	}
	for _, r := range v.hlRows {
		if r.click.Clicked(gtx) {
			a.openAt(r.ann.Path, r.ann.Page)
			if a.book != nil {
				a.goToRange(r.ann.Page, r.ann.Start, r.ann.End)
			}
			return
		}
	}
	// Ctrl+K focuses the search box.
	for {
		ev, ok := gtx.Event(key.Filter{Name: "K", Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			gtx.Execute(key.FocusCmd{Tag: &v.searchEd})
		}
	}
}

// ---------------------------------------------------------------- layout

func (v *libraryView) Layout(gtx layout.Context, pal palette) layout.Dimensions {
	v.update(gtx)
	if v.a.book != nil {
		return layout.Dimensions{Size: gtx.Constraints.Max} // a book was opened
	}
	v.updateHome(gtx)
	if v.a.book != nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	paint.Fill(gtx.Ops, pal.bg)

	dims := layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.layoutSidebar(gtx, pal) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.layoutTopBar(gtx, pal) }),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					switch {
					case strings.TrimSpace(v.searchText) != "":
						return v.layoutResults(gtx, pal)
					case v.view == viewHighlights:
						return v.layoutHighlights(gtx, pal)
					}
					return v.layoutGrid(gtx, pal)
				}),
			)
		}),
	)
	v.layoutAddMenu(gtx, pal)
	v.layoutMenu(gtx, pal)

	// Track the pointer in window coordinates without stealing events,
	// so the right-click menu opens where the click happened.
	pass := pointer.PassOp{}.Push(gtx.Ops)
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &v.tracker)
	area.Pop()
	pass.Pop()
	return dims
}

func (v *libraryView) layoutSidebar(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	w := gtx.Dp(220)
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	size := image.Pt(w, gtx.Constraints.Max.Y)
	paint.FillShape(gtx.Ops, pal.bg, clip.Rect{Max: size}.Op())

	var items []layout.Widget
	head := func(s string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 18, Bottom: 6, Left: 18}.Layout(gtx, a.sectionLabel(s, pal))
		}
	}
	items = append(items, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 18, Left: 18, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return logoMark(gtx, pal, 28) }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Label(a.th, tsDisplay, appName)
					l.Font.Typeface = bookFace
					l.Font.Weight = font.SemiBold
					l.Color = pal.barFg
					return l.Layout(gtx)
				}),
			)
		})
	})
	count := func(n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprint(n)
	}
	items = append(items,
		v.navRow(&v.btnAll, nil, icBooks, "All books", count(len(v.all)), v.view == viewAll && v.coll == 0, pal),
		v.navRow(&v.btnReading, nil, icClock, "Reading now", count(v.reading), v.view == viewReading, pal),
		v.navRow(&v.btnHighlights, nil, icHighlight, "Highlights", "", v.view == viewHighlights, pal),
		head("Collections"),
	)
	for i, c := range v.colls {
		r := v.collRows[i]
		items = append(items, v.navRow(&r.click, &r.del, icTag, c.Name, count(c.Count), v.coll == c.ID, pal))
	}
	if v.addingColl {
		items = append(items, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 14, Right: 12, Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return inputBox(gtx, pal, gtx.Focused(&v.newCollEd), 8, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.UniformInset(7).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						e := material.Editor(a.th, &v.newCollEd, "Name, then Enter")
						e.HintColor = pal.barMuted
						e.Color = pal.barFg
						return e.Layout(gtx)
					})
				})
			})
		})
	} else {
		items = append(items, v.navRow(&v.btnNewColl, nil, icAdd, "New collection", "", false, pal))
	}
	items = append(items, head("Folders"))
	for i := range v.folders {
		f := &v.folders[i]
		items = append(items, v.navRow(nil, &f.del, icFolder, shortPath(f.path), "", false, pal))
	}
	items = append(items, v.navRow(&v.btnAddDir, nil, icAdd, "Add folder…", "", false, pal))
	if st := a.lib.Status(); st.Busy {
		items = append(items, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 20, Left: 18, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				msg := st.Phase
				if st.Total > 0 {
					msg += fmt.Sprintf(" %d%%", 100*st.Done/st.Total)
				}
				if st.Current != "" {
					msg += "\n" + st.Current
				}
				l := material.Caption(a.th, msg)
				l.Color = pal.barMuted
				l.MaxLines = 3
				return l.Layout(gtx)
			})
		})
	}

	// theme at the bottom: a label and three round swatches
	themeH := gtx.Dp(60)
	lg := gtx
	lg.Constraints = layout.Exact(image.Pt(w, max(0, size.Y-themeH)))
	material.List(a.th, &v.side).Layout(lg, len(items), func(gtx layout.Context, i int) layout.Dimensions { return items[i](gtx) })

	st := op.Offset(image.Pt(0, size.Y-themeH)).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, pal.line, clip.Rect{Max: image.Pt(w, 1)}.Op())
	tg := gtx
	tg.Constraints = layout.Exact(image.Pt(w, themeH))
	layout.Inset{Left: 18, Right: 14}.Layout(tg, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return v.themeRow(gtx, pal)
		})
	})
	st.Pop()
	paint.FillShape(gtx.Ops, pal.line, clip.Rect{Min: image.Pt(w-1, 0), Max: size}.Op())
	return layout.Dimensions{Size: size}
}

func (v *libraryView) themeRow(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	{
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, a.sectionLabel("Theme", pal)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var kids []layout.FlexChild
				for i, t := range []imgproc.Theme{imgproc.ThemeLight, imgproc.ThemeSepia, imgproc.ThemeDark} {
					i, t := i, t
					if i > 0 {
						kids = append(kids, layout.Rigid(layout.Spacer{Width: 8}.Layout))
					}
					kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return v.themeDot(gtx, &v.themeClicks[i], t, a.theme() == t, pal)
					}))
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
			}),
		)
	}
}

// themeDot is a round theme swatch: the theme's paper with an "A" in its
// ink, ringed with the accent when chosen.
func (v *libraryView) themeDot(gtx layout.Context, c *widget.Clickable, t imgproc.Theme, selected bool, pal palette) layout.Dimensions {
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		d := gtx.Dp(28)
		pad := gtx.Dp(3) // room for the selection ring
		size := image.Pt(d+2*pad, d+2*pad)
		disc := image.Rect(pad, pad, pad+d, pad+d)
		switch {
		case selected:
			ring := clip.Stroke{Path: clip.Ellipse(disc.Inset(-gtx.Dp(2))).Path(gtx.Ops), Width: float32(gtx.Dp(2))}
			paint.FillShape(gtx.Ops, pal.accent, ring.Op())
		case c.Hovered():
			ring := clip.Stroke{Path: clip.Ellipse(disc.Inset(-gtx.Dp(2))).Path(gtx.Ops), Width: float32(gtx.Dp(2))}
			paint.FillShape(gtx.Ops, pal.line, ring.Op())
		}
		paint.FillShape(gtx.Ops, pal.line, clip.Ellipse(disc).Op(gtx.Ops))
		paint.FillShape(gtx.Ops, t.Paper(), clip.Ellipse(disc.Inset(1)).Op(gtx.Ops))
		l := material.Caption(v.a.th, "A")
		l.Font.Typeface = bookFace
		l.Font.Weight = font.SemiBold
		l.Color = inkColor(t)
		lg := gtx
		lg.Constraints = layout.Exact(size)
		layout.Center.Layout(lg, l.Layout)
		if gtx.Focused(c) {
			paint.FillShape(gtx.Ops, pal.accent, clip.Stroke{Path: clip.Ellipse(disc.Inset(-gtx.Dp(2))).Path(gtx.Ops), Width: float32(gtx.Dp(2))}.Op())
		}
		return layout.Dimensions{Size: size}
	})
}

// logoMark is the app's mark, drawn like assets/readify.svg: an open book
// on a blue tile. It keeps its brand colors in every theme.
func logoMark(gtx layout.Context, pal palette, size unit.Dp) layout.Dimensions {
	s := gtx.Dp(size)
	rect := image.Rect(0, 0, s, s)
	tile := rgb(0x2f62d9)
	elevate(gtx, pal, rect, s*26/112, elevButton)
	paint.FillShape(gtx.Ops, tile, clip.UniformRRect(rect, s*26/112).Op(gtx.Ops))
	// the SVG's 128-unit canvas, whose tile spans 8..120
	pt := func(x, y float32) f32.Point {
		k := float32(s) / 112
		return f32.Pt((x-8)*k, (y-8)*k)
	}
	page := func(x0, cx float32, col color.NRGBA) {
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(pt(x0, 38))
		p.CubeTo(pt(x0+cx*12, 33), pt(x0+cx*24, 33), pt(64, 41))
		p.LineTo(pt(64, 93))
		p.CubeTo(pt(x0+cx*24, 86), pt(x0+cx*12, 86), pt(x0, 91))
		p.Close()
		paint.FillShape(gtx.Ops, col, clip.Outline{Path: p.End()}.Op())
	}
	page(30, 1, color.NRGBA{255, 255, 255, 255})
	page(98, -1, rgb(0xe3e8f6))
	spine := pt(64, 41)
	paint.FillShape(gtx.Ops, tile, clip.Rect(image.Rect(int(spine.X)-max(1, s/80), int(spine.Y), int(spine.X)+max(1, s/80), int(pt(0, 93).Y))).Op())
	return layout.Dimensions{Size: rect.Size()}
}

// pageTitle is the large serif title of a library page with a line of
// counts under it.
func (a *App) pageTitle(gtx layout.Context, pal palette, title, sub string) layout.Dimensions {
	return layout.Inset{Left: 24, Right: 24, Top: 14, Bottom: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, tsPage, title)
				l.Font.Typeface = bookFace
				l.Font.Weight = font.SemiBold
				l.Color = pal.barFg
				l.MaxLines = 1
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, sub)
				l.Color = pal.barMuted
				return layout.Inset{Top: 2}.Layout(gtx, l.Layout)
			}),
		)
	})
}

// emptyState is the centered message of a view with nothing in it: an
// icon on a soft disc, a title, one sentence and optional actions.
func (a *App) emptyState(gtx layout.Context, pal palette, ic *widget.Icon, title, sub string, actions ...layout.FlexChild) layout.Dimensions {
	return layout.Inset{Top: 40, Bottom: 40, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d := gtx.Dp(64)
				paint.FillShape(gtx.Ops, pal.accentSoft, clip.Ellipse(image.Rect(0, 0, d, d)).Op(gtx.Ops))
				is := gtx.Dp(28)
				o := (d - is) / 2
				st := op.Offset(image.Pt(o, o)).Push(gtx.Ops)
				igtx := gtx
				igtx.Constraints = layout.Exact(image.Pt(is, is))
				ic.Layout(igtx, pal.accent)
				st.Pop()
				return layout.Dimensions{Size: image.Pt(d, d)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, tsLead, title)
				l.Color = pal.barFg
				l.Font.Weight = font.SemiBold
				l.Alignment = text.Middle
				return layout.Inset{Top: 16}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(360))
				l := material.Body2(a.th, sub)
				l.Color = pal.barMuted
				l.Alignment = text.Middle
				return layout.Inset{Top: 6}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(actions) == 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, actions...)
				})
			}),
		)
	})
}

// navRow is a sidebar entry with an icon; click and del may be nil.
func (v *libraryView) navRow(click, del *widget.Clickable, ic *widget.Icon, label, count string, active bool, pal palette) layout.Widget {
	a := v.a
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			row := func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				m := op.Record(gtx.Ops)
				fg := pal.barFg
				dims := layout.Inset{Top: 6, Bottom: 6, Left: 8, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							s := gtx.Dp(18)
							gtx.Constraints = layout.Exact(image.Pt(s, s))
							col := pal.barMuted
							if active {
								col = pal.accent
							}
							return ic.Layout(gtx, col)
						}),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							l := material.Body2(a.th, label)
							l.MaxLines = 1
							l.Color = fg
							if active {
								l.Font.Weight = font.Medium
							}
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if count == "" {
								return layout.Dimensions{}
							}
							l := material.Caption(a.th, count)
							l.Color = pal.faint
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if del == nil || (click != nil && !click.Hovered() && !del.Hovered()) {
								return layout.Dimensions{}
							}
							return layout.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return del.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									s := gtx.Dp(16)
									gtx.Constraints = layout.Exact(image.Pt(s, s))
									pointer.CursorPointer.Add(gtx.Ops)
									return icClose.Layout(gtx, pal.barMuted)
								})
							})
						}),
					)
				})
				call := m.Stop()
				switch {
				case active: // neutral: the accent stays for the screen's one action
					paint.FillShape(gtx.Ops, pal.selected, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
				case click != nil:
					a.hoverFill(gtx, click, image.Rectangle{Max: dims.Size}, gtx.Dp(8), pal)
				}
				call.Add(gtx.Ops)
				return dims
			}
			if click == nil {
				return row(gtx)
			}
			return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				d := row(gtx)
				focusRing(gtx, click, d.Size, gtx.Dp(8), pal)
				return d
			})
		})
	}
}

func (v *libraryView) layoutTopBar(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	// The lists below keep room for their scrollbar on the right; leave
	// the same so the button lines up with the cards.
	right := 24 + material.Scrollbar(a.th, nil).Width()
	return layout.Inset{Top: 16, Bottom: 6, Left: 24, Right: right}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// SpaceBetween keeps "Add books" on the right edge of the content.
		return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(560))
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return inputBox(gtx, pal, gtx.Focused(&v.searchEd), 10, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								s := gtx.Dp(18)
								gtx.Constraints = layout.Exact(image.Pt(s, s))
								return icSearch.Layout(gtx, pal.barMuted)
							}),
							layout.Rigid(layout.Spacer{Width: 8}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								e := material.Editor(a.th, &v.searchEd, "Search titles and the text of every book")
								e.HintColor = pal.barMuted
								e.Color = pal.barFg
								return e.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if v.searchEd.Len() > 0 || gtx.Focused(&v.searchEd) {
									return layout.Dimensions{}
								}
								return v.kbdHint(gtx, "Ctrl K", pal)
							}),
						)
					})
				})
			}),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Rigid(a.secondaryButton(&v.btnAdd, icAdd, "Add books", pal)),
		)
	})
}

func (v *libraryView) kbdHint(gtx layout.Context, s string, pal palette) layout.Dimensions {
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 5, Right: 5, Top: 1, Bottom: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(v.a.th, s)
		l.Color = pal.faint
		l.TextSize = tsLabel
		return l.Layout(gtx)
	})
	call := m.Stop()
	r := gtx.Dp(5)
	paint.FillShape(gtx.Ops, pal.edge, clip.Stroke{Path: clip.UniformRRect(image.Rectangle{Max: d.Size}, r).Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return d
}

func (v *libraryView) layoutAddMenu(gtx layout.Context, pal palette) {
	a := v.a
	if !v.addMenu {
		return
	}
	scrim := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &v.addScrim)
	scrim.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &v.addScrim, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			v.addMenu = false
			return
		}
	}
	w := gtx.Dp(230)
	mg := gtx
	mg.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	m := op.Record(gtx.Ops)
	dims := surfaceCard(mg, pal, 12, elevPopover, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(6).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(a.menuItem(&v.mOpenPDF, icOpen, "Open a PDF…", "Ctrl+O", pal)),
				layout.Rigid(a.menuItem(&v.mAddFolder, icFolder, "Add a folder of books…", "", pal)),
			)
		})
	})
	call := m.Stop()
	right := gtx.Dp(24 + material.Scrollbar(a.th, nil).Width())
	defer op.Offset(image.Pt(gtx.Constraints.Max.X-dims.Size.X-right, gtx.Dp(58))).Push(gtx.Ops).Pop()
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &v.addTag)
	area.Pop()
	defer a.appear(gtx, &v.addMenu, image.Pt(dims.Size.X-gtx.Dp(40), 0))()
	call.Add(gtx.Ops)
}

func (v *libraryView) columns(gtx layout.Context) int {
	avail := gtx.Constraints.Max.X - gtx.Dp(48)
	return max(1, (avail+gtx.Dp(cardGap))/gtx.Dp(cardW+cardGap))
}

func (v *libraryView) layoutGrid(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	cols := v.columns(gtx)
	rows := (len(v.books) + cols - 1) / cols
	var head []layout.Widget
	title, sub := "Library", v.libraryLine()
	switch {
	case v.view == viewReading:
		title, sub = "Reading now", countLine(len(v.books), "book in progress", "books in progress")
	case v.coll != 0:
		for _, c := range v.colls {
			if c.ID == v.coll {
				title = c.Name
			}
		}
		sub = countLine(len(v.books), "book", "books")
	}
	showHero := v.hero != nil && v.view == viewAll && v.coll == 0
	head = append(head, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 24, Right: 24, Top: 14, Bottom: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.End}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Label(a.th, tsPage, title)
							l.Font.Typeface = bookFace
							l.Font.Weight = font.SemiBold
							l.Color = pal.barFg
							l.MaxLines = 1
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Body2(a.th, sub)
							l.Color = pal.barMuted
							return layout.Inset{Top: 2}.Layout(gtx, l.Layout)
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if showHero {
						return layout.Dimensions{} // the sort sits above the grid instead
					}
					return a.segmented(gtx, v.btnSort[:], []string{"Recent", "Title", "Added"}, int(v.sort), false, pal)
				}),
			)
		})
	})
	if showHero {
		head = append(head, func(gtx layout.Context) layout.Dimensions { return v.layoutHero(gtx, pal) })
		head = append(head, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 24, Right: 24, Top: 30, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Label(a.th, tsSection, "All books")
						l.Font.Typeface = bookFace
						l.Font.Weight = font.SemiBold
						l.Color = pal.barFg
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.segmented(gtx, v.btnSort[:], []string{"Recent", "Title", "Added"}, int(v.sort), false, pal)
					}),
				)
			})
		})
	}
	empty := len(v.books) == 0
	total := len(head) + rows
	if empty {
		total++
	}
	return material.List(a.th, &v.grid).Layout(gtx, total, func(gtx layout.Context, i int) layout.Dimensions {
		if i < len(head) {
			return head[i](gtx)
		}
		if empty {
			return v.layoutEmpty(gtx, pal)
		}
		row := i - len(head)
		return layout.Inset{Left: 24, Right: 24, Bottom: cardGap}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			var children []layout.FlexChild
			for c := 0; c < cols; c++ {
				k := row*cols + c
				if k >= len(v.books) {
					break
				}
				if c > 0 {
					children = append(children, layout.Rigid(layout.Spacer{Width: cardGap}.Layout))
				}
				b := v.books[k]
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.layoutCard(gtx, pal, b) }))
			}
			return layout.Flex{Alignment: layout.Start}.Layout(gtx, children...)
		})
	})
}

func (v *libraryView) layoutEmpty(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	switch {
	case v.view == viewReading:
		return a.emptyState(gtx, pal, icClock, "Nothing in progress",
			"Books you have started and not finished show up here.")
	case v.coll != 0:
		return a.emptyState(gtx, pal, icTag, "This collection is empty",
			"Right-click a book in “All books” and choose this collection to add it here.")
	}
	return a.emptyState(gtx, pal, icBooks, "Your library is empty",
		"Open a PDF, or add a folder and readify keeps it in sync: new books appear on their own.",
		layout.Rigid(a.primaryButton(&v.btnEmptyOpen, icOpen, "Open a PDF…", pal)),
		layout.Rigid(layout.Spacer{Width: 8}.Layout),
		layout.Rigid(a.flatButton(&v.btnEmptyFolder, "Add a folder…", false, pal)),
	)
}

// layoutHero is the "Continue reading" band: a deep field in the book's
// own cover color (Apple Books, Readwise), the cover large and lifted off
// it, white type and a white pill to resume.
func (v *libraryView) layoutHero(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	b := *v.hero
	frac, st, _, _ := a.progress(b)
	var tr pace.Tracker
	tr.Restore(pace.State{SecondsPerPage: st.PaceSPP, Samples: st.PaceN})
	cur := st.CurrentPage()
	left := pace.Format(tr.Remaining(float64(st.PageCount - cur - 1)))
	meta := fmt.Sprintf("%d%%  ·  Page %d of %d  ·  about %s left", int(frac*100+0.5), cur+1, st.PageCount, left)
	from, to := v.bandColors(b)
	title, author := bookNames(b)
	white := color.NRGBA{255, 255, 255, 255}
	soft := color.NRGBA{255, 255, 255, 190}
	const radius = 22
	return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: 28, Bottom: 28, Left: 32, Right: 32}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := gtx.Dp(124)
					size := image.Pt(w, w*3/2)
					// a deeper shadow: the book sits on a colored field
					softShadow(gtx, palette{shadow: color.NRGBA{A: 40}}, image.Rectangle{Max: size}, gtx.Dp(6), 2, 4, 0.18)
					softShadow(gtx, palette{shadow: color.NRGBA{A: 40}}, image.Rectangle{Max: size}, gtx.Dp(6), 12, 28, 0.22)
					return v.layoutCover(gtx, pal, b, size, false)
				}),
				layout.Rigid(layout.Spacer{Width: 32}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(a.th, "Continue reading")
							l.Color = soft
							l.Font.Weight = font.SemiBold
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Label(a.th, tsHero, title)
							l.Font.Typeface = bookFace
							l.Color = white
							l.Font.Weight = font.SemiBold
							l.MaxLines = 2
							return layout.Inset{Top: 6}.Layout(gtx, l.Layout)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if author == "" {
								return layout.Dimensions{}
							}
							l := material.Body1(a.th, author)
							l.Color = soft
							return layout.Inset{Top: 4}.Layout(gtx, l.Layout)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: 22, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								w := min(gtx.Constraints.Max.X, gtx.Dp(320))
								h := gtx.Dp(4)
								paint.FillShape(gtx.Ops, color.NRGBA{255, 255, 255, 64}, clip.UniformRRect(image.Rect(0, 0, w, h), h/2).Op(gtx.Ops))
								paint.FillShape(gtx.Ops, white, clip.UniformRRect(image.Rect(0, 0, max(h, int(float64(w)*frac)), h), h/2).Op(gtx.Ops))
								return layout.Dimensions{Size: image.Pt(w, h)}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(a.th, meta)
							l.Color = soft
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: 20}.Layout(gtx, a.pillButton(&v.btnResume, icOpenBook, "Resume reading", white, from))
						}),
					)
				}),
			)
		})
		call := m.Stop()
		rect := image.Rectangle{Max: dims.Size}
		r := gtx.Dp(radius)
		elevate(gtx, pal, rect, r, elevCard)
		cl := clip.UniformRRect(rect, r).Push(gtx.Ops)
		paint.LinearGradientOp{
			Stop1: f32.Pt(0, 0), Color1: from,
			Stop2: f32.Pt(float32(dims.Size.X), float32(dims.Size.Y)), Color2: to,
		}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		// light from the top left, so the field reads as a surface
		paint.LinearGradientOp{
			Stop1: f32.Pt(0, 0), Color1: color.NRGBA{255, 255, 255, 12},
			Stop2: f32.Pt(0, float32(dims.Size.Y)), Color2: color.NRGBA{255, 255, 255, 0},
		}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		cl.Pop()
		call.Add(gtx.Ops)
		return dims
	})
}

// bandColors is the field behind a featured book: its cover color, made
// deep enough for white text, shading to a neighboring hue.
func (v *libraryView) bandColors(b library.Book) (from, to color.NRGBA) {
	tint := placeholderColor(b.Title)
	if e, ok := v.covers.get(covers.Path(b.Path, b.Size, b.ModTime)); ok {
		tint = e.tint
	}
	h, s, _ := rgbToHSL(float64(tint.R)/255, float64(tint.G)/255, float64(tint.B)/255)
	s = math.Min(0.7, math.Max(0.45, s))
	c := func(h, s, l float64) color.NRGBA {
		r, g, b := hslToRGB(math.Mod(h+360, 360), s, l)
		return color.NRGBA{uint8(r*255 + 0.5), uint8(g*255 + 0.5), uint8(b*255 + 0.5), 255}
	}
	return c(h, s, 0.34), c(h-12, s, 0.20)
}

// bookNames is a book's title and author for display; a file-name title
// like "Gramática Latina - Napoleao Almeida" gives both.
func bookNames(b library.Book) (title, author string) {
	title, author = librarian.CleanTitle(b.Title), strings.TrimSpace(b.Author)
	if author == "" {
		title, author = librarian.SplitTitle(title)
	}
	return title, author
}

// libraryLine is the line under "Library": how many books, how many open.
func (v *libraryView) libraryLine() string {
	s := countLine(len(v.all), "book", "books")
	if v.reading > 0 {
		s += fmt.Sprintf(" · %d in progress", v.reading)
	}
	return s
}

func countLine(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// coverWash tints the left of a card with the book's cover color, fading
// out toward the right, so each book's card has its own atmosphere.
func (v *libraryView) coverWash(gtx layout.Context, pal palette, b library.Book, size image.Point, radius int) {
	e, ok := v.covers.get(covers.Path(b.Path, b.Size, b.ModTime))
	tint := placeholderColor(b.Title)
	if ok {
		tint = e.tint
	}
	strength := float32(0.22)
	switch v.a.theme() {
	case imgproc.ThemeDark:
		strength = 0.30
	case imgproc.ThemeSepia:
		strength = 0.16
	}
	from, to := tint, tint
	from.A = uint8(255 * strength)
	to.A = 0
	defer clip.UniformRRect(image.Rectangle{Max: size}, radius).Push(gtx.Ops).Pop()
	paint.LinearGradientOp{
		Stop1: f32.Pt(0, 0), Color1: from,
		Stop2: f32.Pt(float32(size.X), 0), Color2: to,
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

func (v *libraryView) layoutCard(gtx layout.Context, pal palette, b library.Book) layout.Dimensions {
	a := v.a
	c := v.card(b.ID)
	w := gtx.Dp(cardW)
	coverH := w * 3 / 2
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w

	frac, _, started, finished := a.progress(b)
	// second line: who wrote it, and where you are when the bar can't say
	var parts []string
	switch {
	case v.missing[b.ID]:
		parts = append(parts, "File not found")
	case finished:
		parts = append(parts, "Finished")
	case started:
		parts = append(parts, fmt.Sprintf("%d%%", int(frac*100+0.5)))
	}
	title, author := bookNames(b)
	if author != "" && !v.missing[b.ID] {
		parts = append(parts, author)
	}
	status := strings.Join(parts, " · ")

	return c.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(w, coverH)
				d := v.layoutCover(gtx, pal, b, size, c.click.Hovered())
				if started && !finished {
					// progress along the foot of the cover, like a ribbon
					r := gtx.Dp(6)
					h := gtx.Dp(4)
					cl := clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops)
					paint.FillShape(gtx.Ops, color.NRGBA{A: 110}, clip.Rect(image.Rect(0, size.Y-h, size.X, size.Y)).Op())
					paint.FillShape(gtx.Ops, color.NRGBA{255, 255, 255, 235}, clip.Rect(image.Rect(0, size.Y-h, max(h, int(float64(size.X)*frac)), size.Y)).Op())
					cl.Pop()
				}
				if f := a.hoverAmount(gtx, &c.click); f > 0 {
					paint.FillShape(gtx.Ops, color.NRGBA{255, 255, 255, uint8(28 * f)}, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(6)).Op(gtx.Ops))
				}
				focusRing(gtx, &c.click, d.Size, gtx.Dp(6), pal)
				return d
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 15, title)
				l.Font.Typeface = bookFace
				l.MaxLines = 2
				l.Color = pal.barFg
				l.Font.Weight = font.SemiBold
				return layout.Inset{Top: 12}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if status == "" {
					return layout.Dimensions{}
				}
				l := material.Caption(a.th, status)
				l.MaxLines = 1
				l.Color = pal.barMuted
				return layout.Inset{Top: 3}.Layout(gtx, l.Layout)
			}),
		)
		// right-click target covering the card
		area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
		event.Op(gtx.Ops, &c.menu)
		area.Pop()
		return dims
	})
}

// layoutHighlights lists the highlights of every book, newest first.
func (v *libraryView) layoutHighlights(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	v.hlList.Axis = layout.Vertical
	n := len(v.hlRows)
	count := n + 1
	if n == 0 {
		count = 2 // title, then the empty state
	}
	return material.List(a.th, &v.hlList).Layout(gtx, count, func(gtx layout.Context, i int) layout.Dimensions {
		if i == 0 {
			sub := countLine(n, "highlight across your books", "highlights across your books")
			if n == 0 {
				sub = "Passages you mark while reading, newest first"
			}
			return a.pageTitle(gtx, pal, "Highlights", sub)
		}
		if n == 0 {
			return a.emptyState(gtx, pal, icHighlight, "No highlights yet",
				"Select text while reading and pick a color. Every highlight and note you make shows up here, across all your books.")
		}
		r := v.hlRows[i-1]
		return layout.Inset{Left: 24, Right: 24, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return r.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return surfaceCard(gtx, pal, 10, elevFlat, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					d := layout.Inset{Top: 14, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								l := material.Body1(a.th, r.ann.Text)
								l.Font.Typeface = reflowSerif
								l.Color = pal.barFg
								l.MaxLines = 4
								return l.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if strings.TrimSpace(r.ann.Note) == "" {
									return layout.Dimensions{}
								}
								l := material.Body2(a.th, r.ann.Note)
								l.Color = pal.accent
								l.MaxLines = 4
								return layout.Inset{Top: 6}.Layout(gtx, l.Layout)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions { return colorDot(gtx, swatch(r.ann.Color), 8) }),
										layout.Rigid(layout.Spacer{Width: 8}.Layout),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											l := material.Caption(a.th, r.title+" · page "+r.page)
											l.Color = pal.barMuted
											l.MaxLines = 1
											return l.Layout(gtx)
										}),
									)
								})
							}),
						)
					})
					a.hoverFill(gtx, &r.click, image.Rectangle{Max: d.Size}, gtx.Dp(10), pal)
					return d
				})
			})
		})
	})
}
