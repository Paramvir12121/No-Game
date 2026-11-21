package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// The app's own controls (the rail and dock, the music and sound
// buttons, the steppers, the tabs, swatches and thumbnails) are drawn by
// the app, not Fyne. keyFocus gives one what Fyne's own button has: Tab
// reaches it, Space or Enter presses it, a ring in the accent shows it
// has the keyboard, and a screen reader is told its name and role.
//
// A click doesn't give it the keyboard (as with Fyne's button), so the
// ring shows only when Tab brought it there.

// keyFocus is embedded in a control; set it up with focusable.
type keyFocus struct {
	self     fyne.Widget
	activate func()                    // Space or Enter (nil: none)
	keys     func(*fyne.KeyEvent) bool // other keys it takes, as arrows: true if taken
	nameOf   func() string             // what a screen reader says
	role     fyne.AccessibleRole
	focused  bool
}

// focusable sets k up for the control self, pressed by activate and
// named by name.
func (k *keyFocus) focusable(self fyne.Widget, name func() string, activate func()) {
	k.self, k.nameOf, k.activate, k.role = self, name, activate, fyne.AccessibleRoleButton
}

func (k *keyFocus) FocusGained() { k.focused = true; k.self.Refresh() }
func (k *keyFocus) FocusLost()   { k.focused = false; k.self.Refresh() }

// TypedRune presses it on Space. Other characters go to the window, as
// when nothing has the keyboard.
func (k *keyFocus) TypedRune(r rune) {
	if r == ' ' && k.activate != nil {
		k.activate()
		return
	}
	if c := k.canvas(); c != nil && c.OnTypedRune() != nil {
		c.OnTypedRune()(r)
	}
}

// TypedKey presses it on Enter and gives it the keys it takes; others
// (Esc, F1…) go to the window, so they work as ever.
func (k *keyFocus) TypedKey(e *fyne.KeyEvent) {
	switch {
	case (e.Name == fyne.KeyReturn || e.Name == fyne.KeyEnter) && k.activate != nil:
		k.activate()
		return
	case e.Name == fyne.KeySpace && k.activate != nil:
		return // the rune presses it
	case k.keys != nil && k.keys(e):
		return
	}
	if c := k.canvas(); c != nil && c.OnTypedKey() != nil {
		c.OnTypedKey()(e)
	}
}

func (k *keyFocus) canvas() fyne.Canvas {
	if k.self == nil || fyne.CurrentApp() == nil {
		return nil
	}
	return fyne.CurrentApp().Driver().CanvasForObject(k.self)
}

func (k *keyFocus) AccessibilityLabel() string {
	if k.nameOf == nil {
		return ""
	}
	return k.nameOf()
}

func (k *keyFocus) AccessibilityRole() fyne.AccessibleRole {
	if k.role == "" {
		return fyne.AccessibleRoleButton
	}
	return k.role
}

// focusRinged draws the ring over r's control while k has the keyboard,
// round at radius (half the height or more: a pill or a circle).
func focusRinged(k *keyFocus, r fyne.WidgetRenderer, radius float32) fyne.WidgetRenderer {
	ring := canvas.NewRectangle(nil)
	ring.StrokeWidth, ring.CornerRadius = 2, radius
	ring.Hide()
	return &ringRenderer{WidgetRenderer: r, k: k, ring: ring}
}

type ringRenderer struct {
	fyne.WidgetRenderer
	k    *keyFocus
	ring *canvas.Rectangle
}

func (r *ringRenderer) Layout(size fyne.Size) {
	r.WidgetRenderer.Layout(size)
	r.ring.Move(fyne.NewPos(0, 0))
	r.ring.Resize(size)
}

func (r *ringRenderer) Objects() []fyne.CanvasObject {
	objs := r.WidgetRenderer.Objects()
	return append(objs[:len(objs):len(objs)], r.ring)
}

func (r *ringRenderer) Refresh() {
	r.WidgetRenderer.Refresh()
	r.ring.StrokeColor = accent()
	r.ring.Hidden = !r.k.focused
	r.ring.Refresh()
}

// namedButton is an icon-only button with a name for screen readers
// (Fyne's says the icon's file name).
type namedButton struct {
	widget.Button
	name string
}

func newIconButton(name string, icon fyne.Resource, tapped func()) *namedButton {
	b := &namedButton{name: name}
	b.Icon, b.OnTapped = icon, tapped
	b.ExtendBaseWidget(b)
	return b
}

// AccessibilityLabel is its name, and its text if it shows one (the Home
// note picker shows the note's).
func (b *namedButton) AccessibilityLabel() string {
	if b.Text != "" {
		return b.name + ": " + b.Text
	}
	return b.name
}
