package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// testWidget adds a widget with a plain body to u's set: the frame alone.
func testWidget(u *UI, key string, panel bool) *deskWidget {
	return u.widgets.add(widgetSpec{key: key, name: "Test", panel: panel,
		size: fyne.NewSize(300, 120), minSize: fyne.NewSize(200, 80),
		make: func(*deskWidget) widgetBody { return &labelBody{widget.NewLabel("body")} }})
}

// labelBody is a widget body that shows a label and counts its updates.
type labelBody struct{ l *widget.Label }

func (b *labelBody) object() fyne.CanvasObject { return b.l }
func (b *labelBody) refresh()                  { b.l.SetText(b.l.Text + "r") }
func (b *labelBody) tick(time.Time)            { b.l.SetText(b.l.Text + "t") }

// A widget shown stays shown the next time No-Game starts, with its mode,
// opacity and size; one hidden stays hidden.
func TestWidgetKeepsItsPrefs(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a", true)
	b := testWidget(u, "b", true)
	if d.w != nil {
		t.Fatal("a widget never shown has no window")
	}
	d.show()
	b.show()
	if !d.shown || d.w == nil {
		t.Fatal("not shown")
	}
	d.setMode(widgetOnTop)
	d.setAlpha(widgetSeeThrough)
	d.resizeBy(fyne.NewDelta(40, 30))
	d.noteSize()
	b.hide()

	again := newWidgetSet(u)
	u.widgets = again
	d2, b2 := testWidget(u, "a", true), testWidget(u, "b", true)
	again.restore()
	if !d2.shown || b2.shown {
		t.Fatalf("after a restart: a shown %v (want true), b shown %v (want false)", d2.shown, b2.shown)
	}
	if d2.mode() != widgetOnTop || d2.alpha() != widgetSeeThrough {
		t.Errorf("mode %q, opacity %d", d2.mode(), d2.alpha())
	}
	if got := d2.w.Canvas().Size(); got != fyne.NewSize(340, 150) {
		t.Errorf("size %v, want 340x150", got)
	}
	if b2.mode() != widgetDefaultMode || b2.alpha() != widgetSolid {
		t.Errorf("untouched widget: mode %q, opacity %d", b2.mode(), b2.alpha())
	}
}

// Resizing stops at the widget's least size; Reset places forgets sizes
// and places.
func TestWidgetResize(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a", true)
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
// do what they say: a mode, see-through, arranging, and hiding it.
func TestWidgetMenu(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a", true)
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
	pick("See-through (80%)").do()
	if d.alpha() != widgetSeeThrough || !pick("See-through (80%)").item.Checked {
		t.Errorf("opacity %d after See-through", d.alpha())
	}
	pick("See-through (80%)").do()
	if d.alpha() != widgetSolid {
		t.Errorf("opacity %d after See-through again", d.alpha())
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

// Arranging outlines each widget shown and shows its resize grip; the
// clock, with no panel, gets a faint one to take hold of.
func TestWidgetArranging(t *testing.T) {
	u := newTestUI(t)
	d := testWidget(u, "a", true)
	clock := testWidget(u, "bare", false)
	d.show()
	clock.show()
	if d.grip.Visible() || clock.bg.FillColor != widgetKey {
		t.Fatal("grip or clock panel before arranging")
	}
	u.widgets.setArranging(true)
	if !d.grip.Visible() || d.outline.StrokeColor == nil || clock.bg.FillColor == widgetKey {
		t.Fatal("arranging: no grip, outline or clock panel")
	}
	if c, ok := d.outline.StrokeColor.(interface{ RGBA() (r, g, b, a uint32) }); ok {
		if _, _, _, a := c.RGBA(); a == 0 {
			t.Error("outline transparent while arranging")
		}
	}
	// Dragging the grip resizes the widget.
	before := d.w.Canvas().Size()
	at := fyne.NewPos(before.Width-widgetGripD/2, before.Height-widgetGripD/2) // the bottom right corner
	test.Drag(d.w.Canvas(), at, 30, 20)
	if after := d.w.Canvas().Size(); after.Width <= before.Width {
		t.Errorf("grip drag: %v → %v", before, after)
	}
	u.widgets.setArranging(false)
	if d.grip.Visible() || clock.bg.FillColor != widgetKey {
		t.Error("still arranging")
	}
	// A panel widget's panel is solid: the window is made see-through,
	// not the panel over the key colour.
	if f := d.bg.FillColor.(interface{ RGBA() (r, g, b, a uint32) }); f != nil {
		if _, _, _, a := f.RGBA(); a != 0xffff {
			t.Errorf("panel alpha %x", a)
		}
	}
}
