package ui

// Design system: colors per theme, the UI font, icons and the small set of
// controls every screen is built from, so the whole app looks consistent.

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/sneto/reader/internal/imgproc"
)

// uiFace is the interface font: Inter when installed, else Noto Sans.
const uiFace font.Typeface = "Inter, Noto Sans, Cantarell, sans-serif"

// Type scale: every text size in the interface comes from here.
const (
	tsLabel   unit.Sp = 10.5 // uppercase section labels and eyebrows (semibold)
	tsCaption unit.Sp = 12   // secondary lines, counts, shortcuts
	tsBody    unit.Sp = 14   // interface text (the theme's default)
	tsLead    unit.Sp = 16   // section headings, editors
	tsTitle   unit.Sp = 19   // book titles in focus (hero, top bar)
	tsDisplay unit.Sp = 22   // the readify wordmark
)

// bookFace is for things that are books (titles, quotes); the interface
// itself stays in uiFace. The same serif reflow uses for reading.
const bookFace = reflowSerif

// focusRing outlines a control that has keyboard focus (Tab), so keyboard
// users always see where they are.
func focusRing(gtx layout.Context, c *widget.Clickable, size image.Point, radius int, pal palette) {
	if !gtx.Focused(c) {
		return
	}
	w := gtx.Dp(2)
	r := image.Rectangle{Max: size}.Inset(-w)
	paint.FillShape(gtx.Ops, pal.accent, clip.Stroke{Path: clip.UniformRRect(r, radius+w).Path(gtx.Ops), Width: float32(w)}.Op())
}

// tag identifies an event handler (Gio tells handlers apart by address).
// It must not be an empty struct: Go may give empty fields that sit next
// to each other the same address, which made unrelated handlers share
// clicks (a click outside a panel was taken by the progress bar).
type tag struct{ _ byte }

// palette holds the colors of one theme. The old names (bar, barFg, …)
// are kept; they read as "chrome", "text", "secondary text".
type palette struct {
	bar        color.NRGBA // toolbars
	barFg      color.NRGBA // main text
	barMuted   color.NRGBA // secondary text
	accent     color.NRGBA
	accentSoft color.NRGBA // selected items, active icon backgrounds
	onAccent   color.NRGBA // text on accent
	sidebar    color.NRGBA
	hover      color.NRGBA // translucent hover overlay
	bg         color.NRGBA // window background (library, around pages)
	surface    color.NRGBA // cards, popovers, inputs
	line       color.NRGBA // hairlines and borders
	track      color.NRGBA // progress tracks, switch off
	shadow     color.NRGBA
}

func (a *App) palette() palette {
	switch a.theme() {
	case imgproc.ThemeDark:
		// ink-blue night: greys tinted toward the accent, never pure black
		return palette{
			bar: rgb(0x171a21), barFg: rgb(0xe7eaf0), barMuted: rgb(0x959caa),
			accent: rgb(0x7fa8ff), accentSoft: rgb(0x1f2b45), onAccent: rgb(0x0b1020),
			sidebar: rgb(0x14171d), hover: color.NRGBA{200, 215, 255, 16},
			bg: rgb(0x101318), surface: rgb(0x1e222a), line: rgb(0x2a2f39),
			track: rgb(0x333946), shadow: color.NRGBA{A: 120},
		}
	case imgproc.ThemeSepia:
		return palette{
			bar: rgb(0xf1e8d6), barFg: rgb(0x3b2e1e), barMuted: rgb(0x6f604a),
			accent: rgb(0x9c5b1e), accentSoft: rgb(0xe6d9be), onAccent: rgb(0xfdf8ee),
			sidebar: rgb(0xece2cd), hover: color.NRGBA{60, 40, 10, 18},
			bg: rgb(0xe9dfca), surface: rgb(0xfbf6ec), line: rgb(0xdccfb3),
			track: rgb(0xe3d6bc), shadow: color.NRGBA{60, 40, 10, 60},
		}
	default:
		// cool paper-white: greys leaning toward the ink-blue accent
		return palette{
			bar: rgb(0xfafbfd), barFg: rgb(0x161a22), barMuted: rgb(0x566072),
			accent: rgb(0x2958c9), accentSoft: rgb(0xe1e8f8), onAccent: rgb(0xffffff),
			sidebar: rgb(0xeaedf3), hover: color.NRGBA{20, 40, 90, 14},
			bg: rgb(0xf3f5f9), surface: rgb(0xffffff), line: rgb(0xdce1ea),
			track: rgb(0xe2e7ef), shadow: color.NRGBA{16, 24, 40, 40},
		}
	}
}

// ---------------------------------------------------------------- icons

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return ic
}

var (
	icBack      = mustIcon(icons.NavigationArrowBack)
	icContents  = mustIcon(icons.EditorFormatListBulleted)
	icSearch    = mustIcon(icons.ActionSearch)
	icText      = mustIcon(icons.EditorFormatSize)
	icListen    = mustIcon(icons.HardwareHeadset)
	icBookmark  = mustIcon(icons.ActionBookmark)
	icBookmarkO = mustIcon(icons.ActionBookmarkBorder)
	icMore      = mustIcon(icons.NavigationMoreHoriz)
	icBooks     = mustIcon(icons.AVLibraryBooks)
	icClock     = mustIcon(icons.ActionSchedule)
	icHighlight = mustIcon(icons.EditorBorderColor)
	icFolder    = mustIcon(icons.FileFolder)
	icTag       = mustIcon(icons.ActionLabel)
	icAdd       = mustIcon(icons.ContentAdd)
	icPrev      = mustIcon(icons.AVSkipPrevious)
	icPause     = mustIcon(icons.AVPause)
	icPlay      = mustIcon(icons.AVPlayArrow)
	icNext      = mustIcon(icons.AVSkipNext)
	icClose     = mustIcon(icons.NavigationClose)
	icSettings  = mustIcon(icons.ActionSettings)
	icHelp      = mustIcon(icons.ActionHelpOutline)
	icFull      = mustIcon(icons.NavigationFullscreen)
	icExport    = mustIcon(icons.FileFileDownload)
	icScan      = mustIcon(icons.ActionFindInPage)
	icOpen      = mustIcon(icons.ActionBook)
	icReturn    = mustIcon(icons.NavigationArrowBack)
)

// ---------------------------------------------------------------- controls

// iconButton is a square, quiet button with an icon; active ones are
// tinted with the accent.
func (a *App) iconButton(c *widget.Clickable, ic *widget.Icon, active bool, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Dp(34)
			r := gtx.Dp(8)
			switch {
			case active:
				paint.FillShape(gtx.Ops, pal.accentSoft, clip.UniformRRect(image.Rect(0, 0, sz, sz), r).Op(gtx.Ops))
			case c.Hovered():
				paint.FillShape(gtx.Ops, pal.hover, clip.UniformRRect(image.Rect(0, 0, sz, sz), r).Op(gtx.Ops))
			}
			col := pal.barFg
			if active {
				col = pal.accent
			}
			is := gtx.Dp(20)
			o := (sz - is) / 2
			t := op.Offset(image.Pt(o, o)).Push(gtx.Ops)
			igtx := gtx
			igtx.Constraints = layout.Exact(image.Pt(is, is))
			ic.Layout(igtx, col)
			t.Pop()
			pointer.CursorPointer.Add(gtx.Ops)
			focusRing(gtx, c, image.Pt(sz, sz), r, pal)
			return layout.Dimensions{Size: image.Pt(sz, sz)}
		})
	}
}

// flatButton is a compact text button; active ones are highlighted.
func (a *App) flatButton(c *widget.Clickable, label string, active bool, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{} // size to content so rows can center it
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, label)
				l.Color = pal.barFg
				if active {
					l.Color = pal.accent
					l.Font.Weight = font.Medium
				}
				return l.Layout(gtx)
			})
			call := m.Stop()
			switch {
			case active:
				paint.FillShape(gtx.Ops, pal.accentSoft, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
			case c.Hovered():
				paint.FillShape(gtx.Ops, pal.hover, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, dims.Size, gtx.Dp(8), pal)
			return dims
		})
	}
}

// primaryButton is the filled accent button for a screen's main action.
func (a *App) primaryButton(c *widget.Clickable, ic *widget.Icon, label string, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 8, Bottom: 8, Left: 12, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if ic == nil {
							return layout.Dimensions{}
						}
						s := gtx.Dp(18)
						gtx.Constraints = layout.Exact(image.Pt(s, s))
						d := ic.Layout(gtx, pal.onAccent)
						d.Size.X += gtx.Dp(6)
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(a.th, label)
						l.Color = pal.onAccent
						l.Font.Weight = font.SemiBold
						return l.Layout(gtx)
					}),
				)
			})
			call := m.Stop()
			bg := pal.accent
			if c.Hovered() {
				bg = mix(bg, pal.barFg, 0.12)
			}
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(9)).Op(gtx.Ops))
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, dims.Size, gtx.Dp(9), pal)
			return dims
		})
	}
}

// segmented draws mutually exclusive options; it returns the clicked
// index or -1. clicks must have len(labels) entries.
func (a *App) segmented(gtx layout.Context, clicks []widget.Clickable, labels []string, selected int, fill bool, pal palette) layout.Dimensions {
	pad := gtx.Dp(2)
	m := op.Record(gtx.Ops)
	cg := gtx
	cg.Constraints.Min = image.Point{}
	if fill {
		cg.Constraints.Min.X = gtx.Constraints.Max.X
	}
	var children []layout.FlexChild
	for i := range labels {
		i := i
		w := func(gtx layout.Context) layout.Dimensions {
			return clicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				m := op.Record(gtx.Ops)
				d := layout.Inset{Top: 5, Bottom: 5, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, labels[i])
					l.Color = pal.barMuted
					l.Alignment = text.Middle
					l.MaxLines = 1
					if i == selected {
						l.Color = pal.barFg
						l.Font.Weight = font.Medium
					}
					if fill {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return l.Layout(gtx)
				})
				call := m.Stop()
				if i == selected {
					rr := gtx.Dp(7)
					paint.FillShape(gtx.Ops, pal.shadow, clip.UniformRRect(image.Rectangle{Min: image.Pt(0, 1), Max: d.Size.Add(image.Pt(0, 1))}, rr).Op(gtx.Ops))
					paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(image.Rectangle{Max: d.Size}, rr).Op(gtx.Ops))
				} else if clicks[i].Hovered() {
					paint.FillShape(gtx.Ops, pal.hover, clip.UniformRRect(image.Rectangle{Max: d.Size}, gtx.Dp(7)).Op(gtx.Ops))
				}
				pointer.CursorPointer.Add(gtx.Ops)
				call.Add(gtx.Ops)
				focusRing(gtx, &clicks[i], d.Size, gtx.Dp(7), pal)
				return d
			})
		}
		if fill {
			children = append(children, layout.Flexed(1, w))
		} else {
			children = append(children, layout.Rigid(w))
		}
	}
	dims := layout.UniformInset(unit.Dp(2)).Layout(cg, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx, children...)
	})
	call := m.Stop()
	paint.FillShape(gtx.Ops, pal.track, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(9)).Op(gtx.Ops))
	_ = pad
	call.Add(gtx.Ops)
	return dims
}

// toggleRow is "Label ......... [switch]".
func (a *App) toggleRow(gtx layout.Context, c *widget.Clickable, label string, on bool, pal palette) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Inset{Top: 5, Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					l := material.Body2(a.th, label)
					l.Color = pal.barFg
					return l.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w, h := gtx.Dp(32), gtx.Dp(18)
					bg := pal.track
					if on {
						bg = pal.accent
					}
					paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rect(0, 0, w, h), h/2).Op(gtx.Ops))
					k := h - gtx.Dp(4)
					x := gtx.Dp(2)
					if on {
						x = w - k - gtx.Dp(2)
					}
					paint.FillShape(gtx.Ops, rgb(0xffffff), clip.Ellipse(image.Rect(x, gtx.Dp(2), x+k, gtx.Dp(2)+k)).Op(gtx.Ops))
					focusRing(gtx, c, image.Pt(w, h), h/2, pal)
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
			)
		})
	})
}

// sectionLabel is the small uppercase heading inside panels and sidebars.
func (a *App) sectionLabel(text string, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(a.th, text)
		l.Color = pal.barMuted
		l.Font.Weight = font.SemiBold
		l.TextSize = tsLabel
		return l.Layout(gtx)
	}
}

// surfaceCard draws a rounded surface with a soft shadow behind w (recorded).
func surfaceCard(gtx layout.Context, pal palette, radius unit.Dp, elevated bool, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	r := gtx.Dp(radius)
	rect := image.Rectangle{Max: dims.Size}
	if elevated {
		for i, a := range []uint8{pal.shadow.A / 3, pal.shadow.A / 2} {
			sh := pal.shadow
			sh.A = a
			off := gtx.Dp(unit.Dp(2 + 3*i))
			paint.FillShape(gtx.Ops, sh, clip.UniformRRect(rect.Add(image.Pt(0, off)).Inset(-i), r).Op(gtx.Ops))
		}
	}
	paint.FillShape(gtx.Ops, pal.line, clip.UniformRRect(rect.Inset(-1), r+1).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(rect, r).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
}

// menuItem is one row of a dropdown menu: icon, label, shortcut hint.
func (a *App) menuItem(c *widget.Clickable, ic *widget.Icon, label, hint string, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			d := layout.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						s := gtx.Dp(18)
						gtx.Constraints = layout.Exact(image.Pt(s, s))
						if ic == nil {
							return layout.Dimensions{Size: image.Pt(s, s)}
						}
						return ic.Layout(gtx, pal.barMuted)
					}),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(a.th, label)
						l.Color = pal.barFg
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if hint == "" {
							return layout.Dimensions{}
						}
						l := material.Caption(a.th, hint)
						l.Color = pal.barMuted
						return layout.Inset{Left: 12}.Layout(gtx, l.Layout)
					}),
				)
			})
			call := m.Stop()
			if c.Hovered() {
				paint.FillShape(gtx.Ops, pal.hover, clip.UniformRRect(image.Rectangle{Max: d.Size}, gtx.Dp(7)).Op(gtx.Ops))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, d.Size, gtx.Dp(7), pal)
			return d
		})
	}
}

// swatchChoice is one theme sample ("Aa" on the theme's paper).
func (a *App) swatchChoice(gtx layout.Context, c *widget.Clickable, t imgproc.Theme, selected bool, pal palette) layout.Dimensions {
	paper := t.Paper()
	ink := inkColor(t)
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		w := gtx.Constraints.Max.X
		h := gtx.Dp(38)
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				r := gtx.Dp(9)
				rect := image.Rect(0, 0, w, h)
				ring, inset := pal.line, 1
				if selected {
					ring, inset = pal.accent, gtx.Dp(2)
				}
				paint.FillShape(gtx.Ops, ring, clip.UniformRRect(rect, r).Op(gtx.Ops))
				paint.FillShape(gtx.Ops, paper, clip.UniformRRect(rect.Inset(inset), max(0, r-inset)).Op(gtx.Ops))
				focusRing(gtx, c, image.Pt(w, h), r, pal)
				l := material.Body1(a.th, "Aa")
				l.Font.Typeface = reflowSerif
				l.Color = ink
				lg := gtx
				lg.Constraints = layout.Exact(image.Pt(w, h))
				layout.Center.Layout(lg, l.Layout)
				return layout.Dimensions{Size: image.Pt(w, h)}
			}),
			layout.Rigid(layout.Spacer{Height: 4}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, t.String())
				l.Color = pal.barFg
				return l.Layout(gtx)
			}),
		)
	})
}

// mix blends b into a by t (0..1).
func mix(a, b color.NRGBA, t float32) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8(float32(x)*(1-t) + float32(y)*t) }
	return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), a.A}
}
