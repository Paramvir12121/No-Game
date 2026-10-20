// Package colors is the colour arithmetic behind the app's accent colour:
// colour codes, HSL, contrast as WCAG measures it, and the main colour of
// a picture.
package colors

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// Parse reads a colour code: #rrggbb or #rgb, the # optional, any case.
func Parse(s string) (color.NRGBA, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return color.NRGBA{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}, true
}

// Hex is c's colour code, #rrggbb (no alpha).
func Hex(c color.Color) string {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return fmt.Sprintf("#%02x%02x%02x", n.R, n.G, n.B)
}

// Normalize is a colour code written the one way: #rrggbb, lower case.
func Normalize(s string) (string, bool) {
	c, ok := Parse(s)
	if !ok {
		return "", false
	}
	return Hex(c), true
}

// HSL is a colour as hue (degrees, 0 to 360), saturation and lightness
// (0 to 1).
type HSL struct{ H, S, L float64 }

// ToHSL converts c (its alpha is ignored).
func ToHSL(c color.NRGBA) HSL {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l := (hi + lo) / 2
	if hi == lo {
		return HSL{0, 0, l}
	}
	d := hi - lo
	s := d / (1 - math.Abs(2*l-1))
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return HSL{h, s, l}
}

// NRGBA converts back, with alpha a.
func (c HSL) NRGBA(a uint8) color.NRGBA {
	h := math.Mod(c.H, 360)
	if h < 0 {
		h += 360
	}
	s, l := clamp01(c.S), clamp01(c.L)
	ch := (1 - math.Abs(2*l-1)) * s
	x := ch * (1 - math.Abs(math.Mod(h/60, 2)-1))
	var r, g, b float64
	switch {
	case h < 60:
		r, g = ch, x
	case h < 120:
		r, g = x, ch
	case h < 180:
		g, b = ch, x
	case h < 240:
		g, b = x, ch
	case h < 300:
		r, b = x, ch
	default:
		r, b = ch, x
	}
	m := l - ch/2
	to8 := func(v float64) uint8 { return uint8(math.Round(clamp01(v+m) * 255)) }
	return color.NRGBA{R: to8(r), G: to8(g), B: to8(b), A: a}
}

func clamp01(v float64) float64 { return min(max(v, 0), 1) }

// Luminance is c's relative luminance (WCAG 2), 0 (black) to 1 (white).
func Luminance(c color.Color) float64 {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	ch := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(n.R) + 0.7152*ch(n.G) + 0.0722*ch(n.B)
}

// Contrast is the WCAG contrast ratio of two colours, 1 to 21. Text wants
// 4.5 or more; a control's outline against what is around it, 3.
func Contrast(a, b color.Color) float64 {
	la, lb := Luminance(a), Luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// Ink is the text colour used on light colours: so near black that every
// colour reads 4.5:1 with it or with white (a softer grey wouldn't).
var Ink = color.NRGBA{R: 0x05, G: 0x04, B: 0x07, A: 0xff}

// On is the text colour for a fill of c: white, or Ink on a light colour.
// Whichever reads better, it is at least 4.5:1.
func On(c color.Color) color.NRGBA {
	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	if Contrast(c, white) >= Contrast(c, Ink) {
		return white
	}
	return Ink
}

// Apart is c made lighter or darker, as little as needed, so that it
// stands out from surface by ratio (when it can). A dark accent is lifted
// on a dark window, a pale one deepened on a light window.
func Apart(c color.NRGBA, surface color.Color, ratio float64) color.NRGBA {
	h := ToHSL(c)
	lighter := Luminance(surface) < 0.2
	for range 50 {
		out := h.NRGBA(c.A)
		if Contrast(out, surface) >= ratio || (lighter && h.L >= 0.95) || (!lighter && h.L <= 0.05) {
			return out
		}
		if lighter {
			h.L += 0.02
		} else {
			h.L -= 0.02
		}
	}
	return h.NRGBA(c.A)
}

// Retint gives c, a colour designed around base, the hue of to instead:
// its hue turns as far as to's is from base's, and it loses saturation as
// far as to is greyer than base. With to == base it is c.
func Retint(c, base, to color.NRGBA) color.NRGBA {
	if c == (color.NRGBA{A: c.A}) || base == to {
		return c
	}
	hb, ht, hc := ToHSL(base), ToHSL(to), ToHSL(c)
	hc.H += ht.H - hb.H
	if hb.S > 0 {
		hc.S *= min(1, ht.S/hb.S)
	}
	return hc.NRGBA(c.A)
}

// Accent shapes a colour taken from a picture into one fit for buttons
// and highlights: not washed out, not too dark or pale, and with white
// text readable on it where the colour allows.
func Accent(c color.NRGBA) color.NRGBA {
	h := ToHSL(c)
	h.S = min(max(h.S, 0.35), 0.8)
	h.L = min(max(h.L, 0.35), 0.55)
	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	for Contrast(h.NRGBA(0xff), white) < 4.5 && h.L > 0.25 {
		h.L -= 0.02
	}
	return h.NRGBA(0xff)
}

// Dominant is the main colour of a picture: the most common hue among
// its colourful pixels (greys, near-black and near-white don't count),
// averaged. ok is false for a picture with next to no colour.
func Dominant(img image.Image) (c color.NRGBA, ok bool) {
	b := img.Bounds()
	if b.Empty() {
		return color.NRGBA{}, false
	}
	// About 120×120 samples, whatever the size.
	step := max(1, max(b.Dx(), b.Dy())/120)
	const buckets = 36 // 10° each
	var weight [buckets]float64
	var sum [buckets][3]float64
	samples := 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			p := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			samples++
			if p.A < 0x80 {
				continue
			}
			h := ToHSL(p)
			if h.S < 0.2 || h.L < 0.1 || h.L > 0.92 {
				continue
			}
			w := h.S * (1 - math.Abs(2*h.L-1)) // chroma: vivid counts most
			i := int(h.H/10) % buckets
			weight[i] += w
			sum[i][0] += w * float64(p.R)
			sum[i][1] += w * float64(p.G)
			sum[i][2] += w * float64(p.B)
		}
	}
	// The hue with the most weight, its neighbours included (a hue on a
	// bucket's edge isn't split).
	best, bestW, total := 0, 0.0, 0.0
	for i := range buckets {
		total += weight[i]
		w := weight[(i+buckets-1)%buckets] + weight[i] + weight[(i+1)%buckets]
		if w > bestW {
			best, bestW = i, w
		}
	}
	if samples == 0 || total < 0.02*float64(samples) {
		return color.NRGBA{}, false
	}
	var r, g, bl float64
	for _, i := range []int{(best + buckets - 1) % buckets, best, (best + 1) % buckets} {
		r, g, bl = r+sum[i][0], g+sum[i][1], bl+sum[i][2]
	}
	return color.NRGBA{R: uint8(r / bestW), G: uint8(g / bestW), B: uint8(bl / bestW), A: 0xff}, true
}
