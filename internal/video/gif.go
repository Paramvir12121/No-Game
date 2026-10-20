package video

import (
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"io"
	"os"
	"path/filepath"
	"time"

	xdraw "golang.org/x/image/draw"
)

// gifDecoder plays an animated GIF: each frame is drawn onto the picture
// so far, as the GIF's disposal methods say, then scaled to the frame
// size asked for.
type gifDecoder struct {
	g      *gif.GIF
	canvas *image.RGBA // the picture at full size
	prev   *image.RGBA // for DisposalPrevious
	w, h   int         // the frames given out
	i      int         // the next frame
	at     time.Duration
	total  time.Duration
}

// gifDelay is a frame's delay; browsers show 0 or 1 (hundredths) as 0.1 s.
func gifDelay(d int) time.Duration {
	if d <= 1 {
		d = 10
	}
	return time.Duration(d) * 10 * time.Millisecond
}

func openGIF(path string, maxW, maxH int) (Decoder, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil {
		return nil, fmt.Errorf("%s isn't a GIF this app can read: %w", filepath.Base(path), err)
	}
	if len(g.Image) == 0 {
		return nil, fmt.Errorf("%s has no frames", filepath.Base(path))
	}
	cw, ch := g.Config.Width, g.Config.Height
	if cw <= 0 || ch <= 0 {
		b := g.Image[0].Bounds()
		cw, ch = b.Max.X, b.Max.Y
	}
	d := &gifDecoder{g: g, canvas: image.NewRGBA(image.Rect(0, 0, cw, ch))}
	d.w, d.h = fit(cw, ch, maxW, maxH)
	for _, dl := range g.Delay {
		d.total += gifDelay(dl)
	}
	return d, nil
}

func (d *gifDecoder) Next(dst *image.RGBA) (*image.RGBA, time.Duration, error) {
	if d.i >= len(d.g.Image) {
		return dst, 0, io.EOF
	}
	if d.i == 0 {
		draw.Draw(d.canvas, d.canvas.Bounds(), image.Transparent, image.Point{}, draw.Src)
	}
	src := d.g.Image[d.i]
	disposal := byte(0)
	if d.i < len(d.g.Disposal) {
		disposal = d.g.Disposal[d.i]
	}
	if disposal == gif.DisposalPrevious {
		if d.prev == nil {
			d.prev = image.NewRGBA(d.canvas.Bounds())
		}
		copy(d.prev.Pix, d.canvas.Pix)
	}
	draw.Draw(d.canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
	out := frame(dst, d.w, d.h)
	if d.w == d.canvas.Rect.Dx() && d.h == d.canvas.Rect.Dy() {
		copy(out.Pix, d.canvas.Pix)
	} else {
		xdraw.ApproxBiLinear.Scale(out, out.Bounds(), d.canvas, d.canvas.Bounds(), draw.Src, nil)
	}
	at := d.at
	if d.i < len(d.g.Delay) {
		d.at += gifDelay(d.g.Delay[d.i])
	}
	// Ready for the next frame.
	switch disposal {
	case gif.DisposalBackground:
		draw.Draw(d.canvas, src.Bounds(), image.Transparent, image.Point{}, draw.Src)
	case gif.DisposalPrevious:
		copy(d.canvas.Pix, d.prev.Pix)
	}
	d.i++
	return out, at, nil
}

func (d *gifDecoder) Rewind() error {
	d.i, d.at = 0, 0
	return nil
}

func (d *gifDecoder) Duration() time.Duration { return d.total }
func (d *gifDecoder) Close() error            { return nil }
