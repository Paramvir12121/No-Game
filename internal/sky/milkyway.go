package sky

import (
	"math"
	"math/rand/v2"
)

// milkyWay is a year's band of light across its sky: a soft warm core in a
// wider cool glow, both broken up by noise, with dark dust lanes along the
// core, and a few faint coloured clouds elsewhere. Each year's runs its
// own way.
type milkyWay struct {
	ox, oy   float64 // a point on the band's line
	nx, ny   float64 // the line's normal
	tx, ty   float64 // along the line
	seed     uint32
	clouds   [3]cloud
	laneWave float64
}

type cloud struct {
	x, y, r float64
	col     [3]float64
}

func newMilkyWay(rng *rand.Rand) *milkyWay {
	a := rng.Float64() * math.Pi
	off := (rng.Float64() - 0.5) * 0.5
	m := &milkyWay{
		tx: math.Cos(a), ty: math.Sin(a), nx: -math.Sin(a), ny: math.Cos(a),
		seed: rng.Uint32(), laneWave: 2 + rng.Float64()*2,
	}
	m.ox, m.oy = m.nx*off, m.ny*off
	cols := [][3]float64{{0.0065, 0.0030, 0.0085}, {0.0022, 0.0060, 0.0072}, {0.0060, 0.0040, 0.0030}}
	for i := range m.clouds {
		ang, r := rng.Float64()*2*math.Pi, 0.3+rng.Float64()*0.9
		m.clouds[i] = cloud{x: r * math.Sin(ang), y: -r * math.Cos(ang), r: 0.18 + rng.Float64()*0.25, col: cols[i]}
	}
	return m
}

// band is how near x, y is to the band's middle: 1 on it, falling off to 0.
func (m *milkyWay) band(x, y float64) float64 {
	d := (x-m.ox)*m.nx + (y-m.oy)*m.ny
	return math.Exp(-(d * d) / (2 * 0.16 * 0.16))
}

// at is the band's and the clouds' light at chart point x, y (linear RGB).
func (m *milkyWay) at(x, y float64) [3]float64 {
	d := (x-m.ox)*m.nx + (y-m.oy)*m.ny
	along := (x-m.ox)*m.tx + (y-m.oy)*m.ty
	core := math.Exp(-(d * d) / (2 * 0.075 * 0.075))
	wide := math.Exp(-(d * d) / (2 * 0.24 * 0.24))
	var out [3]float64
	if wide > 0.004 {
		f1 := fbm(x*2.3, y*2.3, 5, m.seed)       // its clumps
		f2 := fbm(x*7.1+9, y*7.1-4, 4, m.seed+7) // finer grain
		clumps := smoothstep(0.42, 0.85, f1)     // bright clouds of stars
		laneD := d - 0.035*math.Sin(along*m.laneWave+f1*2)
		lane := math.Exp(-(laneD*laneD)/(2*0.02*0.02)) * smoothstep(0.35, 0.65, fbm(x*4.2-3, y*4.2+5, 4, m.seed+3))
		lane += 0.5 * math.Exp(-((laneD-0.05)*(laneD-0.05))/(2*0.012*0.012)) * smoothstep(0.5, 0.75, fbm(x*6-1, y*6+2, 3, m.seed+5))
		dark := 1 - 0.9*min(lane, 1)
		c := core * (0.25 + 1.6*clumps) * (0.75 + 0.5*f2) * dark
		w := wide * (0.35 + 0.8*f1) * dark
		out[0] = 0.021*c + 0.0030*w
		out[1] = 0.0185*c + 0.0036*w
		out[2] = 0.0150*c + 0.0062*w
	}
	for _, cl := range m.clouds {
		dx, dy := x-cl.x, y-cl.y
		g := math.Exp(-(dx*dx + dy*dy) / (2 * cl.r * cl.r))
		if g < 0.01 {
			continue
		}
		g *= smoothstep(0.3, 0.8, fbm(x*3.1+cl.x*7, y*3.1-cl.y*5, 4, m.seed+11))
		out[0] += cl.col[0] * g
		out[1] += cl.col[1] * g
		out[2] += cl.col[2] * g
	}
	return out
}

func smoothstep(a, b, x float64) float64 {
	t := min(max((x-a)/(b-a), 0), 1)
	return t * t * (3 - 2*t)
}

// fbm is fractal noise in 0..1: octaves of gradient noise, each finer and
// fainter, turned a little so their grids don't line up.
func fbm(x, y float64, octaves int, seed uint32) float64 {
	sum, amp, norm := 0.0, 0.5, 0.0
	for i := 0; i < octaves; i++ {
		sum += amp * noise(x, y, seed+uint32(i)*101)
		norm += amp
		x, y = x*1.6-y*1.2+1.7, x*1.2+y*1.6-3.1 // ×2, turned about 37°
		amp *= 0.5
	}
	return 0.5 + 0.5*sum/norm/0.7
}

// noise is 2D gradient noise, about -0.7..0.7.
func noise(x, y float64, seed uint32) float64 {
	fx, fy := math.Floor(x), math.Floor(y)
	ix, iy := int32(fx), int32(fy)
	x, y = x-fx, y-fy
	u, v := fade(x), fade(y)
	g := func(i, j int32, dx, dy float64) float64 {
		h := hash(uint32(i), uint32(j), seed)
		a := gradients[h&7]
		return a[0]*dx + a[1]*dy
	}
	n00, n10 := g(ix, iy, x, y), g(ix+1, iy, x-1, y)
	n01, n11 := g(ix, iy+1, x, y-1), g(ix+1, iy+1, x-1, y-1)
	return lerp(lerp(n00, n10, u), lerp(n01, n11, u), v)
}

var gradients = [8][2]float64{
	{1, 0}, {-1, 0}, {0, 1}, {0, -1},
	{0.7071, 0.7071}, {-0.7071, 0.7071}, {0.7071, -0.7071}, {-0.7071, -0.7071},
}

func fade(t float64) float64       { return t * t * t * (t*(t*6-15) + 10) }
func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func hash(x, y, seed uint32) uint32 {
	h := x*0x8da6b343 ^ y*0xd8163841 ^ seed*0xcb1ab31f
	h ^= h >> 13
	h *= 0x5bd1e995
	h ^= h >> 15
	return h
}
