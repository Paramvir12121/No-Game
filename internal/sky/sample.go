package sky

import (
	"math/rand/v2"
	"sort"
	"time"
)

// SampleMonth makes a month of focus as someone might do it, to try the
// sky out: on most weekdays a few Pomodoros and now and then a long Flow
// session, less at weekends. The same month always gets the same
// sessions; their ids count down from firstID (below 0, apart from real
// sessions').
func SampleMonth(year int, month time.Month, loc *time.Location, firstID int64) []Star {
	rng := rand.New(rand.NewPCG(uint64(year)*12+uint64(month), 0x7e57))
	var out []Star
	days := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	for d := 1; d <= days; d++ {
		day := time.Date(year, month, d, 0, 0, 0, 0, loc)
		weekend := day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
		active, mean := 0.82, 3.2
		if weekend {
			active, mean = 0.4, 1.6
		}
		if rng.Float64() > active {
			continue
		}
		n := 1 + int(rng.ExpFloat64()*mean*0.8)
		n = min(n, 9)
		var starts []float64
		for i := 0; i < n; i++ {
			starts = append(starts, 8+rng.Float64()*14) // between 8:00 and 22:00
		}
		sort.Float64s(starts)
		for _, h := range starts {
			s := Star{At: day.Add(time.Duration(h * float64(time.Hour)))}
			if rng.Float64() < 0.22 { // a Flow session: 20 minutes to 2½ hours
				s.Flow, s.Sec = true, int((20+rng.ExpFloat64()*35)*60)
				s.Sec = min(s.Sec, 150*60)
			} else {
				s.Sec = 25 * 60
			}
			out = append(out, s)
		}
	}
	for i := range out {
		out[i].ID = firstID - int64(i)
	}
	return out
}
