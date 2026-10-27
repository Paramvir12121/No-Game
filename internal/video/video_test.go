package video

import (
	"errors"
	"image"
	"image/color"
	"image/gif"
	"io"
	"os"
	"path/filepath"
	"strings"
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

// The block scan counts frames (with their own colour tables too) without
// decoding them, and Animated stops at the second.
func TestGIFScan(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []int{1, 2, 7} {
		p := filepath.Join(dir, "a.gif")
		g := &gif.GIF{Config: image.Config{Width: 20, Height: 10}}
		for i := 0; i < n; i++ {
			pal := color.Palette{color.Black, color.RGBA{R: uint8(i * 30), A: 255}} // a table each
			g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 20, 10), pal))
			g.Delay = append(g.Delay, 5)
		}
		f, _ := os.Create(p)
		if err := gif.EncodeAll(f, g); err != nil {
			t.Fatal(err)
		}
		f.Close()
		f, _ = os.Open(p)
		w, h, frames, err := gifScan(f, 0)
		f.Close()
		if err != nil || w != 20 || h != 10 || frames != n {
			t.Fatalf("%d frames: scanned %d×%d, %d frames, %v", n, w, h, frames, err)
		}
		if Animated(p) != (n > 1) {
			t.Fatalf("%d frames: animated %v", n, Animated(p))
		}
	}
}

// A GIF too big to hold decoded is refused before it is decoded: this one
// is 35 bytes but says it is 8000×8000.
func TestGIFTooBig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.gif")
	data := []byte("GIF89a\x40\x1f\x40\x1f\x80\x00\x00" + // 8000×8000, a 2-colour table
		"\x00\x00\x00\xff\xff\xff" +
		"\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00" + // a 1×1 picture
		"\x02\x02\x44\x01\x00" + "\x3b")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Open(p, 100, 100)
	if err == nil || !strings.Contains(err.Error(), "too big") {
		t.Fatalf("got %v", err)
	}
}

// playGIFRound reads a round of d's frames: copies of them and their times.
func playGIFRound(t testing.TB, d Decoder) ([]*image.RGBA, []time.Duration) {
	var imgs []*image.RGBA
	var ats []time.Duration
	var buf *image.RGBA
	for {
		img, at, err := d.Next(buf)
		if errors.Is(err, io.EOF) {
			return imgs, ats
		}
		if err != nil {
			t.Fatal(err)
		}
		c := image.NewRGBA(img.Rect)
		copy(c.Pix, img.Pix)
		imgs, ats, buf = append(imgs, c), append(ats, at), img
	}
}

// The later rounds of a GIF are the first one's frames, kept: the same
// pictures at the same times, and changing what was given doesn't change
// what is kept. One too big to keep plays as before.
func TestGIFKeepsItsFrames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "loop.gif")
	writeGIF(t, p, 4, 400, 200, 5)
	for _, keep := range []bool{true, false} {
		d, err := Open(p, 100, 100)
		if err != nil {
			t.Fatal(err)
		}
		d.(*gifDecoder).keep = keep
		first, ats := playGIFRound(t, d)
		for round := 0; round < 2; round++ {
			d.Rewind()
			if d.(*gifDecoder).keptAll != keep {
				t.Fatalf("keep %v: kept all %v", keep, d.(*gifDecoder).keptAll)
			}
			// Spoil the frame given: the next round is still right.
			img, _, _ := d.Next(nil)
			img.Pix[0] = 99
			d.Rewind()
			again, ats2 := playGIFRound(t, d)
			if len(again) != len(first) {
				t.Fatalf("keep %v: %d frames, then %d", keep, len(first), len(again))
			}
			for i := range first {
				if ats2[i] != ats[i] || string(again[i].Pix) != string(first[i].Pix) {
					t.Fatalf("keep %v, round %d: frame %d differs", keep, round+2, i)
				}
			}
		}
		d.Close()
	}
}

// BenchmarkGIFRound: a round of a 480×270 GIF of 30 frames, scaled to
// 320×180, the first time (drawn and scaled) and later (copies).
func BenchmarkGIFRound(b *testing.B) {
	p := filepath.Join(b.TempDir(), "bench.gif")
	t := &testing.T{}
	writeGIF(t, p, 30, 480, 270, 4)
	for _, later := range []bool{false, true} {
		name := "first"
		if later {
			name = "later"
		}
		b.Run(name, func(b *testing.B) {
			d, err := Open(p, 320, 180)
			if err != nil {
				b.Fatal(err)
			}
			defer d.Close()
			d.(*gifDecoder).keep = later
			playGIFRound(b, d)
			d.Rewind()
			b.ResetTimer()
			for range b.N {
				playGIFRound(b, d)
				d.Rewind()
			}
		})
	}
}
