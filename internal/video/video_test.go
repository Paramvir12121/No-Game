package video

import (
	"errors"
	"image"
	"image/color"
	"image/gif"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeGIF writes an n-frame w×h GIF, frame i a solid shade, each shown
// for delay hundredths of a second.
func writeGIF(t *testing.T, path string, n, w, h, delay int) {
	t.Helper()
	pal := color.Palette{color.Black, color.White, color.RGBA{R: 200, A: 255}, color.RGBA{G: 200, A: 255}}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: w, Height: h}}
	for i := 0; i < n; i++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for p := range img.Pix {
			img.Pix[p] = uint8(i % len(pal))
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, delay)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := gif.EncodeAll(f, g); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestGIFFramesLoopAndScale(t *testing.T) {
	p := filepath.Join(t.TempDir(), "loop.gif")
	writeGIF(t, p, 3, 400, 200, 5)
	d, err := Open(p, 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.Duration() != 150*time.Millisecond {
		t.Fatalf("duration %v", d.Duration())
	}
	var buf *image.RGBA
	var ats []time.Duration
	for {
		img, at, err := d.Next(buf)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if img.Rect.Dx() != 100 || img.Rect.Dy() != 50 {
			t.Fatalf("frame %v, want 100×50 (fitted, same shape)", img.Rect)
		}
		if buf != nil && img != buf {
			t.Fatal("the buffer given wasn't reused")
		}
		buf = img
		ats = append(ats, at)
	}
	if len(ats) != 3 || ats[1] != 50*time.Millisecond || ats[2] != 100*time.Millisecond {
		t.Fatalf("times %v", ats)
	}
	if err := d.Rewind(); err != nil {
		t.Fatal(err)
	}
	img, at, err := d.Next(nil)
	if err != nil || at != 0 || img.RGBAAt(0, 0) != (color.RGBA{A: 255}) {
		t.Fatalf("after rewind: %v %v %v", img.RGBAAt(0, 0), at, err)
	}
}

func TestPosterAndUnsupported(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "small.gif")
	writeGIF(t, p, 2, 40, 30, 0)
	img, err := Poster(p, 1280, 720)
	if err != nil || img.Rect.Dx() != 40 || img.Rect.Dy() != 30 { // never scaled up
		t.Fatalf("poster %v %v", img, err)
	}
	if !IsVideo("clip.MP4") || IsVideo("photo.jpg") {
		t.Fatal("IsVideo")
	}
	if _, err := Open(filepath.Join(dir, "none"), 10, 10); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("no extension: %v", err)
	}
	junk := filepath.Join(dir, "junk.gif")
	os.WriteFile(junk, []byte("not a gif"), 0o644)
	if _, err := Open(junk, 10, 10); err == nil {
		t.Fatal("junk opened")
	}
}

func TestFit(t *testing.T) {
	for _, c := range []struct{ w, h, mw, mh, ww, wh int }{
		{1920, 1080, 1280, 720, 1280, 720},
		{1080, 1920, 1280, 720, 405, 720},
		{640, 360, 1280, 720, 640, 360},
		{3000, 1000, 1280, 720, 1280, 427},
	} {
		if w, h := fit(c.w, c.h, c.mw, c.mh); w != c.ww || h != c.wh {
			t.Errorf("fit(%d×%d) = %d×%d, want %d×%d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
}
