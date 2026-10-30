package sky

import "math"

// starColor is the colour of a star at temperature kelvin (linear RGB,
// its brightest channel 1), softened: stars look nearly white, only
// tinted.
func starColor(kelvin float64) [3]float32 {
	t := kelvin / 100
	var r, g, b float64
	if t <= 66 {
		r = 255
		g = 99.4708025861*math.Log(t) - 161.1195681661
	} else {
		r = 329.698727446 * math.Pow(t-60, -0.1332047592)
		g = 288.1221695283 * math.Pow(t-60, -0.0755148492)
	}
	switch {
	case t >= 66:
		b = 255
	case t <= 19:
		b = 0
	default:
		b = 138.5177312231*math.Log(t-10) - 305.0447927307
	}
	c := [3]float64{toLinear(clamp01(r / 255)), toLinear(clamp01(g / 255)), toLinear(clamp01(b / 255))}
	top := max(c[0], c[1], c[2])
	var out [3]float32
	for i := range c {
		v := c[i] / top
		out[i] = float32(0.42 + 0.58*v) // tinted, not coloured
	}
	return out
}

func clamp01(v float64) float64 { return min(max(v, 0), 1) }

// toLinear and toSRGB convert between the screen's colour values and
// light.
func toLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func toSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// toneLUT maps light (by its square root, for detail in the dark) to the
// screen value: light past full rolls off softly instead of clipping.
var toneLUT = func() []float64 {
	const n = 4096
	lut := make([]float64, n+1)
	for i := range lut {
		s := float64(i) / n * toneMaxSqrt
		lut[i] = toSRGB(1 - math.Exp(-s*s))
	}
	return lut
}()

const toneMaxSqrt = 3 // light up to 9 times full

// tone is the screen value (0..1) for light v.
func tone(v float64) float64 {
	if v <= 0 {
		return 0
	}
	f := math.Sqrt(v) / toneMaxSqrt * float64(len(toneLUT)-1)
	i := int(f)
	if i >= len(toneLUT)-1 {
		return toneLUT[len(toneLUT)-1]
	}
	return lerp(toneLUT[i], toneLUT[i+1], f-float64(i))
}

// ditherNoise is triangular noise of about ±1 step for pixel x, y.
func ditherNoise(x, y, seed uint32) float64 {
	a := float64(hash(x, y, seed)&0xffff) / 0xffff
	b := float64(hash(x, y, seed^0x9e3779b9)&0xffff) / 0xffff
	return a + b - 1
}
