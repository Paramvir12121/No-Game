package video

import (
	"bufio"
	"errors"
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
// size asked for. The frames given out in the first round are kept (if
// they fit in gifMaxKept), and the later rounds give them out again as
// they are: nothing is drawn, scaled or copied.
type gifDecoder struct {
	g      *gif.GIF
	canvas *image.RGBA // the picture at full size
	prev   *image.RGBA // for DisposalPrevious
	w, h   int         // the frames given out
	i      int         // the next frame
	at     time.Duration
	total  time.Duration

	kept     []*image.RGBA // the frames given out, in order, while keeping them
	keep     bool          // they fit: keep them in the first round
	keptAll  bool          // the first round is kept: later ones copy
	keptTime []time.Duration
}

// gifMaxKept is how many bytes of frames a GIF may keep to play its later
// rounds from.
const gifMaxKept = 96 << 20

// gifDelay is a frame's delay; browsers show 0 or 1 (hundredths) as 0.1 s.
func gifDelay(d int) time.Duration {
	if d <= 1 {
		d = 10
	}
	return time.Duration(d) * 10 * time.Millisecond
}

// A GIF's frames are all kept decoded (a byte a pixel), and its picture
// so far as RGBA: GIFs needing more memory than this aren't played.
const (
	gifMaxCanvas = 16 << 20  // pixels: 4096×4096
	gifMaxFrames = 256 << 20 // bytes of frames
)

// gifScan reads a GIF's blocks, not decoding any picture, for its size and
// how many frames it has, stopping at stopAt frames (0: all of them).
func gifScan(r io.Reader, stopAt int) (w, h, frames int, err error) {
	br := bufio.NewReader(r)
	var hdr [13]byte // the header and the logical screen descriptor
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return 0, 0, 0, err
	}
	if string(hdr[:3]) != "GIF" {
		return 0, 0, 0, errors.New("not a GIF")
	}
	w, h = int(hdr[6])|int(hdr[7])<<8, int(hdr[8])|int(hdr[9])<<8
	table := func(flags byte) error { // a colour table, if flags say there is one
		if flags&0x80 != 0 {
			_, err := br.Discard(3 << (flags&7 + 1))
			return err
		}
		return nil
	}
	subBlocks := func() error {
		for {
			n, err := br.ReadByte()
			if err != nil || n == 0 {
				return err
			}
			if _, err := br.Discard(int(n)); err != nil {
				return err
			}
		}
	}
	if err := table(hdr[10]); err != nil {
		return 0, 0, 0, err
	}
	for stopAt <= 0 || frames < stopAt {
		b, err := br.ReadByte()
		if err == io.EOF && frames > 0 { // no trailer: Go's reader takes that
			break
		}
		if err != nil {
			return 0, 0, 0, err
		}
		switch b {
		case 0x21: // an extension: its label, then data
			if _, err := br.ReadByte(); err != nil {
				return 0, 0, 0, err
			}
			if err := subBlocks(); err != nil {
				return 0, 0, 0, err
			}
		case 0x2c: // a picture: where, its colours, LZW data
			var d [9]byte
			if _, err := io.ReadFull(br, d[:]); err != nil {
				return 0, 0, 0, err
			}
			if err := table(d[8]); err != nil {
				return 0, 0, 0, err
			}
			if _, err := br.ReadByte(); err != nil { // LZW code size
				return 0, 0, 0, err
			}
			if err := subBlocks(); err != nil {
				return 0, 0, 0, err
			}
			frames++
		case 0x3b: // the end
			return w, h, frames, nil
		default:
			return 0, 0, 0, fmt.Errorf("unknown block %#x", b)
		}
	}
	return w, h, frames, nil
}

func openGIF(path string, maxW, maxH int) (Decoder, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	name := filepath.Base(path)
	w, h, n, err := gifScan(f, 0)
	if err != nil {
		return nil, fmt.Errorf("%s isn't a GIF this app can read: %w", name, err)
	}
	if w*h > gifMaxCanvas || w*h*n > gifMaxFrames {
		return nil, fmt.Errorf("%s is too big a GIF to play (%d×%d, %d frames): make it smaller, or an MP4", name, w, h, n)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	g, err := gif.DecodeAll(f)
	if err != nil {
		return nil, fmt.Errorf("%s isn't a GIF this app can read: %w", name, err)
	}
	if len(g.Image) == 0 {
		return nil, fmt.Errorf("%s has no frames", name)
	}
	cw, ch := g.Config.Width, g.Config.Height
	if cw <= 0 || ch <= 0 {
		b := g.Image[0].Bounds()
		cw, ch = b.Max.X, b.Max.Y
	}
	d := &gifDecoder{g: g, canvas: image.NewRGBA(image.Rect(0, 0, cw, ch))}
	d.w, d.h = fit(cw, ch, maxW, maxH)
	d.keep = d.w*d.h*4*len(g.Image) <= gifMaxKept
	for _, dl := range g.Delay {
		d.total += gifDelay(dl)
	}
	return d, nil
}

func (d *gifDecoder) Next(dst *image.RGBA) (*image.RGBA, time.Duration, error) {
	if d.i >= len(d.g.Image) {
		return dst, 0, io.EOF
	}
	if d.keptAll { // a later round: the frame kept, as it is
		out, at := d.kept[d.i], d.keptTime[d.i]
		d.i++
		return out, at, nil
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
	drawPaletted(d.canvas, src)
	// While keeping the first round, each frame is made in its own image,
	// which is kept: dst isn't written to (it may be a frame kept).
	keeping := d.keep && len(d.kept) == d.i
	if keeping {
		dst = nil
	}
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
	if keeping {
		d.kept, d.keptTime = append(d.kept, out), append(d.keptTime, at)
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

// drawPaletted draws a GIF frame over the picture so far: its opaque
// pixels replace what is there, its transparent ones leave it. Colours
// are looked up once a frame rather than once a pixel, which is what
// image/draw does for a paletted picture. A palette with colours partly
// see-through (GIFs have none) is drawn by image/draw.
func drawPaletted(dst *image.RGBA, src *image.Paletted) {
	var lut [256][4]byte
	var opaque [256]bool
	for i, c := range src.Palette {
		r, g, b, a := c.RGBA()
		switch a {
		case 0:
		case 0xffff:
			lut[i], opaque[i] = [4]byte{byte(r >> 8), byte(g >> 8), byte(b >> 8), 0xff}, true
		default:
			draw.Draw(dst, src.Bounds(), src, src.Bounds().Min, draw.Over)
			return
		}
	}
	r := src.Bounds().Intersect(dst.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		si := src.PixOffset(r.Min.X, y)
		row := src.Pix[si : si+r.Dx()]
		di := dst.PixOffset(r.Min.X, y)
		out := dst.Pix[di : di+4*r.Dx() : di+4*r.Dx()]
		for x, idx := range row {
			if opaque[idx] {
				copy(out[4*x:4*x+4], lut[idx][:])
			}
		}
	}
}

func (d *gifDecoder) Rewind() error {
	d.keptAll = d.keep && len(d.kept) == len(d.g.Image)
	d.i, d.at = 0, 0
	return nil
}

func (d *gifDecoder) Duration() time.Duration { return d.total }
func (d *gifDecoder) Close() error            { return nil }
