package ui

import "testing"

// A widget is found by its key, and Settings › Widgets' one mode for all
// reaches every widget.
func TestWidgetSetFindAndModeAll(t *testing.T) {
	u := newTestUI(t)
	a, b := testWidget(u, "a", true), testWidget(u, "b", false)
	if u.widgets.widget("a") != a || u.widgets.widget("b") != b || u.widgets.widget("c") != nil {
		t.Fatal("widgets not found by key")
	}
	a.show()
	u.widgets.setModeAll(widgetOnTop)
	if a.prefs.Mode != widgetOnTop || b.prefs.Mode != widgetOnTop {
		t.Fatalf("modes %q %q", a.prefs.Mode, b.prefs.Mode)
	}
}
