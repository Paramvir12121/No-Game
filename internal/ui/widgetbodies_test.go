package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

// Each widget is Home's own part, made again: the clock with its
// shadowed time, Today's tiles, the timer panel and the task list, with no
// glass blur. Shown widgets keep up with the clock and the service.
func TestWidgetsAreHomesParts(t *testing.T) {
	u := newTestUI(t)
	for _, k := range []string{"clock", "today", "timer", "tasks"} {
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
	if got, want := u.widgets.widget("clock").w.Canvas().Size(), h.clock.MinSize(); got != want {
		t.Fatalf("the clock widget is %v, its clock %v", got, want)
	}
	at := time.Date(2026, 12, 3, 14, 32, 0, 0, time.Local)
	u.widgets.tick(at)
	if h.timeFg.Text != "14:32" || h.dateFg.Text != "Thursday December 3" {
		t.Fatalf("clock %q %q", h.timeFg.Text, h.dateFg.Text)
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
	if m["Clock"] == nil || m["Today"] == nil || m["Timer"] == nil || m["Tasks"] == nil || m["Clock"].Checked || !m["Arrange widgets"].Disabled {
		t.Fatalf("menu with no widget shown: %+v", m)
	}
	m["Clock"].Action()
	if !u.widgets.widget("clock").shown {
		t.Fatal("Clock not shown")
	}
	m = menu()
	if !m["Clock"].Checked || m["Arrange widgets"].Disabled {
		t.Fatal("Clock not ticked, or Arrange off")
	}
	m["Arrange widgets"].Action()
	if !u.widgets.arranging {
		t.Fatal("not arranging")
	}
	m = menu()
	m["Clock"].Action()
	if u.widgets.widget("clock").shown {
		t.Fatal("Clock still shown")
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
