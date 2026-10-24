package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Tooltips: a short text shown under a button or label a moment after the
// mouse rests on it. They are drawn on a layer over the window that has no
// widgets of its own, so clicks and hovering pass through it.

// tipDelay is how long the mouse rests before a tooltip shows.
const tipDelay = 450 * time.Millisecond

type tipLayer struct {
	obj   *fyne.Container
	bg    *canvas.Rectangle
	txt   *canvas.Text
	owner fyne.CanvasObject // what the tooltip is for, or will be
	at    fyne.Position     // where it goes (window coordinates)
	top   float32           // the top of what it is for: with no room under it, it goes above
	gen   int               // bumps on each show and hide: a late timer does nothing
	after func(time.Duration, func())
}

func newTipLayer() *tipLayer {
	t := &tipLayer{bg: canvas.NewRectangle(nil), txt: canvas.NewText("", nil),
		after: func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	t.bg.CornerRadius = 6
	t.bg.StrokeWidth = 1
	t.txt.TextSize = theme.CaptionTextSize() + 1
	t.obj = container.New(&tipLayout{t}, t.bg, t.txt)
	t.bg.Hide()
	t.txt.Hide()
	return t
}

// showFor shows text under o after tipDelay, unless the mouse leaves first.
func (t *tipLayer) showFor(o fyne.CanvasObject, text string) {
	if text == "" {
		return
	}
	t.owner = o
	t.gen++
	gen := t.gen
	t.after(tipDelay, func() {
		if t.gen != gen || t.owner != o || !o.Visible() {
			return
		}
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
		t.at, t.top = pos.AddXY(0, o.Size().Height+4), pos.Y
		t.txt.Text = text
		t.txt.Color = theme.Color(theme.ColorNameForeground)
		t.bg.FillColor = theme.Color(theme.ColorNameOverlayBackground)
		t.bg.StrokeColor = cBaseline()
		t.bg.Show()
		t.txt.Show()
		t.obj.Refresh()
	})
}

// hide takes away the tooltip for o (shown or to come).
func (t *tipLayer) hide(o fyne.CanvasObject) {
	if t.owner != o {
		return
	}
	t.owner = nil
	t.gen++
	t.bg.Hide()
	t.txt.Hide()
	t.obj.Refresh()
}

// hideAll takes away any tooltip (the page it was on goes).
func (t *tipLayer) hideAll() {
	if t.owner != nil {
		t.hide(t.owner)
	}
}

// tipLayout places the tooltip at its spot, inside the window.
type tipLayout struct{ t *tipLayer }

func (l *tipLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	t := l.t
	ts := t.txt.MinSize()
	const pad = 6
	w, h := ts.Width+2*pad, ts.Height+2*pad
	x, y := t.at.X, t.at.Y
	if x+w > size.Width-4 {
		x = size.Width - 4 - w
	}
	if y+h > size.Height-4 { // no room under it: above
		y = t.top - h - 4
	}
	x, y = max(x, 4), max(y, 4)
	t.bg.Move(fyne.NewPos(x, y))
	t.bg.Resize(fyne.NewSize(w, h))
	t.txt.Move(fyne.NewPos(x+pad, y+pad))
	t.txt.Resize(ts)
}

func (*tipLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// tipButton is a button with a tooltip.
type tipButton struct {
	widget.Button
	tips *tipLayer
	Tip  string
}

func newTipButton(tips *tipLayer, icon fyne.Resource, tip string, tapped func()) *tipButton {
	b := &tipButton{tips: tips, Tip: tip}
	b.Icon, b.OnTapped = icon, tapped
	b.ExtendBaseWidget(b)
	return b
}

func (b *tipButton) MouseIn(e *desktop.MouseEvent) {
	b.Button.MouseIn(e)
	b.tips.showFor(b, b.Tip)
}

func (b *tipButton) MouseOut() {
	b.Button.MouseOut()
	b.tips.hide(b)
}

func (b *tipButton) Tapped(e *fyne.PointEvent) {
	b.tips.hide(b)
	b.Button.Tapped(e)
}

// tipArea shows a tooltip over content that has none of its own (a label).
type tipArea struct {
	widget.BaseWidget
	content fyne.CanvasObject
	tips    *tipLayer
	tip     func() string
}

func newTipArea(tips *tipLayer, content fyne.CanvasObject, tip func() string) *tipArea {
	a := &tipArea{content: content, tips: tips, tip: tip}
	a.ExtendBaseWidget(a)
	return a
}

func (a *tipArea) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(a.content) }
func (a *tipArea) MouseIn(*desktop.MouseEvent)         { a.tips.showFor(a, a.tip()) }
func (a *tipArea) MouseMoved(*desktop.MouseEvent)      {}
func (a *tipArea) MouseOut()                           { a.tips.hide(a) }
