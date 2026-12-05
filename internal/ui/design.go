package ui

// Design system: colors per theme, the UI font, icons and the small set of
// controls every screen is built from, so the whole app looks consistent.

import (
	"gioui.org/f32"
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
	tsSection unit.Sp = 20   // section headings in the book face
	tsHero    unit.Sp = 28   // the featured book's title
	tsPage    unit.Sp = 34   // page titles ("Library")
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
	faint      color.NRGBA // third text tone: counts, shortcuts, metadata
	edge       color.NRGBA // translucent hairline around surfaces
	selected   color.NRGBA // neutral fill of the selected row
	topLight   color.NRGBA // 1px light along the top of raised surfaces (dark)
}

var allThemes = []imgproc.Theme{imgproc.ThemeLight, imgproc.ThemeSepia, imgproc.ThemeDark, imgproc.ThemeNight}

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
			faint: rgb(0x6b7281), edge: color.NRGBA{255, 255, 255, 20},
			selected: color.NRGBA{200, 215, 255, 16}, topLight: color.NRGBA{255, 255, 255, 16},
		}
	case imgproc.ThemeNight:
		// warm near-black with amber ink for evening reading
		return palette{
			bar: rgb(0x15110d), barFg: rgb(0xf4d094), barMuted: rgb(0xaa8e64),
			accent: rgb(0xe5a145), accentSoft: rgb(0x382816), onAccent: rgb(0x181108),
			sidebar: rgb(0x120f0b), hover: color.NRGBA{240, 190, 120, 18},
			bg: rgb(0x0e0c09), surface: rgb(0x1d1712), line: rgb(0x2d241b),
			track: rgb(0x382d22), shadow: color.NRGBA{A: 130},
			faint: rgb(0x7c6649), edge: color.NRGBA{245, 210, 160, 22},
			selected: color.NRGBA{240, 190, 120, 18}, topLight: color.NRGBA{245, 210, 160, 16},
		}
	case imgproc.ThemeSepia:
		return palette{
			bar: rgb(0xf1e8d6), barFg: rgb(0x3b2e1e), barMuted: rgb(0x6f604a),
			accent: rgb(0x9c5b1e), accentSoft: rgb(0xe6d9be), onAccent: rgb(0xfdf8ee),
			sidebar: rgb(0xece2cd), hover: color.NRGBA{60, 40, 10, 18},
			bg: rgb(0xe9dfca), surface: rgb(0xfbf6ec), line: rgb(0xdccfb3),
			track: rgb(0xe3d6bc), shadow: color.NRGBA{60, 40, 10, 60},
			faint: rgb(0x9a8b72), edge: color.NRGBA{60, 40, 10, 34},
			selected: color.NRGBA{60, 40, 10, 24},
		}
	default:
		// cool paper-white: greys leaning toward the ink-blue accent
		return palette{
			bar: rgb(0xfafbfd), barFg: rgb(0x161a22), barMuted: rgb(0x566072),
			accent: rgb(0x2958c9), accentSoft: rgb(0xe1e8f8), onAccent: rgb(0xffffff),
			sidebar: rgb(0xeaedf3), hover: color.NRGBA{20, 40, 90, 14},
			bg: rgb(0xf3f5f9), surface: rgb(0xffffff), line: rgb(0xdce1ea),
			track: rgb(0xe2e7ef), shadow: color.NRGBA{16, 24, 40, 40},
			faint: rgb(0x8a93a3), edge: color.NRGBA{16, 24, 40, 24},
			selected: color.NRGBA{20, 40, 90, 20},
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
	icHighlight = mustIcon(icons.EditorFormatQuote)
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
	icOpenBook  = mustIcon(icons.CommunicationImportContacts)
	icReturn    = mustIcon(icons.NavigationArrowBack)
)

// ---------------------------------------------------------------- controls

// iconButton is a square, quiet button with an icon; active ones are
// tinted with the accent.
func (a *App) iconButton(c *widget.Clickable, ic *widget.Icon, active bool, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			hit := gtx.Dp(40) // click target; the visible square is smaller
			sz := gtx.Dp(36)
			r := gtx.Dp(9)
			inset := (hit - sz) / 2
			t := pressScale(gtx, c, image.Pt(hit, hit))
			defer t.Pop()
			o0 := op.Offset(image.Pt(inset, inset)).Push(gtx.Ops)
			defer o0.Pop()
			switch {
			case active:
				paint.FillShape(gtx.Ops, pal.accentSoft, clip.UniformRRect(image.Rect(0, 0, sz, sz), r).Op(gtx.Ops))
			default:
				a.hoverFill(gtx, c, image.Rect(0, 0, sz, sz), r, pal)
			}
			col := pal.barFg
			if active {
				col = pal.accent
			}
			is := gtx.Dp(20)
			o := (sz - is) / 2
			io := op.Offset(image.Pt(o, o)).Push(gtx.Ops)
			igtx := gtx
			igtx.Constraints = layout.Exact(image.Pt(is, is))
			ic.Layout(igtx, col)
			io.Pop()
			pointer.CursorPointer.Add(gtx.Ops)
			focusRing(gtx, c, image.Pt(sz, sz), r, pal)
			a.buttonTip(gtx, c, image.Pt(sz, sz), active, pal)
			return layout.Dimensions{Size: image.Pt(hit, hit)}
		})
	}
}

// flatButton is a compact text button; active ones are highlighted.
func (a *App) flatButton(c *widget.Clickable, label string, active bool, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{} // size to content so rows can center it
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(a.th, label)
				l.Color = pal.barFg
				if active {
					l.Color = pal.accent
					l.Font.Weight = font.Medium
				}
				return l.Layout(gtx)
			})
			call := m.Stop()
			t := pressScale(gtx, c, dims.Size)
			defer t.Pop()
			switch {
			case active:
				paint.FillShape(gtx.Ops, pal.accentSoft, clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8)).Op(gtx.Ops))
			default:
				a.hoverFill(gtx, c, image.Rectangle{Max: dims.Size}, gtx.Dp(8), pal)
			}
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, dims.Size, gtx.Dp(8), pal)
			return dims
		})
	}
}

// secondaryButton is a neutral button for actions that aren't the screen's
// main one: surface fill and a hairline, text in the text color.
func (a *App) secondaryButton(c *widget.Clickable, ic *widget.Icon, label string, pal palette) layout.Widget {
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
						d := ic.Layout(gtx, pal.barMuted)
						d.Size.X += gtx.Dp(6)
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(a.th, label)
						l.Color = pal.barFg
						l.Font.Weight = font.Medium
						return l.Layout(gtx)
					}),
				)
			})
			call := m.Stop()
			t := pressScale(gtx, c, dims.Size)
			defer t.Pop()
			rr := gtx.Dp(9)
			rect := image.Rectangle{Max: dims.Size}
			if !c.Pressed() {
				elevate(gtx, pal, rect, rr, elevButton)
			}
			paint.FillShape(gtx.Ops, pal.edge, clip.UniformRRect(rect.Inset(-1), rr+1).Op(gtx.Ops))
			paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(rect, rr).Op(gtx.Ops))
			topLight(gtx, pal, rect, rr)
			a.hoverFill(gtx, c, rect, rr, pal)
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			focusRing(gtx, c, dims.Size, rr, pal)
			return dims
		})
	}
}

// pillButton is a fully rounded button in given colors, for use on a
// colored field (the "Continue reading" band).
func (a *App) pillButton(c *widget.Clickable, ic *widget.Icon, label string, bg, fg color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if ic == nil {
							return layout.Dimensions{}
						}
						s := gtx.Dp(18)
						gtx.Constraints = layout.Exact(image.Pt(s, s))
						d := ic.Layout(gtx, fg)
						d.Size.X += gtx.Dp(8)
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(a.th, label)
						l.Color = fg
						l.Font.Weight = font.SemiBold
						return l.Layout(gtx)
					}),
				)
			})
			call := m.Stop()
			t := pressScale(gtx, c, dims.Size)
			defer t.Pop()
			rect := image.Rectangle{Max: dims.Size}
			rr := dims.Size.Y / 2
			fill := bg
			if f := a.hoverAmount(gtx, c); f > 0 {
				fill = mix(bg, fg, 0.08*f)
			}
			paint.FillShape(gtx.Ops, fill, clip.UniformRRect(rect, rr).Op(gtx.Ops))
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			if gtx.Focused(c) {
				w := gtx.Dp(2)
				paint.FillShape(gtx.Ops, bg, clip.Stroke{Path: clip.UniformRRect(rect.Inset(-w-1), rr+w+1).Path(gtx.Ops), Width: float32(w)}.Op())
			}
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
			dims := layout.Inset{Top: 9, Bottom: 9, Left: 13, Right: 15}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
			t := pressScale(gtx, c, dims.Size)
			defer t.Pop()
			bg := pal.accent
			if c.Hovered() {
				bg = mix(bg, pal.barFg, 0.10)
			}
			rr := gtx.Dp(9)
			rect := image.Rectangle{Max: dims.Size}
			if !c.Pressed() {
				elevate(gtx, pal, rect, rr, elevButton)
			}
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, rr).Op(gtx.Ops))
			// a hairline of light along the top edge makes the fill read as a surface
			hl := color.NRGBA{255, 255, 255, 46}
			top := clip.UniformRRect(rect, rr).Push(gtx.Ops)
			paint.FillShape(gtx.Ops, hl, clip.Rect(image.Rect(0, 0, rect.Dx(), gtx.Dp(1))).Op())
			top.Pop()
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
				d := layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
					elevate(gtx, pal, image.Rectangle{Max: d.Size}, rr, elevButton)
					paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(image.Rectangle{Max: d.Size}, rr).Op(gtx.Ops))
				} else {
					a.hoverFill(gtx, &clicks[i], image.Rectangle{Max: d.Size}, gtx.Dp(7), pal)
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
		// Sentence case: small capitals without letter spacing (which
		// Gio can't add) read as cramped shouting.
		l := material.Caption(a.th, text)
		l.Color = pal.barMuted
		l.Font.Weight = font.SemiBold
		return l.Layout(gtx)
	}
}

// Elevation: buttons cast the smallest shadow, cards a medium one, and
// panels/menus/dialogs the largest. Flat surfaces use a hairline only.
const (
	elevFlat = iota
	elevButton
	elevCard
	elevPopover
)

// softShadow paints a soft, downward shadow under rect. Gio has no blur, so
// the shadow is a stack of faint rounded layers spreading outward. The
// color is the palette's shadow tint (never pure black); its alpha scales
// the strength per theme (dark themes need stronger shadows).
func softShadow(gtx layout.Context, pal palette, rect image.Rectangle, radius int, y, blur unit.Dp, alpha float32) {
	b := max(1, gtx.Dp(blur))
	steps := min(b, 8)
	c := pal.shadow
	strength := float32(pal.shadow.A) / 40
	a := alpha * strength * 255 / float32(steps)
	c.A = uint8(min(255, max(1, a)))
	base := rect.Add(image.Pt(0, gtx.Dp(y)))
	for k := 1; k <= steps; k++ {
		grow := b * k / steps / 2
		paint.FillShape(gtx.Ops, c, clip.UniformRRect(base.Inset(-grow), radius+grow).Op(gtx.Ops))
	}
}

// elevate draws the shadow of an element at the given elevation.
func elevate(gtx layout.Context, pal palette, rect image.Rectangle, radius, level int) {
	switch level {
	case elevButton:
		softShadow(gtx, pal, rect, radius, 1, 2, 0.10)
	case elevCard: // a close contour plus a wide, faint diffuse layer
		softShadow(gtx, pal, rect, radius, 1, 3, 0.06)
		softShadow(gtx, pal, rect, radius, 6, 16, 0.05)
	case elevPopover:
		softShadow(gtx, pal, rect, radius, 2, 6, 0.10)
		softShadow(gtx, pal, rect, radius, 14, 32, 0.10)
	}
}

// surfaceCard draws a rounded surface at an elevation behind w (recorded):
// a hairline edge, then the fill; shadows only from elevButton up.
func surfaceCard(gtx layout.Context, pal palette, radius unit.Dp, level int, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	r := gtx.Dp(radius)
	rect := image.Rectangle{Max: dims.Size}
	elevate(gtx, pal, rect, r, level)
	paint.FillShape(gtx.Ops, pal.edge, clip.UniformRRect(rect.Inset(-1), r+1).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(rect, r).Op(gtx.Ops))
	topLight(gtx, pal, rect, r)
	call.Add(gtx.Ops)
	return dims
}

// topLight draws the 1px light catching the top edge of a raised surface
// in the dark theme, where a shadow can't show that it is raised.
func topLight(gtx layout.Context, pal palette, rect image.Rectangle, r int) {
	if pal.topLight.A == 0 {
		return
	}
	defer clip.UniformRRect(rect, r).Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, pal.topLight, clip.Rect(image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+1)).Op())
}

// inputBox is the surface of a text field: a hairline that turns into the
// accent with a soft ring while the field has keyboard focus.
func inputBox(gtx layout.Context, pal palette, focused bool, radius unit.Dp, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	r := gtx.Dp(radius)
	rect := image.Rectangle{Max: dims.Size}
	edge := pal.edge
	if focused {
		ring := pal.accent
		ring.A = 60
		paint.FillShape(gtx.Ops, ring, clip.UniformRRect(rect.Inset(-gtx.Dp(3)), r+gtx.Dp(3)).Op(gtx.Ops))
		edge = pal.accent
	}
	paint.FillShape(gtx.Ops, edge, clip.UniformRRect(rect.Inset(-1), r+1).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.surface, clip.UniformRRect(rect, r).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
}

// pressScale shrinks a control slightly while it is pressed (tactile
// feedback). Call it before drawing, pop after.
func pressScale(gtx layout.Context, c *widget.Clickable, size image.Point) op.TransformStack {
	t := f32.AffineId()
	if c.Pressed() {
		ctr := f32.Pt(float32(size.X)/2, float32(size.Y)/2)
		t = t.Scale(ctr, f32.Pt(0.96, 0.96))
	}
	return op.Affine(t).Push(gtx.Ops)
}

// colorDot is a small filled circle naming a color (e.g. a highlight's),
// used instead of colored stripes on cards.
func colorDot(gtx layout.Context, col color.NRGBA, d unit.Dp) layout.Dimensions {
	s := gtx.Dp(d)
	paint.FillShape(gtx.Ops, col, clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
	return layout.Dimensions{Size: image.Pt(s, s), Baseline: s}
}

// menuItem is one row of a dropdown menu: icon, label, shortcut hint.
func (a *App) menuItem(c *widget.Clickable, ic *widget.Icon, label, hint string, pal palette) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			d := layout.Inset{Top: 9, Bottom: 9, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
						l.Color = pal.faint
						return layout.Inset{Left: 12}.Layout(gtx, l.Layout)
					}),
				)
			})
			call := m.Stop()
			a.hoverFill(gtx, c, image.Rectangle{Max: d.Size}, gtx.Dp(7), pal)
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
