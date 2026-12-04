package platform

import (
	"image"
	"image/color"
)

// The desktop's wallpaper, as Windows shows it, so a desktop widget can
// frost what is under it: Windows won't show an OpenGL window's own
// transparency (or blur what is behind one), so a widget draws the part
// of the wallpaper under it itself, blurred, as Home's glass blurs Home's
// backdrop.

// WallStyle is how the wallpaper is laid on each monitor (Windows'
// Personalize › Background › Choose a fit).
type WallStyle int

const (
	WallFill    WallStyle = iota // scaled to cover the monitor, cropped (Windows' default)
	WallFit                      // scaled to fit inside, the colour around it
	WallStretch                  // stretched to the monitor
	WallCenter                   // at its own size, in the middle
	WallTile                     // at its own size, repeated
	WallSpan                     // across every monitor (taken as Fill on each)
)

// Wallpaper is the desktop's background: a picture (Path) laid out by
// Style, over Color (which shows round a picture that doesn't cover the
// monitor, or alone, with no picture).
type Wallpaper struct {
	Path  string
	Style WallStyle
	Color color.NRGBA
}

// WallpaperUnder draws what the wallpaper img (nil: only c) shows under
// the rectangle r of the monitor mon, laid out by style, at 1/scale of
// its size in pixels (it is to be blurred: a smaller copy is as good, and
// quicker). Positions are the screen's, in pixels.
func WallpaperUnder(img image.Image, style WallStyle, c color.NRGBA, mon, r Rect, scale int) *image.NRGBA {
	scale = max(scale, 1)
	w, h := max(r.W/scale, 1), max(r.H/scale, 1)
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	var b image.Rectangle
	if img != nil {
		b = img.Bounds()
	}
	iw, ih := float64(b.Dx()), float64(b.Dy())
	mw, mh := float64(mon.W), float64(mon.H)
	// The picture's place on the monitor: (ox, oy) its top left, sx, sy
	// its scale.
	sx, sy, ox, oy := 1.0, 1.0, 0.0, 0.0
	if img != nil && iw > 0 && ih > 0 && mw > 0 && mh > 0 {
		switch style {
		case WallFit:
			sx = min(mw/iw, mh/ih)
			sy = sx
		case WallStretch:
			sx, sy = mw/iw, mh/ih
		case WallCenter, WallTile:
		default: // Fill, Span
			sx = max(mw/iw, mh/ih)
			sy = sx
		}
		if style != WallTile {
			ox, oy = (mw-iw*sx)/2, (mh-ih*sy)/2
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// The middle of this output pixel, on the monitor.
			mx := float64(r.X-mon.X) + (float64(x)+0.5)*float64(r.W)/float64(w)
			my := float64(r.Y-mon.Y) + (float64(y)+0.5)*float64(r.H)/float64(h)
			px := c
			if img != nil && iw > 0 && ih > 0 {
				ix, iy := (mx-ox)/sx, (my-oy)/sy
				if style == WallTile {
					ix, iy = wrap(ix, iw), wrap(iy, ih)
				}
				if ix >= 0 && iy >= 0 && ix < iw && iy < ih {
					px = color.NRGBAModel.Convert(img.At(b.Min.X+int(ix), b.Min.Y+int(iy))).(color.NRGBA)
				}
			}
			out.SetNRGBA(x, y, px)
		}
	}
	return out
}

// wrap is v brought into [0, n), for tiling.
func wrap(v, n float64) float64 {
	v -= n * float64(int(v/n))
	if v < 0 {
		v += n
	}
	return v
}

// Shrink is img made no bigger than side pixels each way, keeping its
// shape (nearest pixels: it is to be blurred); img itself if it fits.
func Shrink(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side || w == 0 || h == 0 {
		return img
	}
	k := float64(max(w, h)) / float64(side)
	nw, nh := max(int(float64(w)/k), 1), max(int(float64(h)/k), 1)
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			out.Set(x, y, img.At(b.Min.X+int(float64(x)*k), b.Min.Y+int(float64(y)*k)))
		}
	}
	return out
}
