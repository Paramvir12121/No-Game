package ui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// saveButton is a Save button that turns orange while there are changes to
// save, with a ring that pulses out from it a few times to catch the eye,
// and goes back to normal once they are saved.
type saveButton struct {
	*widget.Button
	obj    fyne.CanvasObject
	ring   *canvas.Rectangle
	layout *ringLayout
	anim   *fyne.Animation
	dirty  bool
}

// savePulse is one pulse of the ring; it runs three times.
const savePulse = 650 * time.Millisecond

func newSaveButton(text string, onTap func()) *saveButton {
	b := &saveButton{Button: widget.NewButtonWithIcon(text, theme.DocumentSaveIcon(), onTap)}
	b.Importance = widget.HighImportance
	b.ring = canvas.NewRectangle(color.Transparent)
	b.ring.StrokeWidth = 3
	b.ring.CornerRadius = theme.InputRadiusSize() + 4
	b.layout = &ringLayout{}
	b.obj = container.New(b.layout, b.ring, b.Button)
	b.anim = fyne.NewAnimation(savePulse, func(f float32) {
		b.layout.grow = 1 + 10*f
		b.ring.StrokeColor = withAlpha(theme.Color(theme.ColorNameWarning), uint8(255*(1-f)))
		b.layout.Layout(b.obj.(*fyne.Container).Objects, b.obj.Size())
		b.ring.Refresh()
	})
	b.anim.RepeatCount = 2
	b.anim.Curve = fyne.AnimationEaseOut
	return b
}

// setDirty shows whether there are unsaved changes. Turning orange plays
// the pulse; saving (or undoing the changes) puts the button back.
func (b *saveButton) setDirty(on bool) {
	if on == b.dirty {
		return
	}
	b.dirty = on
	if on {
		b.Importance = widget.WarningImportance
		b.Refresh()
		b.anim.Start()
		return
	}
	b.anim.Stop()
	b.ring.StrokeColor = color.Transparent
	b.ring.Refresh()
	b.Importance = widget.HighImportance
	b.Refresh()
}

// ringLayout sizes the button to the space and the ring grow pixels
// around it.
type ringLayout struct{ grow float32 }

func (l *ringLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	ring, btn := objs[0], objs[1]
	btn.Move(fyne.NewPos(0, 0))
	btn.Resize(size)
	ring.Move(fyne.NewPos(-l.grow, -l.grow))
	ring.Resize(fyne.NewSize(size.Width+2*l.grow, size.Height+2*l.grow))
}

func (l *ringLayout) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[1].MinSize() }
