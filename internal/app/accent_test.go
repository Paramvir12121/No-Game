package app

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"nogame/internal/colors"
	"nogame/internal/model"
)

func TestSetAccent(t *testing.T) {
	s, _, _ := bgService(t)
	if got := s.Settings().AccentColor; got != model.DefaultAccent {
		t.Fatalf("default %q", got)
	}
	if err := s.SetAccent("#0E7C7B"); err != nil || s.Settings().AccentColor != "#0e7c7b" {
		t.Fatalf("%v %q", err, s.Settings().AccentColor)
	}
	if err := s.SetAccent("teal"); err == nil || s.Settings().AccentColor != "#0e7c7b" {
		t.Fatalf("a name isn't a code: %v", err)
	}
}

// writeSolid writes a w×h PNG, left half c, right half dark grey.
func writeSolid(t *testing.T, path string, c color.NRGBA) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			if x < 40 {
				img.Set(x, y, c)
			} else {
				img.Set(x, y, color.NRGBA{0x22, 0x22, 0x22, 0xff})
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	png.Encode(f, img)
	f.Close()
}

// Match background takes the image's main colour (the video's still when
// the video shows); the gradient's is the default.
func TestBackgroundAccent(t *testing.T) {
	s, _, _ := bgService(t)
	if c, err := s.BackgroundAccent(); err != nil || c != model.DefaultAccent {
		t.Fatalf("gradient: %q %v", c, err)
	}
	p := filepath.Join(t.TempDir(), "forest.png")
	writeSolid(t, p, color.NRGBA{0x2a, 0x9d, 0x55, 0xff})
	if err := s.SetBackground(p); err != nil {
		t.Fatal(err)
	}
	code, err := s.BackgroundAccent()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := colors.Parse(code)
	if h := colors.ToHSL(c).H; h < 125 || h > 160 {
		t.Fatalf("%s: hue %v, want green", code, h)
	}
	if colors.Contrast(c, color.White) < 4.5 {
		t.Fatalf("%s: white text unreadable", code)
	}
	clip := filepath.Join(t.TempDir(), "rain.gif")
	writeTestGIF(t, clip, 2) // black and white
	if err := s.SetBackgroundVideo(clip); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BackgroundAccent(); !errors.Is(err, ErrNoColour) {
		t.Fatalf("the video's grey still: %v", err)
	}
}
