package ui

import (
	"image/color"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// testWidget adds a widget showing a label to u's set: the frame alone.
func testWidget(u *UI, key string) *deskWidget {
	l := widget.NewLabel("body")
	u.widgets.after = func(_ time.Duration, f func()) { f() } // a resize follows the pointer at once
	return u.widgets.add(widgetSpec{key: key, name: "Test", tall: true,
		size: fyne.NewSize(300, 120), minSize: fyne.NewSize(200, 80),
		part: func(*dashPage) fyne.CanvasObject { return l }})
}

// A widget shown stays shown the next time No-Game starts, with its mode
// and size; one hidden stays hidden.
func TestWidgetKeepsItsPrefs(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a")
	b := testWidget(u, "b")
	if d.w != nil {
		t.Fatal("a widget never shown has no window")
	}
	d.show()
	b.show()
	if !d.shown || d.w == nil {
		t.Fatal("not shown")
	}
	d.setMode(widgetOnTop)
	d.resizeBy(fyne.NewDelta(40, 30))
	d.noteSize()
	b.hide()

	again := newWidgetSet(u)
	u.widgets = again
	d2, b2 := testWidget(u, "a"), testWidget(u, "b")
	again.restore()
	if !d2.shown || b2.shown {
		t.Fatalf("after a restart: a shown %v (want true), b shown %v (want false)", d2.shown, b2.shown)
	}
	if d2.mode() != widgetOnTop {
		t.Errorf("mode %q", d2.mode())
	}
	if got := d2.w.Canvas().Size(); got != fyne.NewSize(340, 150) {
		t.Errorf("size %v, want 340x150", got)
	}
	if b2.mode() != widgetDefaultMode {
		t.Errorf("untouched widget: mode %q", b2.mode())
	}
}

// Resizing stops at the widget's least size; Reset places forgets sizes
// and places.
func TestWidgetResize(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a")
	d.show()
	d.resizeBy(fyne.NewDelta(-500, -500))
	if got := d.w.Canvas().Size(); got != d.minSize {
		t.Fatalf("shrunk to %v, want its least %v", got, d.minSize)
	}
	d.noteSize()
	d.prefs.Placed, d.prefs.X = true, 1500
	u.widgets.resetPlaces()
	if d.prefs.Placed || d.prefs.W != 0 || d.w.Canvas().Size() != d.size {
		t.Fatalf("after Reset places: %+v, size %v", d.prefs, d.w.Canvas().Size())
	}
}

// The right-click menu names the widget, ticks its mode, and its lines
// do what they say: a mode, arranging, and hiding it.
func TestWidgetMenu(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a")
	d.show()
	pick := func(label string) menuChoice {
		t.Helper()
		for _, c := range d.menu() {
			if c.item.Label == label {
				return c
			}
		}
		t.Fatalf("no %q in the menu", label)
		return menuChoice{}
	}
	if h := d.menu()[0].item; h.Label != "Test widget" || !h.Disabled {
		t.Errorf("heading %+v", h)
	}
	if !pick("Behind windows").item.Checked || pick("Keep on top of windows").item.Checked {
		t.Error("the default mode isn't the one ticked")
	}
	pick("Keep on top of windows").do()
	if d.mode() != widgetOnTop || !pick("Keep on top of windows").item.Checked {
		t.Errorf("mode %q after choosing Keep on top", d.mode())
	}
	pick("Arrange widgets").do()
	if !u.widgets.arranging {
		t.Error("not arranging")
	}
	pick("Done arranging").do()
	if u.widgets.arranging {
		t.Error("still arranging")
	}
	pick("Hide this widget").do()
	if d.shown || d.prefs.Shown {
		t.Error("still shown")
	}

	// Off Windows the menu is Fyne's, in the widget's window.
	d.show()
	d.showMenu(fyne.NewPos(10, 10))
	if len(d.w.Canvas().Overlays().List()) == 0 {
		t.Error("no menu shown")
	}
}

// A widget is resized from its right edge (and its bottom, if tall),
// where nothing shows but the pointer; arranging outlines each widget and
// shows a dotted grip at its corner.
func TestWidgetArranging(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a")
	d.show()
	if d.grip.Visible() || d.outline.StrokeColor != color.Transparent {
		t.Fatal("a grip, or an outline, before arranging")
	}
	before := d.w.Canvas().Size()
	test.Drag(d.w.Canvas(), fyne.NewPos(before.Width-widgetEdgeD/2, before.Height/2), 30, 20) // the right edge
	if after := d.w.Canvas().Size(); after.Width != before.Width+30 || after.Height != before.Height {
		t.Errorf("right edge drag: %v → %v, want only wider", before, after)
	}
	before = d.w.Canvas().Size()
	test.Drag(d.w.Canvas(), fyne.NewPos(before.Width/2, before.Height-widgetEdgeD/2), 30, 20) // the bottom edge
	if after := d.w.Canvas().Size(); after.Height != before.Height+20 || after.Width != before.Width {
		t.Errorf("bottom edge drag: %v → %v, want only taller", before, after)
	}
	u.widgets.setArranging(true)
	if d.outline.StrokeColor == color.Transparent || !d.grip.Visible() {
		t.Fatal("arranging: no outline or grip")
	}
	before = d.w.Canvas().Size()
	test.Drag(d.w.Canvas(), fyne.NewPos(before.Width-widgetGripD/2-2, before.Height-widgetGripD/2-2), 30, 20) // the corner
	if after := d.w.Canvas().Size(); after.Width <= before.Width || after.Height <= before.Height {
		t.Errorf("corner drag: %v → %v", before, after)
	}
	u.widgets.setArranging(false)
	if d.outline.StrokeColor != color.Transparent || d.grip.Visible() {
		t.Error("still arranging")
	}
}
