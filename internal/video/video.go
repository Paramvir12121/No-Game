// Package video decodes a background video into frames: GIF in Go on any
// system, other videos (MP4, MOV, WMV, WebM) with Windows Media Foundation.
// There is no sound: a background is pictures only.
package video

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Exts are the video types a background can be.
var Exts = []string{".mp4", ".m4v", ".mov", ".wmv", ".webm", ".gif"}

// ErrUnsupported: this kind of video can't be played on this system.
var ErrUnsupported = errors.New("this kind of video can't be played here")

// IsVideo reports whether a file name has a video type.
func IsVideo(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range Exts {
		if e == ext {
			return true
		}
	}
	return false
}

// Decoder gives a video's frames in order. It isn't safe for concurrent
// use.
type Decoder interface {
	// Next decodes the next frame and returns it with the time it is
	// shown at, from the start. It decodes into dst when dst has the
	// frame's size, otherwise into a new image, or gives out a frame of
	// its own (a GIF's kept frames): a frame given out is only to be
	// read. After the last frame it returns io.EOF.
	Next(dst *image.RGBA) (*image.RGBA, time.Duration, error)
	// Rewind goes back to the first frame.
	Rewind() error
	// Duration is the video's length (0 if unknown).
	Duration() time.Duration
	Close() error
}

// Options are how a video is opened.
type Options struct {
	// Frames are scaled down (never up), keeping their shape, to fit
	// within MaxW×MaxH (0: no limit).
	MaxW, MaxH int
	// MinGap skips a frame less than this after the last one given, before
	// it is converted for the screen: a frame-rate cap that saves the work
	// on frames that wouldn't be shown (0: every frame). GIFs ignore it:
	// their frames cost little.
	MinGap time.Duration
	// Hardware decodes on the graphics card where Windows can, which takes
	// far less of the processor (and power) for a big video; anything that
	// doesn't work there is decoded on the processor instead.
	Hardware bool
}

// Open opens a video whose frames are scaled down (never up), keeping
// their shape, to fit within maxW×maxH, decoded on the processor.
func Open(path string, maxW, maxH int) (Decoder, error) {
	return OpenWith(path, Options{MaxW: maxW, MaxH: maxH})
}

// OpenWith opens a video as o says.
func OpenWith(path string, o Options) (Decoder, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".gif":
		return openGIF(path, o.MaxW, o.MaxH)
	case "":
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrUnsupported)
	}
	return openNative(path, o)
}

// Poster is a video's first frame, scaled to fit within maxW×maxH: what
// shows while the video doesn't play.
func Poster(path string, maxW, maxH int) (*image.RGBA, error) {
	d, err := Open(path, maxW, maxH)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	img, _, err := d.Next(nil)
	if err != nil {
		return nil, fmt.Errorf("reading the first frame: %w", err)
	}
	return img, nil
}

// fit is the size a w×h frame is scaled down to so that it fits within
// maxW×maxH, keeping its shape.
func fit(w, h, maxW, maxH int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	scale := 1.0
	if maxW > 0 && w > maxW {
		scale = float64(maxW) / float64(w)
	}
	if maxH > 0 && float64(h)*scale > float64(maxH) {
		scale = float64(maxH) / float64(h)
	}
	return max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
}

// frame returns dst if it is w×h, otherwise a new w×h image.
func frame(dst *image.RGBA, w, h int) *image.RGBA {
	if dst != nil && dst.Rect.Dx() == w && dst.Rect.Dy() == h && dst.Rect.Min == (image.Point{}) {
		return dst
	}
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

// Animated reports whether a GIF has more than one frame (one frame is a
// still image). It reads only as far as the second frame.
func Animated(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	_, _, n, err := gifScan(f, 2)
	return err == nil && n > 1
}
