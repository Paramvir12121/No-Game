package ui

import (
	"errors"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/colors"
)

// accentPicker is the Custom… colour picker, in the app's own dialog: the
// colour before and after (with button text on each), bars for hue,
// saturation and lightness, and the colour code.
type accentPicker struct {
	hsl             colors.HSL // kept as such: a grey keeps the hue it had
	hue, sat, light *hslBar
	code            *keyEntry
	newFill         *canvas.Rectangle
	newText         *canvas.Text
	typing          bool // the code is being typed: don't rewrite it
	m               *modal
}

// showAccentPicker opens the picker on the colour now; done gets the code
// of the colour chosen.
func showAccentPicker(w fyne.Window, now color.NRGBA, done func(code string)) *accentPicker {
	p := &accentPicker{hsl: colors.ToHSL(now)}
	p.hue = newHSLBar(func(f float64) color.Color { return colors.HSL{H: f * 360, S: 1, L: 0.5}.NRGBA(0xff) },
		func(f float64) { p.hsl.H = f * 360; p.changed() })
	p.sat = newHSLBar(func(f float64) color.Color { return colors.HSL{H: p.hsl.H, S: f, L: p.hsl.L}.NRGBA(0xff) },
		func(f float64) { p.hsl.S = f; p.changed() })
	p.light = newHSLBar(func(f float64) color.Color { return colors.HSL{H: p.hsl.H, S: p.hsl.S, L: f}.NRGBA(0xff) },
		func(f float64) { p.hsl.L = f; p.changed() })
	p.hue.name, p.sat.name, p.light.name = "Hue", "Saturation", "Lightness"
	p.code = newEntry()
	p.code.Validator = func(s string) error {
		if _, ok := colors.Parse(s); !ok {
			return errors.New("a colour code is like #0e7c7b")
		}
		return nil
	}
	p.code.OnChanged = func(s string) {
		c, ok := colors.Parse(s)
		if !ok {
			return
		}
		h := colors.ToHSL(c)
		if h.S == 0 {
			h.H = p.hsl.H
		}
		p.hsl = h
		p.typing = true
		p.changed()
		p.typing = false
	}

	nowTile, _, _ := colorTile("Now", now)
	newTile, fill, text := colorTile("New", now)
	p.newFill, p.newText = fill, text
	codeBox := container.NewHBox(container.NewGridWrap(fyne.NewSize(120, 36), p.code))
	content := container.NewVBox(
		container.NewGridWithColumns(2,
			container.New(layout.NewCustomPaddedLayout(0, 4, 0, 5), nowTile),
			container.New(layout.NewCustomPaddedLayout(0, 4, 5, 0), newTile)),
		widget.NewForm(
			widget.NewFormItem("Hue", p.hue),
			widget.NewFormItem("Saturation", p.sat),
			widget.NewFormItem("Lightness", p.light),
			widget.NewFormItem("Code", codeBox)))
	p.m = newModal("Accent colour", "Use colour", "Cancel", content, func(ok bool) {
		if ok {
			done(colors.Hex(p.color()))
		}
	}, w)
	p.m.check = func() error { return p.code.Validate() }
	p.changed()
	p.m.Show()
	return p
}

func (p *accentPicker) color() color.NRGBA { return p.hsl.NRGBA(0xff) }

// changed shows the colour now picked everywhere in the dialog.
func (p *accentPicker) changed() {
	c := p.color()
	p.hue.set(p.hsl.H / 360)
	p.sat.set(p.hsl.S)
	p.light.set(p.hsl.L)
	p.newFill.FillColor = c
	p.newFill.Refresh()
	p.newText.Color = colors.On(c)
	p.newText.Refresh()
	if !p.typing {
		p.code.SetText(colors.Hex(c))
	}
}

// colorTile is a rounded tile of c labelled in the text colour that
// buttons of c would have.
func colorTile(label string, c color.NRGBA) (fyne.CanvasObject, *canvas.Rectangle, *canvas.Text) {
	fill := canvas.NewRectangle(c)
	fill.CornerRadius = 10
	fill.StrokeColor, fill.StrokeWidth = panelStroke(), 1
	fill.SetMinSize(fyne.NewSize(150, 52))
	text := canvas.NewText(label, colors.On(c))
	text.TextStyle.Bold = true
	text.Alignment = fyne.TextAlignCenter
	return container.NewStack(fill, container.NewCenter(text)), fill, text
}

// hslBar is a bar of the colours one of hue, saturation or lightness runs
// through (the others as picked), with a knob to drag or a place to click.
type hslBar struct {
	widget.BaseWidget
	keyFocus
	value     float64                     // 0 to 1
	at        func(f float64) color.Color // the bar's colour at f
	onChanged func(float64)
	name      string // "Hue", for screen readers
}

const (
	hslKnobD = 20
	hslBarH  = 12
)

func newHSLBar(at func(float64) color.Color, onChanged func(float64)) *hslBar {
	b := &hslBar{at: at, onChanged: onChanged}
	b.ExtendBaseWidget(b)
	return b
}

// set moves the knob, and redraws the bar (its colours follow the others).
func (b *hslBar) set(v float64) {
	b.value = min(max(v, 0), 1)
	b.Refresh()
}

func (b *hslBar) Tapped(e *fyne.PointEvent) { b.pick(e.Position.X) }
func (b *hslBar) Dragged(e *fyne.DragEvent) { b.pick(e.Position.X) }
func (b *hslBar) DragEnd()                  {}
func (b *hslBar) Cursor() desktop.Cursor    { return desktop.PointerCursor }

func (b *hslBar) pick(x float32) {
	w := b.Size().Width - hslKnobD
	if w <= 0 {
		return
	}
	b.set(float64((x - hslKnobD/2) / w))
	b.onChanged(b.value)
}

func (b *hslBar) CreateRenderer() fyne.WidgetRenderer {
	b.focusable(b, func() string { return b.name }, nil)
	b.keys = b.arrowKeys
	b.role = fyne.AccessibleRoleText
	return focusRinged(&b.keyFocus, b.drawn(), 6)
}

func (b *hslBar) drawn() fyne.WidgetRenderer {
	r := &hslBarRenderer{b: b,
		bar: canvas.NewRasterWithPixels(func(x, _, w, _ int) color.Color {
			return b.at(float64(x) / float64(max(w-1, 1)))
		}),
		edge: canvas.NewRectangle(color.Transparent),
		knob: canvas.NewCircle(color.Transparent),
		ring: canvas.NewCircle(color.Transparent),
	}
	r.edge.CornerRadius = 3
	r.edge.StrokeWidth = 1
	r.knob.StrokeColor, r.knob.StrokeWidth = color.White, 3
	r.ring.StrokeColor, r.ring.StrokeWidth = color.NRGBA{A: 0x66}, 1 // shows the white edge on pale colours
	r.Refresh()
	return r
}

type hslBarRenderer struct {
	b          *hslBar
	bar        *canvas.Raster
	edge       *canvas.Rectangle
	knob, ring *canvas.Circle
}

func (r *hslBarRenderer) Layout(size fyne.Size) {
	y := (size.Height - hslBarH) / 2
	for _, o := range []fyne.CanvasObject{r.bar, r.edge} {
		o.Move(fyne.NewPos(hslKnobD/2, y))
		o.Resize(fyne.NewSize(size.Width-hslKnobD, hslBarH))
	}
	x := float32(r.b.value) * (size.Width - hslKnobD)
	ky := (size.Height - hslKnobD) / 2
	r.ring.Move(fyne.NewPos(x-1, ky-1))
	r.ring.Resize(fyne.NewSize(hslKnobD+2, hslKnobD+2))
	r.knob.Move(fyne.NewPos(x, ky))
	r.knob.Resize(fyne.NewSize(hslKnobD, hslKnobD))
}

func (r *hslBarRenderer) MinSize() fyne.Size { return fyne.NewSize(260, hslKnobD+6) }

func (r *hslBarRenderer) Refresh() {
	r.edge.StrokeColor = panelStroke()
	r.knob.FillColor = r.b.at(r.b.value)
	r.Layout(r.b.Size())
	r.bar.Refresh()
	r.edge.Refresh()
	r.knob.Refresh()
	r.ring.Refresh()
}

func (r *hslBarRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bar, r.edge, r.ring, r.knob}
}
func (r *hslBarRenderer) Destroy() {}

// arrowKeys moves the knob: Left and Right a little, Page Up and Down,
// Home and End further.
func (b *hslBar) arrowKeys(e *fyne.KeyEvent) bool {
	step := map[fyne.KeyName]float64{fyne.KeyLeft: -0.01, fyne.KeyRight: 0.01, fyne.KeyDown: -0.01, fyne.KeyUp: 0.01,
		fyne.KeyPageDown: -0.1, fyne.KeyPageUp: 0.1, fyne.KeyHome: -1, fyne.KeyEnd: 1}[e.Name]
	if step == 0 {
		return false
	}
	b.set(b.value + step)
	b.onChanged(b.value)
	return true
}
