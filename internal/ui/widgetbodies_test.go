package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

// Each widget is Home's own part, made again: Today's tiles, the timer
// panel and the task list, with no glass blur; there is no clock widget.
// Shown widgets keep up with the clock and the service.
func TestWidgetsAreHomesParts(t *testing.T) {
	u := newTestUI(t)
	if u.widgets.widget("clock") != nil {
		t.Fatal("a clock widget")
	}
	for _, k := range []string{"today", "timer", "tasks"} {
		u.widgets.widget(k).show()
	}
	h := u.widgets.home
	if h == nil || !h.widget || h.board != nil {
		t.Fatal("no copy of Home's parts, or one with a board")
	}
	if u.widgets.widget("timer").body != h.widgetParts["timer"] || h.timerFrame == nil {
		t.Fatal("the timer widget isn't Home's timer panel")
	}
	for _, b := range deepFind[*canvas.Blur](u.widgets.widget("today").body) {
		if b.Visible() {
			t.Fatal("glass blur on a widget")
		}
	}
	// The task list has today's task (newTestUI adds one).
	found := false
	for _, it := range h.items {
		found = found || strings.HasPrefix(it.Task.Title, "Read chapter 4")
	}
	if !found {
		t.Fatalf("the tasks widget lists %d tasks, not today's", len(h.items))
	}
	// The timer widget's Start starts a session, which Home's panel shows.
	test.Tap(h.startBtn)
	if !u.svc.Focus().Running() {
		t.Fatal("Start in the timer widget")
	}
	u.widgets.tick(time.Now())
	if !h.controls.Visible() {
		t.Fatal("the timer widget doesn't show the running session's buttons")
	}
}

// Stopping from the timer widget may ask for the unlock, which is asked
// in the main window: the window comes up first, as from the mini timer.
func TestWidgetStopBringsTheWindow(t *testing.T) {
	u := newTestUI(t)
	u.widgets.widget("timer").show()
	u.svc.FocusStart(0)
	u.widgets.tick(time.Now())
	if u.visible {
		t.Fatal("the window is up already")
	}
	var stop *kbButton
	for _, b := range deepFind[*kbButton](u.widgets.home.controls) {
		if b.Text == "STOP" {
			stop = b
		}
	}
	if stop == nil {
		t.Fatal("no Stop")
	}
	test.Tap(stop)
	if !u.visible {
		t.Fatal("Stop from a widget leaves the window hidden")
	}
}

// Home's dock has Widgets right after the Mini timer: its menu ticks the
// widgets on the desktop, shows and hides them, and offers arranging.
func TestDockWidgetsMenu(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1300, 860))
	var names []string
	var wb *navButton
	for _, b := range deepFind[*navButton](u.dash.dockRow) {
		names = append(names, b.label)
		if b.label == "Widgets" {
			wb = b
		}
	}
	if got := strings.Join(names, ", "); !strings.Contains(got, "Mini timer, Widgets") || wb.d != u.dash.more.d {
		t.Fatalf("the dock: %s", got)
	}
	test.Tap(wb)
	if u.dash.widgetsMenu == nil || !u.dash.widgetsMenu.Visible() {
		t.Fatal("no menu")
	}
	u.dash.widgetsMenu.Hide()
	menu := func() map[string]*fyne.MenuItem {
		m := map[string]*fyne.MenuItem{}
		for _, it := range u.widgets.menuItems() {
			m[it.Label] = it
		}
		return m
	}
	m := menu()
	if m["Clock"] != nil || m["Today"] == nil || m["Timer"] == nil || m["Tasks"] == nil || m["Today"].Checked || !m["Arrange widgets"].Disabled {
		t.Fatalf("menu with no widget shown: %+v", m)
	}
	m["Today"].Action()
	if !u.widgets.widget("today").shown {
		t.Fatal("Today not shown")
	}
	m = menu()
	if !m["Today"].Checked || m["Arrange widgets"].Disabled {
		t.Fatal("Today not ticked, or Arrange off")
	}
	m["Arrange widgets"].Action()
	if !u.widgets.arranging {
		t.Fatal("not arranging")
	}
	m = menu()
	m["Today"].Action()
	if u.widgets.widget("today").shown {
		t.Fatal("Today still shown")
	}
}

// Notes left the dock for More's column, to make room for Widgets: its
// button there still shows and hides the Notes panel, filled while it shows.
func TestNotesInMoreColumn(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1300, 860))
	d := u.dash
	notes := d.board.item("notes").obj
	test.Tap(d.more)
	b := d.moreBtns[len(d.moreBtns)-1]
	if b.label != "Notes" || b != d.notesBtn {
		t.Fatalf("the column's last button is %q", b.label)
	}
	was := notes.Visible()
	test.Tap(b)
	if notes.Visible() == was || b.selected != notes.Visible() {
		t.Fatalf("Notes from More: shown %v (was %v), button filled %v", notes.Visible(), was, b.selected)
	}
}

// Settings › Widgets shows each widget on the desktop or not, the mode
// and the look, and changes them; changes made elsewhere (Home's Widgets
// menu) show there too. The look is kept for the next start.
func TestSettingsWidgetsTab(t *testing.T) {
	u := newTestUI(t)
	tab := u.settings.widgets
	if tab == nil || len(tab.shown) != 3 {
		t.Fatal("no Widgets tab, or not a switch for each widget")
	}
	tab.shown["timer"].SetChecked(true)
	if !u.widgets.widget("timer").shown {
		t.Fatal("the switch didn't show the timer widget")
	}
	u.widgets.widget("today").toggle() // Home's Widgets menu
	if !tab.shown["today"].Checked {
		t.Fatal("the tab doesn't follow the Widgets menu")
	}
	tab.mode.SetSelected("Keep on top of windows")
	for _, d := range u.widgets.all {
		if d.mode() != widgetOnTop {
			t.Fatalf("%s: mode %q", d.key, d.mode())
		}
	}
	if !tab.frost.Checked || tab.opacity.Value != 100 {
		t.Fatalf("the first look: frosted %v, opacity %v", tab.frost.Checked, tab.opacity.Value)
	}
	tab.frost.SetChecked(false)
	tab.opacity.SetValue(70)
	tab.opacity.OnChangeEnded(70)
	if u.widgets.look != (widgetLook{Frost: false, Opacity: 70}) {
		t.Fatalf("look %+v", u.widgets.look)
	}
	if again := newWidgetSet(u); again.look != u.widgets.look {
		t.Fatalf("the look after a restart: %+v", again.look)
	}
	u.widgets.desktopShown(true) // Show desktop: nothing to do off Windows, but no harm
	u.widgets.desktopShown(false)
}

// Today and the timer are as tall as what they show: a resize only makes
// them wider or narrower, within what reads well; the task list can be
// made taller too, within its bounds.
func TestWidgetBounds(t *testing.T) {
	u := newTestUI(t)
	u.widgets.after = func(_ time.Duration, f func()) { f() }
	for _, k := range []string{"today", "timer", "tasks"} {
		d := u.widgets.widget(k)
		d.show()
		need := d.body.MinSize()
		d.resizeBy(fyne.NewDelta(2000, 2000))
		got := d.w.Canvas().Size()
		if got.Width != max(d.maxSize.Width, need.Width) {
			t.Errorf("%s: %v wide at most, want %v", k, got.Width, d.maxSize.Width)
		}
		if !d.tall && got.Height != need.Height {
			t.Errorf("%s: %v tall, want what it shows, %v", k, got.Height, need.Height)
		}
		if d.tall && got.Height != d.maxSize.Height {
			t.Errorf("%s: %v tall at most, want %v", k, got.Height, d.maxSize.Height)
		}
		d.resizeBy(fyne.NewDelta(-5000, -5000))
		got = d.w.Canvas().Size()
		if got.Width < d.minSize.Width || got.Width < need.Width || got.Height < need.Height {
			t.Errorf("%s: shrunk to %v, under its least (%v, what it shows %v)", k, got, d.minSize, need)
		}
		if d.edges[0].Cursor() != desktop.HResizeCursor || (len(d.edges) == 2) != d.tall {
			t.Errorf("%s: edges %d, the right one's pointer %v", k, len(d.edges), d.edges[0].Cursor())
		}
	}
}

// Each widget has a close button at its top right: it hides the widget,
// as its menu's Hide does, and Settings and Home's menu show it hidden;
// shown and hidden again and again, it comes back each time.
func TestWidgetCloseButton(t *testing.T) {
	u := newTestUI(t)
	d := u.widgets.widget("timer")
	for i := 0; i < 3; i++ {
		d.show()
		if !d.shown || !u.settings.widgets.shown["timer"].Checked {
			t.Fatalf("round %d: not shown", i)
		}
		test.Tap(d.closeBtn)
		if d.shown || d.prefs.Shown || u.settings.widgets.shown["timer"].Checked {
			t.Fatalf("round %d: the close button didn't hide it", i)
		}
	}
	if d.closeBtn.AccessibilityLabel() != "Hide the Timer widget" {
		t.Errorf("close button named %q", d.closeBtn.AccessibilityLabel())
	}
}

// Only the modes built are offered; a widget left in one not offered (the
// desktop-clear mode, from an earlier build) is behind windows.
func TestWidgetModesOffered(t *testing.T) {
	u := newTestUI(t)
	d := u.widgets.widget("today")
	d.prefs.Mode = "clear"
	if d.mode() != widgetBehind {
		t.Fatalf("mode %q", d.mode())
	}
	for _, c := range d.menu() {
		if strings.Contains(c.item.Label, "desktop is clear") {
			t.Fatal("the desktop-clear mode is offered before it is built")
		}
	}
}

// An error from a widget (the main window hidden) is shown in the main
// window, brought up for it.
func TestWidgetErrorBringsTheWindow(t *testing.T) {
	u := newTestUI(t)
	u.widgets.widget("timer").show()
	if u.visible {
		t.Fatal("the window is up already")
	}
	if w := u.widgets.home.errWindow(); w != u.w || !u.visible {
		t.Fatal("an error from a widget leaves the window hidden")
	}
}
