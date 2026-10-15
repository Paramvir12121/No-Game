package ui

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// colorRow is how many swatches the picker shows per row (two rows).
const colorRow = 10

// colorPicker picks a colour from two rows of round swatches; the chosen
// one has a ring. A colour that isn't in the palette (an older choice) is
// kept until another is picked.
type colorPicker struct {
	obj       fyne.CanvasObject
	Selected  string
	OnChanged func(string)
	swatches  []*colorSwatch
}

func newColorPicker(onChanged func(string)) *colorPicker {
	p := &colorPicker{OnChanged: onChanged}
	grid := container.New(layout.NewGridLayoutWithColumns(colorRow))
	for _, c := range userColors {
		c := c
		s := &colorSwatch{hex: c, fill: parseHex(c), onTap: func() { p.pick(c) }}
		s.ExtendBaseWidget(s)
		p.swatches = append(p.swatches, s)
		grid.Add(s)
	}
	p.obj = container.NewHBox(grid)
	return p
}

// SetSelected shows hex as chosen without calling OnChanged.
func (p *colorPicker) SetSelected(hex string) {
	p.Selected = hex
	for _, s := range p.swatches {
		s.setChosen(strings.EqualFold(s.hex, hex))
	}
}

func (p *colorPicker) pick(hex string) {
	p.SetSelected(hex)
	if p.OnChanged != nil {
		p.OnChanged(hex)
	}
}

const swatchD = 22

type colorSwatch struct {
	widget.BaseWidget
	hex     string
	fill    color.Color
	chosen  bool
	hovered bool
	onTap   func()
}

func (s *colorSwatch) setChosen(on bool) {
	if s.chosen != on {
		s.chosen = on
		s.Refresh()
	}
}

func (s *colorSwatch) Tapped(*fyne.PointEvent) { s.onTap() }
func (s *colorSwatch) Cursor() desktop.Cursor  { return desktop.PointerCursor }
func (s *colorSwatch) MouseIn(*desktop.MouseEvent) {
	s.hovered = true
	s.Refresh()
}
func (s *colorSwatch) MouseMoved(*desktop.MouseEvent) {}
func (s *colorSwatch) MouseOut() {
	s.hovered = false
	s.Refresh()
}

func (s *colorSwatch) CreateRenderer() fyne.WidgetRenderer {
	ring := canvas.NewCircle(color.Transparent)
	ring.StrokeWidth = 2
	dot := canvas.NewCircle(s.fill)
	r := &swatchRenderer{s: s, ring: ring, dot: dot}
	r.Refresh()
	return r
}

type swatchRenderer struct {
	s         *colorSwatch
	ring, dot *canvas.Circle
}

func (r *swatchRenderer) Layout(size fyne.Size) {
	d := float32(swatchD)
	x, y := (size.Width-d)/2, (size.Height-d)/2
	r.ring.Move(fyne.NewPos(x-3, y-3))
	r.ring.Resize(fyne.NewSize(d+6, d+6))
	inset := float32(0)
	if r.s.chosen {
		inset = 2
	}
	r.dot.Move(fyne.NewPos(x+inset, y+inset))
	r.dot.Resize(fyne.NewSize(d-2*inset, d-2*inset))
}

func (r *swatchRenderer) MinSize() fyne.Size { return fyne.NewSize(swatchD+10, swatchD+10) }

func (r *swatchRenderer) Refresh() {
	switch {
	case r.s.chosen:
		r.ring.StrokeColor = cInk()
	case r.s.hovered:
		r.ring.StrokeColor = cMuted()
	default:
		r.ring.StrokeColor = color.Transparent
	}
	r.Layout(r.s.Size())
	r.ring.Refresh()
	r.dot.Refresh()
}

func (r *swatchRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.ring, r.dot} }
func (r *swatchRenderer) Destroy()                     {}
