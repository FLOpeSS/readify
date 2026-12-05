package library

import (
	"fmt"
	"hash/fnv"
	"sort"
	"time"
)

// DailyPicks chooses n highlights to review on day: the same ones all day,
// others the next. Each highlight gets a rank from the date and its ID,
// and the n lowest are picked, so a highlight made during the day takes
// at most one place from the day's picks rather than reshuffling them.
func DailyPicks(anns []Annotation, day time.Time, n int) []Annotation {
	date := day.Format("2006-01-02")
	type ranked struct {
		a    Annotation
		rank uint64
	}
	var all []ranked
	for _, a := range anns {
		if a.Kind != AnnotHighlight {
			continue
		}
		h := fnv.New64a()
		fmt.Fprintf(h, "%s/%d", date, a.ID)
		all = append(all, ranked{a, h.Sum64()})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].rank != all[j].rank {
			return all[i].rank < all[j].rank
		}
		return all[i].a.ID < all[j].a.ID
	})
	out := make([]Annotation, 0, min(n, len(all)))
	for _, r := range all[:min(n, len(all))] {
		out = append(out, r.a)
	}
	return out
}
