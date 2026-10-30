package sky

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sampleYear(t *testing.T, year, months int) []Star {
	t.Helper()
	var out []Star
	id := int64(-1)
	for m := 0; m < months; m++ {
		ms := SampleMonth(year, time.Month(m+1), time.UTC, id)
		id -= int64(len(ms))
		out = append(out, ms...)
	}
	return out
}

// Stars placed stay where they are when later ones are added, each in its
// month's slice, apart from each other; a session's brightness grows with
// its length.
func TestPlacement(t *testing.T) {
	stars := sampleYear(t, 2026, 3)
	jan := 0
	for _, s := range stars {
		if s.At.Month() == time.January {
			jan++
		}
	}
	before := Build(stars[:jan], time.UTC)[2026]
	after := Build(stars, time.UTC)[2026]
	for i, p := range before.Stars {
		if q := after.Stars[i]; q.ID != p.ID || q.X != p.X || q.Y != p.Y {
			t.Fatalf("star %d moved when February's came: %v → %v", p.ID, p, q)
		}
	}
	close := 0
	for i, p := range after.Stars {
		r := math.Hypot(p.X, p.Y)
		if r < rInner-1e-9 || r > rOuter+1e-9 {
			t.Errorf("star %d at radius %.3f, outside the ring", p.ID, r)
		}
		if got := monthAt(p.X, p.Y); got != p.Month || p.Month != int(p.At.Month())-1 {
			t.Errorf("star %d of month %d lies in month %d's slice", p.ID, p.Month, got)
		}
		for _, q := range after.Stars[:i] {
			if math.Hypot(p.X-q.X, p.Y-q.Y) < minDist*0.5 {
				close++
			}
		}
	}
	if close > len(after.Stars)/50 {
		t.Errorf("%d of %d stars crowd another", close, len(after.Stars))
	}
	if !(magnitude(600) == 0 && magnitude(1500) > 0.3 && magnitude(1500) < 0.45 && magnitude(7200) == 1 && magnitude(90000) == 1) {
		t.Errorf("magnitudes: 10 min %.2f, 25 min %.2f, 2 h %.2f", magnitude(600), magnitude(1500), magnitude(7200))
	}
}

// A month's constellation joins its brightest stars: no star with more
// than three lines, no long jumps, as many lines as join them (and at most
// one more, for a loop); a month with fewer than three stars has none.
func TestConstellations(t *testing.T) {
	yr := Build(sampleYear(t, 2026, 12), time.UTC)[2026]
	for m := 0; m < 12; m++ {
		n := 0
		for _, s := range yr.Stars {
			if s.Month == m {
				n++
			}
		}
		lines := yr.Lines[m]
		k := figureSize(n)
		if len(lines) > k || (k > 2 && len(lines) < k/2) {
			t.Errorf("month %d: %d lines for a figure of %d stars", m, len(lines), k)
		}
		deg := map[int]int{}
		for _, l := range lines {
			a, b := yr.Stars[l[0]], yr.Stars[l[1]]
			if a.Month != m || b.Month != m {
				t.Errorf("month %d's figure reaches another month", m)
			}
			if d := math.Hypot(a.X-b.X, a.Y-b.Y); d > maxLink {
				t.Errorf("month %d: a link %.3f long", m, d)
			}
			deg[l[0]]++
			deg[l[1]]++
		}
		for i, d := range deg {
			if d > maxDegree {
				t.Errorf("month %d: star %d has %d lines", m, i, d)
			}
		}
	}
	few := Build(sampleYear(t, 2026, 1)[:2], time.UTC)[2026]
	if len(few.Lines[0]) != 0 {
		t.Fatal("two stars make no figure")
	}
}

// A sample month is the same every time: sessions on most days, inside the
// month, Pomodoros and some Flow.
func TestSampleMonth(t *testing.T) {
	a := SampleMonth(2026, time.February, time.UTC, -1)
	b := SampleMonth(2026, time.February, time.UTC, -1)
	if len(a) != len(b) || len(a) < 30 || len(a) > 150 {
		t.Fatalf("%d and %d sessions", len(a), len(b))
	}
	flow := 0
	for i, s := range a {
		if s != b[i] || s.At.Month() != time.February || s.ID != int64(-1-i) || s.Sec < 20*60 {
			t.Fatalf("session %d: %+v", i, s)
		}
		if s.Flow {
			flow++
		}
	}
	if flow == 0 || flow > len(a)/2 {
		t.Fatalf("%d Flow sessions of %d", flow, len(a))
	}
}

// Painting: the picture's size, earned stars brighter than the sky
// around them, and a second frame of the same view reusing the
// background.
func TestPaint(t *testing.T) {
	yr := Build(sampleYear(t, 2026, 2), time.UTC)[2026]
	var p Painter
	v := FullView(320, 240, 1)
	img, mask := p.Paint(yr, v, 320, 240, 1, Frame{Upto: len(yr.Stars), Lines: [12]float64{1, 1}, Ring: true, Focus: 1})
	if img.Bounds().Dx() != 320 || mask.Bounds().Dy() != 240 {
		t.Fatal(img.Bounds(), mask.Bounds())
	}
	brightest := yr.Stars[0]
	for _, s := range yr.Stars {
		if s.Mag > brightest.Mag {
			brightest = s
		}
	}
	x, y := v.Project(brightest.X, brightest.Y)
	at := img.NRGBAAt(int(x), int(y))
	sky := img.NRGBAAt(2, 2)
	if int(at.R)+int(at.G)+int(at.B) < 3*int(sky.R)+120 {
		t.Fatalf("the brightest star %v against the sky %v", at, sky)
	}
	bg := &p.bg[0]
	p.Paint(yr, v, 320, 240, 1, Frame{Upto: 3, Ring: true, Focus: 1})
	if &p.bg[0] != bg {
		t.Fatal("the same view paints its background once")
	}
}

func BenchmarkPaintFrame(b *testing.B) {
	stars := []Star{}
	id := int64(-1)
	for m := 1; m <= 12; m++ {
		ms := SampleMonth(2026, time.Month(m), time.UTC, id)
		id -= int64(len(ms))
		stars = append(stars, ms...)
	}
	yr := Build(stars, time.UTC)[2026]
	var p Painter
	v := FullView(1000, 700, 9)
	f := Frame{Upto: len(yr.Stars), Ring: true, Focus: 9}
	for m := range f.Lines {
		f.Lines[m] = 1
	}
	p.Paint(yr, v, 1000, 700, 1, f)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.Paint(yr, v, 1000, 700, 1, f)
	}
}

// With SKY_PNG set to a folder, paints the sky as it forms, month by
// month, for looking at.
func TestPaintPictures(t *testing.T) {
	dir := os.Getenv("SKY_PNG")
	if dir == "" {
		t.Skip("set SKY_PNG to a folder to paint the pictures")
	}
	stars := sampleYear(t, 2026, 12)
	save := func(name string, yr *Year, v View, w, h int, f Frame) {
		var p Painter
		start := time.Now()
		img, _ := p.Paint(yr, v, w, h, 1, f)
		t.Logf("%s: %v", name, time.Since(start))
		out, _ := os.Create(filepath.Join(dir, name+".png"))
		png.Encode(out, img)
		out.Close()
	}
	for _, months := range []int{1, 3, 6, 12} {
		n := 0
		for _, s := range stars {
			if int(s.At.Month()) <= months {
				n++
			}
		}
		yr := Build(stars[:n], time.UTC)[2026]
		f := Frame{Upto: len(yr.Stars), Ring: true, Focus: months - 1}
		for m := 0; m < months; m++ {
			f.Lines[m] = 1
		}
		save(fmt.Sprintf("full_%02d", months), yr, FullView(900, 900, months-1), 900, 900, f)
		f.Ring = false
		save(fmt.Sprintf("month_%02d", months), yr, MonthView(480, 300, months-1), 480, 300, f)
	}
}
