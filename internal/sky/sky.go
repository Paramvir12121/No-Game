// Package sky is the night sky that focus builds: every Pomodoro finished
// and every Flow session of 10 minutes or more lights a star, each month's
// brightest stars form its constellation, and a year's months go round
// its sky like the hours of a clock. It places the stars (pure, the same
// stars always in the same places) and paints the picture; the UI shows
// it and makes it twinkle.
package sky

import (
	"math"
	"math/rand/v2"
	"sort"
	"time"
)

// Star is a focus session that lit a star.
type Star struct {
	ID   int64     `json:"id"`   // the session's (stars made to try the sky out are below 0)
	At   time.Time `json:"at"`   // when it started
	Sec  int       `json:"sec"`  // its focus, in seconds
	Flow bool      `json:"flow"` // a Flow session (else a Pomodoro)
}

// MinFlowSec is the least focus a Flow session lights a star with.
const MinFlowSec = 10 * 60

// Placed is a star where it is in its year's sky.
type Placed struct {
	Star
	X, Y   float64 // on the year's chart: a disc of radius 1 around 0, 0 (y down)
	Mag    float64 // brightness: 0 for 10 minutes of focus, 1 for 2 hours or more
	Temp   float64 // colour temperature, in kelvin
	Month  int     // 0 for January
	Glow   float64 // its own brightness, about 0.65..1.35, so equal sessions don't look alike
	Figure bool    // one of its month's constellation
}

// Year is a year's sky: its stars in the order they were lit, and each
// month's constellation (pairs of indexes into Stars, in drawing order).
type Year struct {
	Year  int
	Stars []Placed
	Lines [12][][2]int
}

// The chart: months go clockwise from the top, January first, each a
// twelfth of the circle; stars lie in a ring between rInner and rOuter,
// the middle left for the year's name.
const (
	rInner  = 0.22
	rOuter  = 0.95
	minDist = 0.016 // stars keep this far apart, where they can
	tries   = 16
	monthW  = 2 * math.Pi / 12
	edgeW   = 0.02 * monthW // a month's stars keep off its edges
)

// Build places stars (any years, in any order) in their years' skies, in
// the time zone loc.
func Build(stars []Star, loc *time.Location) map[int]*Year {
	sorted := append([]Star(nil), stars...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].At.Equal(sorted[j].At) {
			return sorted[i].At.Before(sorted[j].At)
		}
		return sorted[i].ID < sorted[j].ID
	})
	years := map[int]*Year{}
	grids := map[int]*grid{}
	for _, s := range sorted {
		t := s.At.In(loc)
		yr := years[t.Year()]
		if yr == nil {
			yr = &Year{Year: t.Year()}
			years[t.Year()] = yr
			grids[t.Year()] = newGrid(minDist)
		}
		p := place(s, t, grids[t.Year()])
		grids[t.Year()].add(p.X, p.Y)
		yr.Stars = append(yr.Stars, p)
	}
	for _, yr := range years {
		for m := 0; m < 12; m++ {
			yr.Lines[m] = constellation(yr.Stars, m)
			for _, l := range yr.Lines[m] {
				yr.Stars[l[0]].Figure, yr.Stars[l[1]].Figure = true, true
			}
		}
	}
	return years
}

// MonthAngle is where month m's middle is on the chart, in radians
// clockwise from the top.
func MonthAngle(m int) float64 { return (float64(m) + 0.5) * monthW }

// place finds star s its spot: at the angle of its time in the month (a
// little scattered), at a distance from the middle drawn from its own
// random stream, away from the stars before it.
func place(s Star, t time.Time, g *grid) Placed {
	m := int(t.Month()) - 1
	days := float64(time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day())
	frac := (float64(t.Day()-1) + float64(t.Hour())/24 + float64(t.Minute())/1440) / days
	rng := rand.New(rand.NewPCG(uint64(s.ID), 0x5ca1ab1e))
	lo, hi := float64(m)*monthW+edgeW, float64(m+1)*monthW-edgeW
	best, bestD := [2]float64{}, -1.0
	for i := 0; i < tries; i++ {
		a := float64(m)*monthW + frac*monthW + rng.NormFloat64()*0.11*monthW
		a = min(max(a, lo), hi)
		r := math.Sqrt(rng.Float64()*(rOuter*rOuter-rInner*rInner) + rInner*rInner)
		x, y := r*math.Sin(a), -r*math.Cos(a)
		d := g.nearest(x, y)
		if d >= minDist {
			best = [2]float64{x, y}
			break
		}
		if d > bestD {
			best, bestD = [2]float64{x, y}, d
		}
	}
	return Placed{Star: s, X: best[0], Y: best[1], Mag: magnitude(s.Sec), Temp: temperature(rng), Month: m,
		Glow: 0.65 + 0.7*rng.Float64()}
}

// magnitude is a session's brightness, on a log scale: 10 minutes 0, 25
// minutes about 0.37, 2 hours and more 1.
func magnitude(sec int) float64 {
	return min(max(math.Log2(float64(sec)/600)/math.Log2(12), 0), 1)
}

// temperature is a star's colour, as real stars run: mostly white and
// yellow-white, some orange, a few blue.
func temperature(rng *rand.Rand) float64 {
	switch u := rng.Float64(); {
	case u < 0.12:
		return 3300 + rng.Float64()*900 // orange
	case u < 0.45:
		return 4800 + rng.Float64()*1200 // yellow-white
	case u < 0.88:
		return 6000 + rng.Float64()*2500 // white
	default:
		return 9500 + rng.Float64()*6000 // blue-white
	}
}

// grid finds the nearest star already placed, in cells of the spacing.
type grid struct {
	cell  float64
	cells map[[2]int][][2]float64
}

func newGrid(cell float64) *grid { return &grid{cell: cell, cells: map[[2]int][][2]float64{}} }

func (g *grid) key(x, y float64) [2]int {
	return [2]int{int(math.Floor(x / g.cell)), int(math.Floor(y / g.cell))}
}

func (g *grid) add(x, y float64) {
	k := g.key(x, y)
	g.cells[k] = append(g.cells[k], [2]float64{x, y})
}

// nearest is the distance to the nearest star, up to two cells away (any
// farther counts as far).
func (g *grid) nearest(x, y float64) float64 {
	k, d := g.key(x, y), math.Inf(1)
	for i := -2; i <= 2; i++ {
		for j := -2; j <= 2; j++ {
			for _, p := range g.cells[[2]int{k[0] + i, k[1] + j}] {
				d = min(d, math.Hypot(p[0]-x, p[1]-y))
			}
		}
	}
	return d
}
