package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
)

// Home's dock is two strips of switches, not round buttons like the rail's
// pages: a panel shown has its switch on (a dot under it), and the tooltip
// says what a click does, so the Tasks switch isn't taken for the Tasks
// page. More, at the end of the strip, is a switch too.
func TestDockSwitches(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	d := u.dash
	if !d.more.flat || u.navs[pageTasks].flat {
		t.Fatal("the dock's buttons are switches, the rail's round")
	}
	for _, dp := range d.panels {
		if !dp.btn.flat || !dp.btn.dimOff || dp.btn.tips == nil {
			t.Fatalf("%s: not a dock switch", dp.key)
		}
		if dp.key != "tasks" {
			continue
		}
		if !dp.on || !dp.btn.selected || dp.btn.tip != "Hide the Tasks panel" {
			t.Fatalf("tasks shown: on %v, tip %q", dp.btn.selected, dp.btn.tip)
		}
		test.Tap(dp.btn)
		if dp.on || dp.btn.selected || dp.btn.tip != "Show the Tasks panel" || dp.obj.Visible() {
			t.Fatalf("tasks hidden: on %v, tip %q", dp.btn.selected, dp.btn.tip)
		}
		test.Tap(dp.btn)
	}
	for _, b := range d.moreBtns {
		if !b.flat {
			t.Fatalf("More's %s: not in the dock's style", b.label)
		}
	}
}
