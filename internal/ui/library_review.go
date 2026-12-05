package ui

// The library's Review view: five highlights a day, the same all day,
// each with its book and a click that opens the book at it.

import (
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/sneto/reader/internal/library"
)

const reviewPerDay = 5

var icReview = mustIcon(icons.ActionAutorenew)

// reviewView is the Review view's state (in homeUI).
type reviewView struct {
	day   string   // the day the picks are for (YYYY-MM-DD)
	rows  []*hlRow // the day's picks
	total int      // highlights to pick from
	list  widget.List
}

// reloadReview picks the day's highlights.
func (v *libraryView) reloadReview() {
	a := v.a
	r := &v.review
	anns, err := a.db.AllHighlights()
	if err != nil {
		a.flash("Could not read highlights: " + err.Error())
	}
	now := time.Now()
	r.day = now.Format("2006-01-02")
	r.rows, r.total = r.rows[:0], len(anns)
	for _, an := range library.DailyPicks(anns, now, reviewPerDay) {
		r.rows = append(r.rows, &hlRow{ann: an, title: v.bookTitle(an.Path), page: v.pageLabels(an.Path).Name(an.Page)})
	}
}

// updateReview opens the book of a clicked highlight, at it.
func (v *libraryView) updateReview(gtx layout.Context) {
	a := v.a
	if gtx.Now.Format("2006-01-02") != v.review.day {
		v.dirty = true // past midnight: the next day's picks
	}
	for _, r := range v.review.rows {
		if r.click.Clicked(gtx) {
			a.openAt(r.ann.Path, r.ann.Page)
			if a.book != nil {
				a.goToRange(r.ann.Page, r.ann.Start, r.ann.End)
			}
			return
		}
	}
}

// layoutReview is the day's highlights in a calm column of cards.
func (v *libraryView) layoutReview(gtx layout.Context, pal palette) layout.Dimensions {
	a := v.a
	r := &v.review
	r.list.Axis = layout.Vertical
	n := len(r.rows)
	count := 1 + max(1, n) // title, then the cards or the empty state
	if r.total > n {
		count++ // a footer: others come tomorrow
	}
	return material.List(a.th, &r.list).Layout(gtx, count, func(gtx layout.Context, i int) layout.Dimensions {
		switch {
		case i == 0:
			sub := "Passages you marked, back for another look"
			if n > 0 {
				sub = fmt.Sprintf("%s · %s from your books, new each day",
					time.Now().Format("Monday, January 2"), countLine(n, "highlight", "highlights"))
			}
			return a.pageTitle(gtx, pal, "Review", sub)
		case n == 0:
			return a.emptyState(gtx, pal, icReview, "Nothing to review yet",
				"Highlights you make while reading come back here, five a day, so the passages you marked stay with you.")
		case i == n+1:
			return layout.Inset{Top: 8, Bottom: 32, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(680)) // under the cards
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				l := material.Caption(a.th, "Tomorrow brings another five.")
				l.Color = pal.faint
				l.Alignment = text.Middle
				return l.Layout(gtx)
			})
		}
		return v.layoutReviewCard(gtx, r.rows[i-1], pal)
	})
}

// layoutReviewCard is one highlight: a rule in its color beside the quote
// in the book face, the note, and the book and page.
func (v *libraryView) layoutReviewCard(gtx layout.Context, r *hlRow, pal palette) layout.Dimensions {
	a := v.a
	return layout.Inset{Left: 24, Right: 24, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// a reading column, aligned with the title
		full := gtx.Constraints.Max.X
		w := min(full, gtx.Dp(680))
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
		d := r.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			return surfaceCard(gtx, pal, 14, elevFlat, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				d := layout.Inset{Top: 22, Bottom: 18, Left: 28, Right: 28}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.layoutReviewBody(gtx, r, pal)
				})
				a.hoverFill(gtx, &r.click, image.Rectangle{Max: d.Size}, gtx.Dp(14), pal)
				// the highlight's color, as a rule down the quote's side
				rule := image.Rect(gtx.Dp(14), gtx.Dp(24), gtx.Dp(17), d.Size.Y-gtx.Dp(20))
				paint.FillShape(gtx.Ops, swatch(r.ann.Color), clip.UniformRRect(rule, gtx.Dp(1)).Op(gtx.Ops))
				return d
			})
		})
		d.Size.X = full
		return d
	})
}

func (v *libraryView) layoutReviewBody(gtx layout.Context, r *hlRow, pal palette) layout.Dimensions {
	a := v.a
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, tsLead+1, oneLineText(r.ann.Text))
			l.Font.Typeface = bookFace
			l.Color = pal.barFg
			l.LineHeightScale = 1.35
			l.MaxLines = 9
			return l.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if strings.TrimSpace(r.ann.Note) == "" {
				return layout.Dimensions{}
			}
			l := material.Body2(a.th, r.ann.Note)
			l.Color = pal.accent
			l.MaxLines = 5
			return layout.Inset{Top: 10}.Layout(gtx, l.Layout)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Caption(a.th, r.title)
						l.Color = pal.barFg
						l.Font.Weight = font.Medium
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Caption(a.th, "  ·  page "+r.page)
						l.Color = pal.barMuted
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
				)
			})
		}),
	)
}

// oneLineText joins a quote's lines (PDF line breaks) into running text.
func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }
