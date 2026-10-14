package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// Hand cursors for dragging tasks: an open hand over something you can
// pick up and a closed hand while holding it. Fyne has no built-in grab
// cursor, so they are drawn here: each shape is drawn once in black, a
// little wider, and again in white on top, which leaves a clean outline
// like the system cursors.

// imageCursor is a custom cursor. Use one value per cursor: Fyne compares
// cursors on every pointer move and only rebuilds when it changes.
type imageCursor struct {
	img    image.Image
	hx, hy int
}

func (c *imageCursor) Image() (image.Image, int, int) { return c.img, c.hx, c.hy }

const cursorSize = 32

// hand describes a hand: fingers as round-ended strokes (x, top) down to
// the palm, a thumb from (tx1, ty1) to (tx2, ty2) and the palm rectangle.
type hand struct {
	fingers            [][2]float64
	fingerBottom       float64
	tx1, ty1, tx2, ty2 float64
	px, py, pw, ph     float64
}

func (h hand) svg() string {
	const fw, outline = 3.2, 1.3
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" width="32" height="32">`)
	for pass, col := range []string{"#000000", "#ffffff"} {
		w := fw
		if pass == 0 {
			w = fw + 2*outline
		}
		line := func(x1, y1, x2, y2 float64) {
			fmt.Fprintf(&b, `<path d="M%.2f %.2fL%.2f %.2f" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="round"/>`, x1, y1, x2, y2, col, w)
		}
		for _, f := range h.fingers {
			line(f[0], f[1], f[0], h.fingerBottom)
		}
		line(h.tx1, h.ty1, h.tx2, h.ty2)
		stroke := ""
		if pass == 0 {
			stroke = fmt.Sprintf(` stroke="%s" stroke-width="%.2f"`, col, 2*outline)
		}
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="4.5" ry="4.5" fill="%s"%s/>`, h.px, h.py, h.pw, h.ph, col, stroke)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func rasterSVG(svg string) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, cursorSize, cursorSize))
	icon, err := oksvg.ReadIconStream(bytes.NewReader([]byte(svg)))
	if err != nil {
		return img
	}
	icon.SetTarget(0, 0, cursorSize, cursorSize)
	icon.Draw(rasterx.NewDasher(cursorSize, cursorSize, rasterx.NewScannerGV(cursorSize, cursorSize, img, img.Bounds())), 1)
	return img
}

var (
	openHand = hand{
		fingers:      [][2]float64{{11, 7.5}, {15, 5.5}, {19, 6.5}, {22.8, 9.5}},
		fingerBottom: 17,
		tx1:          11.5, ty1: 21, tx2: 6.2, ty2: 14.8,
		px: 9.2, py: 14, pw: 15.4, ph: 13.5,
	}
	closedHand = hand{
		fingers:      [][2]float64{{11, 12.5}, {15, 11.8}, {19, 12.2}, {22.8, 13.5}},
		fingerBottom: 16.5,
		tx1:          11.5, ty1: 21.5, tx2: 8.6, ty2: 17.6,
		px: 9.2, py: 13.5, pw: 15.4, ph: 13,
	}

	// grabCursor shows something can be picked up; grabbingCursor that it
	// is being held.
	grabCursor     desktop.Cursor = &imageCursor{img: rasterSVG(openHand.svg()), hx: 15, hy: 15}
	grabbingCursor desktop.Cursor = &imageCursor{img: rasterSVG(closedHand.svg()), hx: 15, hy: 15}

	// heldCursor is the closed hand while something is being dragged, nil
	// otherwise.
	heldCursor desktop.Cursor

	// shield is the UI's cursor shield (nil before the UI exists).
	shield *cursorShield
)

// holdStart and holdEnd bracket a drag: the pointer is a closed hand
// everywhere in the window until the drop.
func holdStart() {
	heldCursor = grabbingCursor
	if shield != nil {
		shield.Show()
	}
}

func holdEnd() {
	heldCursor = nil
	if shield != nil {
		shield.Hide()
	}
}

// cursorShield covers the whole window while something is held. Fyne takes
// the cursor from the topmost object under the pointer, so without it a
// button passed over mid-drag would show its own pointer. It handles no
// events: taps, hovers and the drag itself go to the objects below.
type cursorShield struct{ widget.BaseWidget }

func newCursorShield() *cursorShield {
	c := &cursorShield{}
	c.ExtendBaseWidget(c)
	c.Hide()
	return c
}

func (c *cursorShield) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (c *cursorShield) Cursor() desktop.Cursor {
	if heldCursor != nil {
		return heldCursor
	}
	return desktop.DefaultCursor
}
