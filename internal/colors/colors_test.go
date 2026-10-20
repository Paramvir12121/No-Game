package colors

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"#7653bf": "#7653bf", "7653BF": "#7653bf", " #7653Bf ": "#7653bf",
		"#abc": "#aabbcc", "fff": "#ffffff",
	} {
		if got, ok := Normalize(in); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "#", "#12345", "#1234567", "#ggg000", "red", "#12 456"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestHSLRoundTrip(t *testing.T) {
	for _, c := range []color.NRGBA{{0x76, 0x53, 0xbf, 0xff}, {0, 0, 0, 0xff}, {0xff, 0xff, 0xff, 0xff},
		{0xff, 0, 0, 0xff}, {0x12, 0xc4, 0x7a, 0xff}, {0x80, 0x80, 0x80, 0xff}, {0xf5, 0xc5, 0x18, 0x40}} {
		if got := ToHSL(c).NRGBA(c.A); got != c {
			t.Errorf("%v → %v → %v", c, ToHSL(c), got)
		}
	}
	if h := ToHSL(color.NRGBA{0, 0, 0xff, 0xff}); math.Abs(h.H-240) > 0.01 || h.S != 1 || h.L != 0.5 {
		t.Errorf("blue %v", h)
	}
}

func TestContrastAndOn(t *testing.T) {
	white, black := color.White, color.Black
	if c := Contrast(white, black); math.Abs(c-21) > 0.01 {
		t.Fatalf("white on black %v", c)
	}
	violet, _ := Parse("#7653bf")
	if c := Contrast(violet, white); math.Abs(c-5.59) > 0.01 {
		t.Fatalf("violet %v", c)
	}
	// Any colour gets text that reads on it.
	for r := 0; r < 256; r += 15 {
		for g := 0; g < 256; g += 15 {
			for b := 0; b < 256; b += 15 {
				c := color.NRGBA{uint8(r), uint8(g), uint8(b), 0xff}
				if cr := Contrast(c, On(c)); cr < 4.5 {
					t.Fatalf("%v: text at %.2f", c, cr)
				}
			}
		}
	}
	yellow, _ := Parse("#f5c518")
	if On(yellow) != Ink || On(violet) != (color.NRGBA{0xff, 0xff, 0xff, 0xff}) {
		t.Fatal("text colours")
	}
}

func TestApart(t *testing.T) {
	dark := color.NRGBA{0x1a, 0x12, 0x24, 0xff}
	light := color.NRGBA{0xfa, 0xf8, 0xfc, 0xff}
	navy, _ := Parse("#1a2350")
	if got := Apart(navy, dark, 3); Contrast(got, dark) < 3 || ToHSL(got).L <= ToHSL(navy).L {
		t.Fatalf("navy on dark: %v", got)
	}
	yellow, _ := Parse("#f5c518")
	if got := Apart(yellow, light, 3); Contrast(got, light) < 3 {
		t.Fatalf("yellow on light: %v", got)
	}
	violet, _ := Parse("#7653bf")
	if Apart(violet, dark, 3) != violet || Apart(violet, light, 3) != violet {
		t.Fatal("violet needs no change")
	}
}

func TestRetint(t *testing.T) {
	violet, _ := Parse("#7653bf")
	glass := color.NRGBA{26, 18, 36, 0xbc}
	if Retint(glass, violet, violet) != glass {
		t.Fatal("violet changes nothing")
	}
	teal, _ := Parse("#0e7c7b")
	got := ToHSL(Retint(glass, violet, teal))
	if math.Abs(got.H-(ToHSL(glass).H+ToHSL(teal).H-ToHSL(violet).H)) > 3 {
		t.Fatalf("hue %v", got.H)
	}
	if Retint(glass, violet, teal).A != glass.A {
		t.Fatal("alpha")
	}
	grey, _ := Parse("#808080")
	if g := ToHSL(Retint(glass, violet, grey)); g.S > 0.01 {
		t.Fatalf("grey accent: saturation %v", g.S)
	}
}

func TestDominant(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			c := color.NRGBA{0x10, 0x10, 0x10, 0xff} // mostly dark
			switch {
			case x < 120:
				c = color.NRGBA{0x20, 0x90, 0x60, 0xff} // a green field
			case x < 150:
				c = color.NRGBA{0xd0, 0x40, 0x30, 0xff} // a little red
			}
			img.Set(x, y, c)
		}
	}
	c, ok := Dominant(img)
	if !ok || ToHSL(c).H < 140 || ToHSL(c).H > 170 {
		t.Fatalf("got %v %v (hue %v)", c, ok, ToHSL(c).H)
	}
	a := Accent(c)
	if Contrast(a, color.White) < 4.5 {
		t.Fatalf("accent %v: white text at %.2f", a, Contrast(a, color.White))
	}
	grey := image.NewGray(image.Rect(0, 0, 50, 50))
	for i := range grey.Pix {
		grey.Pix[i] = uint8(i)
	}
	if _, ok := Dominant(grey); ok {
		t.Fatal("a grey picture has no colour")
	}
}
