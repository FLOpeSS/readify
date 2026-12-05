package ui

// How reading time shows in the library: a quiet strip of the last seven
// days on the home screen, and the time spent on a book where it is
// described. No streaks, goals or badges.

import (
	"image"
	"log"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget/material"

	"github.com/sneto/reader/internal/library"
	"github.com/sneto/reader/internal/pace"
)

// loadWeek reads the last seven days of reading (from reloadHome).
func (v *libraryView) loadWeek() {
	week, err := v.a.db.ReadingDays(time.Now(), 7)
	if err != nil {
		log.Printf("library: %v", err)
	}
	v.week = week
}

// weekTotal is the reading time of the last seven days.
func weekTotal(week []library.ReadingDay) time.Duration {
	var s int
	for _, d := range week {
		s += d.Seconds
	}
	return time.Duration(s) * time.Second
}

// spentText is "5 h 12 min spent reading", or "" under a minute.
func spentText(d time.Duration) string {
	if d < time.Minute {
		return ""
	}
	return pace.Format(d) + " spent reading"
}

// bookSpent is the time spent reading a book, as spentText.
func (v *libraryView) bookSpent(path string) string {
	d, _, err := v.a.db.BookReading(path)
	if err != nil {
		log.Printf("library: %v", err)
	}
	return spentText(d)
}

// layoutWeek is the week's reading: the total, then a small bar per day
// (minutes read), today's in the accent, with the days' initials under.
func (v *libraryView) layoutWeek(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	week := v.week
	if weekTotal(week) < time.Minute {
		return layout.Dimensions{}
	}
	return layout.Flex{Alignment: layout.End}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.End}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, "This week")
					l.Color = pal.faint
					l.Alignment = text.End
					return l.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Body2(a.th, pace.Format(weekTotal(week)))
					l.Color = pal.barFg
					l.Font.Weight = font.Medium
					l.MaxLines = 1
					return layout.Inset{Top: 1, Bottom: 14}.Layout(gtx, l.Layout)
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Width: 14}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.layoutWeekBars(gtx, pal) }),
	)
}

// layoutWeekBars draws the seven bars, scaled to the week's longest day
// (at least half an hour, so a short day stays short).
func (v *libraryView) layoutWeekBars(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	bw, maxH := gtx.Dp(8), gtx.Dp(30)
	top := 30 * 60
	for _, d := range v.week {
		top = max(top, d.Seconds)
	}
	var kids []layout.FlexChild
	for i, d := range v.week {
		today := i == len(v.week)-1
		if i > 0 {
			kids = append(kids, layout.Rigid(layout.Spacer{Width: 7}.Layout))
		}
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					h, col := max(gtx.Dp(3), maxH*d.Seconds/top), mix(pal.line, pal.barMuted, 0.35)
					switch {
					case d.Seconds < 60:
						h, col = gtx.Dp(2), pal.line // a quiet day: just the baseline
					case today:
						col = pal.accent
					}
					r := image.Rect(0, maxH-h, bw, maxH)
					paint.FillShape(gtx.Ops, col, clip.UniformRRect(r, min(gtx.Dp(2), h/2)).Op(gtx.Ops))
					return layout.Dimensions{Size: image.Pt(bw, maxH)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(a.th, d.Day.Format("Mon")[:1])
					l.TextSize = tsLabel
					l.Color = pal.faint
					if today {
						l.Color = pal.accent
						l.Font.Weight = font.SemiBold
					}
					return layout.Inset{Top: 4}.Layout(gtx, l.Layout)
				}),
			)
		}))
	}
	return layout.Flex{Alignment: layout.End}.Layout(gtx, kids...)
}
