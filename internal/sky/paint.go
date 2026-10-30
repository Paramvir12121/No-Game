package sky

import (
	"image"
	"math"
	"math/rand/v2"
)

// View is how a year's chart is seen: its middle at CX, CY (pixels), its
// radius Scale pixels, turned Rot radians clockwise.
type View struct{ CX, CY, Scale, Rot float64 }

// Project is where chart point x, y is in the picture.
func (v View) Project(x, y float64) (float64, float64) {
	s, c := math.Sincos(v.Rot)
	return v.CX + (x*c-y*s)*v.Scale, v.CY + (x*s+y*c)*v.Scale
}

// Unproject is the chart point at pixel px, py.
func (v View) Unproject(px, py float64) (float64, float64) {
	x, y := (px-v.CX)/v.Scale, (py-v.CY)/v.Scale
	s, c := math.Sincos(-v.Rot)
	return x*c - y*s, x*s + y*c
}

// FullView shows the whole year in w×h pixels, month at the top, with room
// around the rim for the months' names.
func FullView(w, h float64, month int) View {
	return View{CX: w / 2, CY: h / 2, Scale: min(w, h) / 2 * 0.84, Rot: -MonthAngle(month)}
}

// MonthView shows month in w×h pixels as a sky over a horizon, its slice
// of the year at the top in the middle and the months either side as far
// as the width goes. A wide view comes in closer than the whole slice
// (whose middle, near the year's centre, has the fewest stars), so the
// month fills it.
func MonthView(w, h float64, month int) View {
	// The slice: from the rim down to the inner ring, a twelfth wide.
	sliceW, sliceH := 2*math.Sin(monthW/2)*1.04, 1-rInner*math.Cos(monthW/2)+0.04
	fit, fill := min(w/sliceW, h/sliceH), max(w/sliceW, h/sliceH)
	scale := min(fit*1.6, fill)
	return View{CX: w / 2, CY: h*0.03 + scale*1.02, Scale: scale, Rot: -MonthAngle(month)}
}

// Frame is what one picture shows of a year.
type Frame struct {
	Upto  int             // stars shown: the first Upto of the year's
	Flare map[int]float64 // stars just lit, brighter for a moment: index to 0..1
	Lines [12]float64     // how much of each month's figure is drawn, 0..1
	Ring  bool            // the chart's rim and the months' edges (the full view)
	Focus int             // the month a little brighter, -1 for none
}

// Painter paints a year's sky, keeping the background (slow to paint) for
// the frames that follow while the size and view stay the same. A painter
// is used by one goroutine at a time.
type Painter struct {
	key  bgKey
	bg   []float32 // linear RGB, the sky without the earned stars
	twk  []float32 // the background's stars, for twinkling
	buf  []float32
	mask []float32
}

type bgKey struct {
	w, h  int
	view  View
	year  int
	ring  bool
	focus int
	px    float64
}

// Paint paints yr as view sees it, w×h pixels, px pixels to a point (the
// screen's scale): the picture, and how much of each pixel is a star (for
// the twinkle, drawn over it).
func (p *Painter) Paint(yr *Year, view View, w, h int, px float64, f Frame) (*image.NRGBA, *image.Gray) {
	key := bgKey{w, h, view, yr.Year, f.Ring, f.Focus, px}
	if p.key != key || p.bg == nil {
		p.key = key
		p.bg, p.twk = background(yr.Year, view, w, h, px, f.Ring, f.Focus)
	}
	n := w * h * 3
	if len(p.buf) != n {
		p.buf, p.mask = make([]float32, n), make([]float32, w*h)
	}
	copy(p.buf, p.bg)
	copy(p.mask, p.twk)
	c := canvas{w: w, h: h, buf: p.buf, mask: p.mask}

	upto := min(max(f.Upto, 0), len(yr.Stars))
	gap := func(s Placed) float64 { return starSigma(s, px)*3 + 2.5*px }
	for m := 0; m < 12; m++ {
		if f.Lines[m] <= 0 {
			continue
		}
		var segs [][4]float64
		var total float64
		for _, l := range yr.Lines[m] {
			if l[0] >= upto || l[1] >= upto {
				continue
			}
			a, b := yr.Stars[l[0]], yr.Stars[l[1]]
			ax, ay := view.Project(a.X, a.Y)
			bx, by := view.Project(b.X, b.Y)
			d := math.Hypot(bx-ax, by-ay)
			ga, gb := gap(a), gap(b)
			if d <= ga+gb {
				continue
			}
			ux, uy := (bx-ax)/d, (by-ay)/d
			seg := [4]float64{ax + ux*ga, ay + uy*ga, bx - ux*gb, by - uy*gb}
			segs = append(segs, seg)
			total += d - ga - gb
		}
		left := total * min(f.Lines[m], 1)
		for _, s := range segs {
			l := math.Hypot(s[2]-s[0], s[3]-s[1])
			if left <= 0 {
				break
			}
			if left < l {
				t := left / l
				s[2], s[3] = s[0]+(s[2]-s[0])*t, s[1]+(s[3]-s[1])*t
			}
			left -= l
			c.line(s, 0.9*px, [3]float32{0.085, 0.112, 0.19})
		}
	}
	for i := 0; i < upto; i++ {
		s := yr.Stars[i]
		x, y := view.Project(s.X, s.Y)
		c.star(x, y, s, f.Flare[i], px)
	}
	return c.image(key)
}

// starSigma is the width of a star's core, in pixels: a figure's stars a
// little larger.
func starSigma(s Placed, px float64) float64 {
	w := 0.42 + 0.5*s.Mag
	if s.Figure {
		w += 0.18
	}
	return w * px
}

// starLight is a star's brightness: a long session brighter, a figure's
// stars well above the rest, as named stars are in a real sky.
func starLight(s Placed) float64 {
	l := (0.3 + 2.2*math.Pow(s.Mag, 1.6)) * s.Glow
	if s.Figure {
		return l * 1.9
	}
	return l * 0.62
}

// canvas is a picture in linear light being painted.
type canvas struct {
	w, h int
	buf  []float32 // RGB
	mask []float32
}

func (c canvas) add(x, y int, v [3]float32, k float32) {
	i := (y*c.w + x) * 3
	c.buf[i] += v[0] * k
	c.buf[i+1] += v[1] * k
	c.buf[i+2] += v[2] * k
}

// star paints an earned star: a core (its light spread over the pixels it
// covers, so a small star stays smooth), a soft glow, and, on a figure's
// brightest, short faint spikes. flare brightens one just lit.
func (c canvas) star(x, y float64, s Placed, flare, px float64) {
	col := starColor(s.Temp)
	light := starLight(s)
	sigma := starSigma(s, px) * (1 + 0.5*flare)
	energy := light * (1 + 2.2*flare) * 2 * math.Pi * sigma * sigma
	haloS, haloI := sigma*4, 0.035*light*(1+3*flare)
	spike := 0.0
	if s.Figure && light > 2.4 {
		spike = min((light-2.4)/2, 1) * 0.10 * light
	}
	spikeL := sigma * 6
	r := int(math.Ceil(max(sigma*4, haloS*2.6, spikeL*min(spike, 1)*1.2)))
	x0, y0 := int(math.Floor(x))-r, int(math.Floor(y))-r
	cdf := func(v float64) float64 { return 0.5 * (1 + math.Erf(v/(sigma*math.Sqrt2))) }
	for py := max(y0, 0); py <= min(y0+2*r, c.h-1); py++ {
		dy0, dy1 := float64(py)-y, float64(py)+1-y
		fy := cdf(dy1) - cdf(dy0)
		dyc := float64(py) + 0.5 - y
		for qx := max(x0, 0); qx <= min(x0+2*r, c.w-1); qx++ {
			dx0, dx1 := float64(qx)-x, float64(qx)+1-x
			dxc := float64(qx) + 0.5 - x
			core := energy * fy * (cdf(dx1) - cdf(dx0))
			d2 := dxc*dxc + dyc*dyc
			v := core + haloI*math.Exp(-d2/(2*haloS*haloS))
			if spike > 0 {
				w := 0.45 * px
				v += spike * (math.Exp(-dyc*dyc/(2*w*w))*math.Exp(-math.Abs(dxc)/spikeL) +
					math.Exp(-dxc*dxc/(2*w*w))*math.Exp(-math.Abs(dyc)/spikeL))
			}
			if v < 1e-4 {
				continue
			}
			c.add(qx, py, col, float32(v))
			c.mask[py*c.w+qx] += float32(core)
		}
	}
}

// faint paints a field star: a small core of peak light, no glow.
func (c canvas) faint(x, y, peak float64, col [3]float32, px float64) {
	sigma := 0.45 * px
	energy := peak * 2 * math.Pi * sigma * sigma
	cdf := func(v float64) float64 { return 0.5 * (1 + math.Erf(v/(sigma*math.Sqrt2))) }
	x0, y0 := int(math.Floor(x))-2, int(math.Floor(y))-2
	for py := max(y0, 0); py <= min(y0+4, c.h-1); py++ {
		fy := cdf(float64(py)+1-y) - cdf(float64(py)-y)
		for qx := max(x0, 0); qx <= min(x0+4, c.w-1); qx++ {
			v := energy * fy * (cdf(float64(qx)+1-x) - cdf(float64(qx)-x))
			if v < 1e-4 {
				continue
			}
			c.add(qx, py, col, float32(v))
			c.mask[py*c.w+qx] += float32(v * 0.6)
		}
	}
}

// line paints a thin line, its edges smoothed by its distance from each
// pixel.
func (c canvas) line(s [4]float64, width float64, col [3]float32) {
	ax, ay, bx, by := s[0], s[1], s[2], s[3]
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return
	}
	r := width/2 + 1
	for py := max(int(min(ay, by)-r), 0); py <= min(int(max(ay, by)+r), c.h-1); py++ {
		for qx := max(int(min(ax, bx)-r), 0); qx <= min(int(max(ax, bx)+r), c.w-1); qx++ {
			cx, cy := float64(qx)+0.5, float64(py)+0.5
			t := min(max(((cx-ax)*dx+(cy-ay)*dy)/l2, 0), 1)
			d := math.Hypot(cx-(ax+t*dx), cy-(ay+t*dy))
			if cov := min(max(width/2+0.5-d, 0), 1); cov > 0 {
				c.add(qx, py, col, float32(cov))
			}
		}
	}
}

// image tones the picture down to the screen: light past full rolls off
// softly, then sRGB, with a little noise so the dark gradients don't band.
func (c canvas) image(key bgKey) (*image.NRGBA, *image.Gray) {
	img := image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
	mask := image.NewGray(image.Rect(0, 0, c.w, c.h))
	seed := uint32(key.year)*2654435761 ^ uint32(key.w)<<16 ^ uint32(key.h)
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			i := y*c.w + x
			o := i * 4
			n := ditherNoise(uint32(x), uint32(y), seed)
			for ch := 0; ch < 3; ch++ {
				v := tone(float64(c.buf[i*3+ch]))*255 + n
				img.Pix[o+ch] = uint8(min(max(v, 0), 255))
			}
			img.Pix[o+3] = 255
			mask.Pix[i] = uint8(min(max(tone(float64(c.mask[i]))*255, 0), 255))
		}
	}
	return img, mask
}

// background paints the sky without its earned stars: a deep gradient,
// the year's Milky Way and faint clouds of light, the field stars, and in
// the full view the chart's rim and the months' edges.
func background(year int, view View, w, h int, px float64, ring bool, focus int) (buf, twk []float32) {
	buf, twk = make([]float32, w*h*3), make([]float32, w*h)
	rng := rand.New(rand.NewPCG(uint64(year), 0x6d696c6b))
	mw := newMilkyWay(rng)
	top, bottom := [3]float64{0.0009, 0.0013, 0.0040}, [3]float64{0.0055, 0.0075, 0.019}
	for y := 0; y < h; y++ {
		t := math.Pow(float64(y)/float64(max(h-1, 1)), 1.4)
		for x := 0; x < w; x++ {
			cx, cy := view.Unproject(float64(x)+0.5, float64(y)+0.5)
			col := mw.at(cx, cy)
			i := (y*w + x) * 3
			for ch := 0; ch < 3; ch++ {
				buf[i+ch] = float32(top[ch] + (bottom[ch]-top[ch])*t + col[ch])
			}
			if focus >= 0 && ring {
				if r := math.Hypot(cx, cy); r > rInner && r < 1 && monthAt(cx, cy) == focus {
					buf[i] += 0.0012
					buf[i+1] += 0.0016
					buf[i+2] += 0.0035
				}
			}
		}
	}
	c := canvas{w: w, h: h, buf: buf, mask: twk}
	if ring {
		paintRing(c, view, px)
	}
	paintField(c, view, rng, mw, px)
	return buf, twk
}

// monthAt is the month of the chart's slice that x, y is in.
func monthAt(x, y float64) int {
	a := math.Atan2(x, -y)
	if a < 0 {
		a += 2 * math.Pi
	}
	return min(int(a/monthW), 11)
}

// paintRing draws the chart's rim, its inner ring and the months' edges,
// barely there.
func paintRing(c canvas, view View, px float64) {
	col := [3]float32{0.010, 0.014, 0.026}
	circle := func(r float64) {
		n := int(2 * math.Pi * r * view.Scale / 3)
		for i := 0; i < n; i++ {
			a0, a1 := 2*math.Pi*float64(i)/float64(n), 2*math.Pi*float64(i+1)/float64(n)
			x0, y0 := view.Project(r*math.Sin(a0), -r*math.Cos(a0))
			x1, y1 := view.Project(r*math.Sin(a1), -r*math.Cos(a1))
			c.line([4]float64{x0, y0, x1, y1}, 0.8*px, col)
		}
	}
	circle(1)
	circle(rInner * 0.92)
	for m := 0; m < 12; m++ {
		a := float64(m) * monthW
		x0, y0 := view.Project(rInner*0.92*math.Sin(a), -rInner*0.92*math.Cos(a))
		x1, y1 := view.Project(math.Sin(a), -math.Cos(a))
		c.line([4]float64{x0, y0, x1, y1}, 0.7*px, [3]float32{0.006, 0.009, 0.017})
	}
}

// paintField scatters the faint stars no session lit, more of them along
// the Milky Way: the depth of a real sky.
func paintField(c canvas, view View, rng *rand.Rand, mw *milkyWay, px float64) {
	// Over the part of the chart in view, 900 to a unit square on average.
	x0, y0 := view.Unproject(0, 0)
	corners := [][2]float64{{x0, y0}}
	for _, p := range [][2]float64{{float64(c.w), 0}, {0, float64(c.h)}, {float64(c.w), float64(c.h)}} {
		x, y := view.Unproject(p[0], p[1])
		corners = append(corners, [2]float64{x, y})
	}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range corners {
		minX, maxX = min(minX, p[0]), max(maxX, p[0])
		minY, maxY = min(minY, p[1]), max(maxY, p[1])
	}
	// Stars are scattered over a fixed grid of cells, so each stays where it
	// is whatever the view: a cell's stars come from its own stream.
	const cell = 0.125
	base := rng.Uint64() | 1
	for gy := int(math.Floor(minY / cell)); gy <= int(math.Floor(maxY/cell)); gy++ {
		for gx := int(math.Floor(minX / cell)); gx <= int(math.Floor(maxX/cell)); gx++ {
			r := rand.New(rand.NewPCG(uint64(int64(gx)*73856093^int64(gy)*19349663), base))
			cx, cy := (float64(gx)+0.5)*cell, (float64(gy)+0.5)*cell
			n := int(cell * cell * 520 * (0.5 + 2.4*mw.band(cx, cy)))
			for i := 0; i < n; i++ {
				x, y := (float64(gx)+r.Float64())*cell, (float64(gy)+r.Float64())*cell
				b := math.Pow(r.Float64(), 4) // most very faint, a few brighter
				temp := 4200 + r.Float64()*7000
				sx, sy := view.Project(x, y)
				if sx < -2 || sy < -2 || sx > float64(c.w)+2 || sy > float64(c.h)+2 {
					continue
				}
				c.faint(sx, sy, 0.02+0.42*b, starColor(temp), px)
			}
		}
	}
}
