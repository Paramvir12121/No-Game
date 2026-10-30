package ui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// waitButton is a button that something builds up to, like Flow's long
// break: the part done is lit with the accent, as the app's progress bars
// are, and the inactive look covers the part still to go, shrinking like a
// bar as the progress grows. Once full it can be used.
type waitButton struct {
	widget.BaseWidget
	btn      *widget.Button    // the button itself
	glow     *canvas.Rectangle // the accent, over the part done
	lit      *cutBox           // shows the glow up to the progress
	shade    *widget.Button    // a disabled copy of the button: the inactive look
	cut      *cutBox           // shows the shade from the progress on
	block    *waitBlock        // over it all while it can't be used
	progress float32           // 0..1
	ready    bool
}

func newWaitButton(tips *tipLayer, text string, icon fyne.Resource, tapped func()) *waitButton {
	b := &waitButton{btn: widget.NewButtonWithIcon(text, icon, tapped), shade: widget.NewButtonWithIcon(text, icon, nil),
		glow: canvas.NewRectangle(nil)}
	b.shade.Disable()
	b.glow.FillColor = accentA(0x5c)
	b.lit, b.cut = &cutBox{content: b.glow}, &cutBox{content: b.shade}
	b.lit.ExtendBaseWidget(b.lit)
	b.cut.ExtendBaseWidget(b.cut)
	b.block = &waitBlock{tips: tips}
	b.block.ExtendBaseWidget(b.block)
	b.ExtendBaseWidget(b)
	return b
}

// set shows how near the button is to being usable (0..1), whether it is,
// and, while it isn't, what its tooltip says.
func (b *waitButton) set(progress float64, ready bool, tip string) {
	p := float32(min(max(progress, 0), 1))
	if ready {
		p = 1
	}
	b.block.tip = tip
	if ready == b.ready && p == b.progress {
		return
	}
	b.ready, b.progress = ready, p
	if ready {
		b.cut.Hide()
		b.block.Hide()
		b.block.tips.hide(b.block)
	} else {
		b.cut.Show()
		b.block.Show()
	}
	b.Refresh()
}

// Disabled reports whether the button can't be used yet.
func (b *waitButton) Disabled() bool { return !b.ready }

func (b *waitButton) CreateRenderer() fyne.WidgetRenderer { return waitButtonRenderer{b} }

type waitButtonRenderer struct{ b *waitButton }

// Layout puts the glow and the shade where they lie over the button, the
// glow seen up to the progress and the shade from there on (the edge on a
// whole pixel, so it doesn't blur).
func (r waitButtonRenderer) Layout(s fyne.Size) {
	b := r.b
	b.btn.Move(fyne.NewPos(0, 0))
	b.btn.Resize(s)
	x := s.Width * b.progress
	if c := fyne.CurrentApp().Driver().CanvasForObject(b); c != nil && c.Scale() > 0 && b.progress < 1 {
		x = min(float32(math.Round(float64(x*c.Scale())))/c.Scale(), s.Width)
	}
	b.lit.Move(fyne.NewPos(0, 0))
	b.lit.Resize(fyne.NewSize(x, s.Height))
	b.glow.Move(fyne.NewPos(0, 0))
	b.glow.Resize(s)
	b.cut.Move(fyne.NewPos(x, 0))
	b.cut.Resize(fyne.NewSize(s.Width-x, s.Height))
	b.shade.Move(fyne.NewPos(-x, 0))
	b.shade.Resize(s)
	b.block.Move(fyne.NewPos(0, 0))
	b.block.Resize(s)
}

func (r waitButtonRenderer) MinSize() fyne.Size { return r.b.btn.MinSize() }

func (r waitButtonRenderer) Refresh() {
	b := r.b
	b.glow.FillColor = accentA(0x5c)
	b.glow.CornerRadius = b.btn.Theme().Size(theme.SizeNameButtonRadius)
	r.Layout(b.Size())
	b.btn.Refresh()
	b.shade.Refresh()
	b.glow.Refresh()
	canvas.Refresh(b.cut)
}

func (r waitButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.btn, r.b.lit, r.b.cut, r.b.block}
}

func (r waitButtonRenderer) Destroy() {}

// cutBox shows the part of its content that lies inside it, its parent
// placing both. (Fyne's painters clip to a widget whose renderer has
// IsClip.)
type cutBox struct {
	widget.BaseWidget
	content fyne.CanvasObject
}

func (c *cutBox) CreateRenderer() fyne.WidgetRenderer { return cutBoxRenderer{c} }

type cutBoxRenderer struct{ c *cutBox }

func (cutBoxRenderer) Layout(fyne.Size)               {}
func (cutBoxRenderer) MinSize() fyne.Size             { return fyne.Size{} }
func (r cutBoxRenderer) Refresh()                     { r.c.content.Refresh() }
func (r cutBoxRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.c.content} }
func (cutBoxRenderer) Destroy()                       {}
func (cutBoxRenderer) IsClip()                        {}

// waitBlock takes the taps and hovering of a waitButton that can't be used
// yet, and says when it can be.
type waitBlock struct {
	widget.BaseWidget
	tips *tipLayer
	tip  string
}

func (b *waitBlock) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (b *waitBlock) Tapped(*fyne.PointEvent)        {}
func (b *waitBlock) MouseIn(*desktop.MouseEvent)    { b.tips.showFor(b, b.tip) }
func (b *waitBlock) MouseMoved(*desktop.MouseEvent) {}
func (b *waitBlock) MouseOut()                      { b.tips.hide(b) }
