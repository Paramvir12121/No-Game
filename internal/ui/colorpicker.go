package ui

import (
	"cmp"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// colorRow is how many swatches the palette shows per row (two rows).
const colorRow = 10

// colorPicker shows the colour chosen as one swatch; tapping it (or
// Change) opens the palette, two rows of round swatches, the chosen one
// ringed. A colour that isn't in the palette (an older choice) is kept
// until another is picked.
type colorPicker struct {
	obj       fyne.CanvasObject
	Selected  string
	OnChanged func(string)
	swatches  []*colorSwatch // the palette's
	current   *colorSwatch   // the colour chosen
	palette   fyne.CanvasObject
	pop       *widget.PopUp // the palette, while it shows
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
	p.palette = glassPad(grid, 6, 6, 6, 6)
	p.current = &colorSwatch{fill: color.Transparent, onTap: p.open}
	p.current.ExtendBaseWidget(p.current)
	change := newButton("Change…", p.open)
	change.Importance = widget.LowImportance
	p.obj = container.NewHBox(p.current, change)
	return p
}

// open shows the palette under the colour chosen.
func (p *colorPicker) open() {
	c := fyne.CurrentApp().Driver().CanvasForObject(p.obj)
	if c == nil {
		return
	}
	p.pop = widget.NewPopUp(p.palette, c)
	p.pop.ShowAtRelativePosition(fyne.NewPos(0, p.current.Size().Height), p.current)
}

// SetSelected shows hex as chosen without calling OnChanged.
func (p *colorPicker) SetSelected(hex string) {
	p.Selected = hex
	for _, s := range p.swatches {
		s.setChosen(strings.EqualFold(s.hex, hex))
	}
	p.current.hex, p.current.fill = hex, parseHex(hex)
	p.current.Refresh()
}

// pick chooses hex, as tapped in the palette, and closes it.
func (p *colorPicker) pick(hex string) {
	p.SetSelected(hex)
	if p.pop != nil {
		p.pop.Hide()
		p.pop = nil
	}
	if p.OnChanged != nil {
		p.OnChanged(hex)
	}
}

const swatchD = 22

type colorSwatch struct {
	widget.BaseWidget
	keyFocus
	hex     string
	name    string // for screen readers, if not the hex code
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
	s.focusable(s, func() string { return cmp.Or(s.name, s.hex, "Choose a colour") }, func() { s.Tapped(nil) })
	return focusRinged(&s.keyFocus, s.drawn(), ringCircle)
}

func (s *colorSwatch) drawn() fyne.WidgetRenderer {
	ring := canvas.NewCircle(color.Transparent)
	ring.StrokeWidth = 2
	dot := canvas.NewCircle(s.fill)
	dot.StrokeColor, dot.StrokeWidth = cMuted(), 0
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
	r.dot.FillColor = r.s.fill
	if r.s.hex == "" { // no colour yet: an outline
		r.dot.StrokeWidth = 1
	} else {
		r.dot.StrokeWidth = 0
	}
	r.Layout(r.s.Size())
	r.ring.Refresh()
	r.dot.Refresh()
}

func (r *swatchRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.ring, r.dot} }
func (r *swatchRenderer) Destroy()                     {}
