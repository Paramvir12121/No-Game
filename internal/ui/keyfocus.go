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
// when nothing has the keyboard. Space is the control's even when it has
// nothing to press (the tabs, a colour slider): the window would take it
// to start or pause the timer.
func (k *keyFocus) TypedRune(r rune) {
	if r == ' ' {
		if k.activate != nil {
			k.activate()
		}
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
	case e.Name == fyne.KeySpace:
		return // the rune presses it (see TypedRune)
	case k.keys != nil && k.keys(e):
		return
	}
	if c := k.canvas(); c != nil && c.OnTypedKey() != nil {
		c.OnTypedKey()(e)
	}
}

func (k *keyFocus) canvas() fyne.Canvas { return canvasOf(k.self) }

// mainCanvas is the app's window's (set by New): for a control Fyne
// can't find the canvas of (one embedded in another type).
var mainCanvas func() fyne.Canvas

func canvasOf(o fyne.CanvasObject) fyne.Canvas {
	if o != nil && fyne.CurrentApp() != nil {
		if c := fyne.CurrentApp().Driver().CanvasForObject(o); c != nil {
			return c
		}
	}
	if mainCanvas != nil {
		return mainCanvas()
	}
	return nil
}

// passKey gives the window a key the control with the keyboard doesn't
// take, as if nothing had the keyboard.
func passKey(o fyne.CanvasObject, e *fyne.KeyEvent) {
	if c := canvasOf(o); c != nil && c.OnTypedKey() != nil {
		c.OnTypedKey()(e)
	}
}

func passRune(o fyne.CanvasObject, r rune) {
	if c := canvasOf(o); c != nil && c.OnTypedRune() != nil {
		c.OnTypedRune()(r)
	}
}

// kbButton is Fyne's button with the window's keys left working: Fyne's
// takes every key while it has the keyboard and acts on Space only, so
// Esc didn't close a dialog, nor Enter confirm one, F1 open help or F11
// go full screen once Tab had reached a button. Here Space and Enter
// press it; any other key goes on to the window.
type kbButton struct{ widget.Button }

func newButton(label string, tapped func()) *kbButton {
	b := &kbButton{}
	b.Text, b.OnTapped = label, tapped
	b.ExtendBaseWidget(b)
	return b
}

func newButtonWithIcon(label string, icon fyne.Resource, tapped func()) *kbButton {
	b := newButton(label, tapped)
	b.Icon = icon
	return b
}

// newDangerButton is a button that deletes or undoes something for good:
// every such button has the one look, the danger colour (law of
// similarity), so it reads as destructive before its label is read.
func newDangerButton(label string, icon fyne.Resource, tapped func()) *kbButton {
	b := newButtonWithIcon(label, icon, tapped)
	b.Importance = widget.DangerImportance
	return b
}

// show sets the button's text and icon (nil: keep it) only if they
// changed: Fyne redraws the window for any SetText, the same text
// included, and the timer's buttons are set every second.
func (b *kbButton) show(text string, icon fyne.Resource) {
	if b.Text != text {
		b.SetText(text)
	}
	if icon != nil && (b.Icon == nil || b.Icon.Name() != icon.Name()) {
		b.SetIcon(icon)
	}
}

func (b *kbButton) TypedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeySpace:
		b.Button.TypedKey(e)
	case fyne.KeyReturn, fyne.KeyEnter:
		if !b.Disabled() {
			b.Button.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
		}
	default:
		passKey(b, e)
	}
}

func (b *kbButton) TypedRune(r rune) {
	if r != ' ' {
		passRune(b, r)
	}
}

// kbCheck is Fyne's tick box with the window's keys left working, as
// kbButton: Space ticks it, other keys go on to the window.
type kbCheck struct{ widget.Check }

func newCheck(label string, changed func(bool)) *kbCheck {
	c := &kbCheck{}
	c.Text, c.OnChanged = label, changed
	c.ExtendBaseWidget(c)
	return c
}

func (c *kbCheck) TypedKey(e *fyne.KeyEvent) {
	if e.Name != fyne.KeySpace {
		passKey(c, e)
	}
}

func (c *kbCheck) TypedRune(r rune) {
	if r == ' ' {
		c.Check.TypedRune(r)
		return
	}
	passRune(c, r)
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
// round at radius as the control is (ringCircle or more: a circle, which
// stays one at any corner roundness).
func focusRinged(k *keyFocus, r fyne.WidgetRenderer, radius float32) fyne.WidgetRenderer {
	ring := canvas.NewRectangle(nil)
	ring.StrokeWidth = 2
	if radius >= ringCircle {
		ring.CornerRadius = radius
	} else {
		rounded(ring, radius)
	}
	return ringed(k, r, ring)
}

// ringCircle is focusRinged's radius for a round control.
const ringCircle = 100

// focusRingedRound is focusRinged for a round control drawn at radius:
// its ring keeps that radius at any corner roundness.
func focusRingedRound(k *keyFocus, r fyne.WidgetRenderer, radius float32) fyne.WidgetRenderer {
	ring := canvas.NewRectangle(nil)
	ring.StrokeWidth, ring.CornerRadius = 2, radius
	return ringed(k, r, ring)
}

func ringed(k *keyFocus, r fyne.WidgetRenderer, ring *canvas.Rectangle) fyne.WidgetRenderer {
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
	r.ring.StrokeColor = focusColor()
	r.ring.Hidden = !r.k.focused
	r.ring.Refresh()
}

// namedButton is an icon-only button with a name for screen readers
// (Fyne's says the icon's file name).
type namedButton struct {
	kbButton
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
