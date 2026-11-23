package ui

import (
	"sync"
	"weak"

	"fyne.io/fyne/v2/canvas"
)

// Corner roundness (Settings → Appearance → Corners) scales every rounded
// corner No-Game draws: its own shapes and the theme's (buttons, fields,
// selections). At 0 % all corners are square; at 100 % they are as
// designed; above, rounder. Circles stay circles.
//
// A shape rounded once, when built, is made with rounded (roundedImage,
// roundedBlur): it remembers the shape's designed radius, so a new
// roundness can be applied to it in place (setCorners). A shape rounded as
// it is laid out takes roundness(r) each time.

var rounding = struct {
	sync.Mutex
	scale  float32
	shapes []roundShape
	live   int // shapes after the last pruning
}{scale: 1}

// roundShape is a shape rounded when built, held weakly: one no longer
// used is forgotten.
type roundShape interface {
	apply(scale float32) bool // false: the shape is gone
}

type roundOf[T any] struct {
	p      weak.Pointer[T]
	r      float32
	radius func(*T) *float32
}

func (s roundOf[T]) apply(scale float32) bool {
	v := s.p.Value()
	if v == nil {
		return false
	}
	*s.radius(v) = s.r * scale
	return true
}

// roundness is the radius r is designed at, at the chosen roundness.
func roundness(r float32) float32 {
	rounding.Lock()
	defer rounding.Unlock()
	return r * rounding.scale
}

func keepRound[T any](obj *T, r float32, radius func(*T) *float32) {
	rounding.Lock()
	defer rounding.Unlock()
	*radius(obj) = r * rounding.scale
	rounding.shapes = append(rounding.shapes, roundOf[T]{weak.Make(obj), r, radius})
	if len(rounding.shapes) > 2*rounding.live+256 { // shapes built and dropped: forget the gone
		pruneShapes(rounding.scale)
	}
}

// rounded rounds rect's corners at r as designed, at the chosen roundness,
// and keeps them so as the roundness changes.
func rounded(rect *canvas.Rectangle, r float32) {
	keepRound(rect, r, func(x *canvas.Rectangle) *float32 { return &x.CornerRadius })
}

// roundedImage is rounded for an image.
func roundedImage(img *canvas.Image, r float32) {
	keepRound(img, r, func(x *canvas.Image) *float32 { return &x.CornerRadius })
}

// roundedBlur is rounded for a blur.
func roundedBlur(b *canvas.Blur, r float32) {
	keepRound(b, r, func(x *canvas.Blur) *float32 { return &x.CornerRadius })
}

// pruneShapes sets the shapes still in use at scale and forgets the rest.
// The lock is held.
func pruneShapes(scale float32) {
	kept := rounding.shapes[:0]
	for _, s := range rounding.shapes {
		if s.apply(scale) {
			kept = append(kept, s)
		}
	}
	clear(rounding.shapes[len(kept):])
	rounding.shapes = kept
	rounding.live = len(kept)
}

// setCorners sets the roundness to pct % and applies it to the shapes
// built already (the caller redraws them: a new theme does). It reports
// whether it changed.
func setCorners(pct int) bool {
	s := float32(pct) / 100
	rounding.Lock()
	defer rounding.Unlock()
	if s == rounding.scale {
		return false
	}
	rounding.scale = s
	pruneShapes(s)
	return true
}

// applyCorners shows the corners at pct %: the shapes built already take
// it, and a new theme redraws everything (fields and buttons with it).
func (u *UI) applyCorners(pct int) {
	if setCorners(pct) {
		u.a.Settings().SetTheme(appTheme{})
	}
}
