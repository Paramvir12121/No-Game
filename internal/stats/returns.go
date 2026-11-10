package stats

import (
	"time"

	"nogame/internal/model"
)

// Returns sums up coming back from breaks over a range of days: how long
// each wait after a break lasted, on average, and day by day.
type Returns struct {
	Breaks   []model.BreakReturn // every wait after a break, oldest first
	Returned int                 // those that focus began again after
	AvgSec   int                 // their average wait (0 with none)
	LongSec  int                 // the longest of them
	TotalSec int                 // their waits, summed
	// Days are the range's days; for each, the average wait of the breaks
	// come back from that day (0 with none) and how many there were.
	Days      []time.Time
	DayAvgSec []int
	DayCount  []int
}

// ReturnsOf sums up rs, the waits after breaks that ended in [from, to)
// (days starting at from).
func ReturnsOf(rs []model.BreakReturn, from, to time.Time) Returns {
	out := Returns{Breaks: rs}
	for d := StartOfDay(from); d.Before(to); d = AddDays(d, 1) {
		out.Days = append(out.Days, d)
	}
	sums := make([]int, len(out.Days))
	out.DayAvgSec, out.DayCount = make([]int, len(out.Days)), make([]int, len(out.Days))
	for _, r := range rs {
		if !r.Returned() {
			continue
		}
		w := int(r.Waited().Seconds())
		out.Returned++
		out.TotalSec += w
		out.LongSec = max(out.LongSec, w)
		day := StartOfDay(r.EndedAt)
		for i, d := range out.Days {
			if d.Equal(day) {
				sums[i] += w
				out.DayCount[i]++
			}
		}
	}
	if out.Returned > 0 {
		out.AvgSec = out.TotalSec / out.Returned
	}
	for i, n := range out.DayCount {
		if n > 0 {
			out.DayAvgSec[i] = sums[i] / n
		}
	}
	return out
}
