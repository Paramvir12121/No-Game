package platform

import (
	"image"
	"image/color"
	"testing"
)

// A picture in four coloured quarters, 200×100.
func quarters() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			c := color.NRGBA{A: 255}
			if x >= 100 {
				c.R = 255
			}
			if y >= 50 {
				c.G = 255
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// The wallpaper under a widget is the part of the picture Windows shows
// there, laid out as Windows lays it: filled, fitted, stretched, centred
// or tiled, on the widget's own monitor.
func TestWallpaperUnder(t *testing.T) {
	img := quarters()
	bg := color.NRGBA{B: 255, A: 255}
	mon := Rect{1000, 0, 400, 400} // a second monitor, square
	at := func(style WallStyle, r Rect) color.NRGBA {
		return WallpaperUnder(img, style, bg, mon, r, 1).NRGBAAt(0, 0)
	}
	top, topRight, bottom := color.NRGBA{A: 255}, color.NRGBA{R: 255, A: 255}, color.NRGBA{G: 255, A: 255}
	for _, c := range []struct {
		name  string
		style WallStyle
		r     Rect
		want  color.NRGBA
	}{
		// Fill: scaled ×4 to 800×400, centred, so x 200–600 of it shows.
		{"fill, top left", WallFill, Rect{1000, 0, 4, 4}, top},
		{"fill, right half", WallFill, Rect{1250, 10, 4, 4}, topRight},
		{"fill, bottom", WallFill, Rect{1000, 300, 4, 4}, bottom},
		// Fit: scaled ×2 to 400×200, centred: the colour above and below.
		{"fit, above the picture", WallFit, Rect{1000, 10, 4, 4}, bg},
		{"fit, in it", WallFit, Rect{1300, 110, 4, 4}, topRight},
		// Stretch: 400×400, the bottom half green.
		{"stretch, bottom left", WallStretch, Rect{1010, 390, 4, 4}, bottom},
		// Centre: its own size in the middle (x 100–300, y 150–250).
		{"centre, outside", WallCenter, Rect{1010, 10, 4, 4}, bg},
		{"centre, top right of it", WallCenter, Rect{1250, 160, 4, 4}, topRight},
		// Tile: repeated from the monitor's corner.
		{"tile, second copy", WallTile, Rect{1210, 110, 4, 4}, top},
	} {
		if got := at(c.style, c.r); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// No picture: the colour; smaller by scale.
	small := WallpaperUnder(nil, WallFill, bg, mon, Rect{1000, 0, 80, 40}, 4)
	if small.Bounds().Dx() != 20 || small.Bounds().Dy() != 10 || small.NRGBAAt(5, 5) != bg {
		t.Errorf("no picture: %v, %v", small.Bounds(), small.NRGBAAt(5, 5))
	}
}

// A big wallpaper is kept smaller, its shape and its picture kept.
func TestShrink(t *testing.T) {
	img := quarters() // 200×100
	if Shrink(img, 300) != image.Image(img) {
		t.Error("one that fits is kept as it is")
	}
	s := Shrink(img, 50)
	if b := s.Bounds(); b.Dx() != 50 || b.Dy() != 25 {
		t.Fatalf("shrunk to %v", b)
	}
	if c := color.NRGBAModel.Convert(s.At(40, 20)).(color.NRGBA); c != (color.NRGBA{R: 255, G: 255, A: 255}) {
		t.Errorf("bottom right %v", c)
	}
}
