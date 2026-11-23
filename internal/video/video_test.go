package video

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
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
		if buf != nil && img != buf && !d.(*gifDecoder).keep {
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
// pictures at the same times, given out without a copy. One too big to
// keep plays as before.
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
			// A later round gives out the frames kept, as they are: not
			// copied into the buffer given.
			buf := image.NewRGBA(image.Rect(0, 0, 100, 50))
			img, _, _ := d.Next(buf)
			if keep && (img == buf || img != d.(*gifDecoder).kept[0]) {
				t.Fatalf("round %d: a copy of the frame kept", round+2)
			}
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

// A GIF frame is drawn over the picture so far as image/draw would: its
// opaque pixels over, its transparent ones leaving what is there, only
// where the frame is, and a palette with see-through colours by
// image/draw itself.
func TestDrawPalettedLikeImageDraw(t *testing.T) {
	for _, partly := range []bool{false, true} {
		pal := color.Palette{color.RGBA{}, color.RGBA{R: 200, G: 10, B: 30, A: 255}, color.RGBA{G: 90, B: 250, A: 255}, color.White}
		if partly {
			pal[2] = color.RGBA{G: 60, B: 90, A: 128}
		}
		under := image.NewRGBA(image.Rect(0, 0, 40, 30))
		for i := range under.Pix {
			under.Pix[i] = byte(i * 31)
		}
		src := image.NewPaletted(image.Rect(7, 5, 47, 22), pal) // sticks out on the right
		for i := range src.Pix {
			src.Pix[i] = byte(i*7) % byte(len(pal))
		}
		want := image.NewRGBA(under.Rect)
		copy(want.Pix, under.Pix)
		draw.Draw(want, src.Bounds(), src, src.Bounds().Min, draw.Over)
		got := image.NewRGBA(under.Rect)
		copy(got.Pix, under.Pix)
		drawPaletted(got, src)
		if string(got.Pix) != string(want.Pix) {
			t.Fatalf("partly see-through %v: differs from image/draw", partly)
		}
	}
}

// BenchmarkGIFRound: a round of a GIF of 30 frames: one of 480×270 scaled
// to 320×180, and a 1280×720 one shown as it is; the first round (drawn
// and scaled) and later ones (the frames kept).
func BenchmarkGIFRound(b *testing.B) {
	for _, c := range []struct {
		name       string
		w, h, maxW int
	}{{"480x270", 480, 270, 320}, {"720p", 1280, 720, 1280}} {
		p := filepath.Join(b.TempDir(), "bench.gif")
		writeGIF(&testing.T{}, p, 30, c.w, c.h, 4)
		for _, later := range []bool{false, true} {
			name := c.name + "/first"
			if later {
				name = c.name + "/later"
			}
			b.Run(name, func(b *testing.B) {
				d, err := Open(p, c.maxW, c.maxW)
				if err != nil {
					b.Fatal(err)
				}
				defer d.Close()
				d.(*gifDecoder).keep = later
				round := func() {
					var buf *image.RGBA
					for {
						img, _, err := d.Next(buf)
						if err != nil {
							break
						}
						buf = img
					}
					d.Rewind()
				}
				round()
				b.ResetTimer()
				for range b.N {
					round()
				}
			})
		}
	}
}
