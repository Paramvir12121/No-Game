package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// The clock widget shows the time and date, in 12 or 24 hours as the
// settings say, and its text grows and shrinks with the widget.
func TestClockWidget(t *testing.T) {
	u := newTestUI(t)
	d := u.widgets.widget("clock")
	if d == nil || d.panel {
		t.Fatal("no clock widget, or one with a panel")
	}
	d.show()
	c := d.body.(*clockBody)
	at := time.Date(2026, 12, 3, 14, 32, 0, 0, time.Local)
	c.tick(at)
	if c.timeFg.Text != "14:32" || c.ampm.Visible() || c.dateFg.Text != "Thursday December 3" {
		t.Fatalf("24 h: %q, AM/PM shown %v, %q", c.timeFg.Text, c.ampm.Visible(), c.dateFg.Text)
	}
	st := u.svc.Settings()
	st.Clock12h = true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	c.tick(at)
	if c.timeFg.Text != "2:32" || c.ampmFg.Text != "PM" || !c.ampm.Visible() {
		t.Fatalf("12 h: %q %q", c.timeFg.Text, c.ampmFg.Text)
	}
	before := c.timeFg.TextSize
	d.resizeBy(fyne.NewDelta(clockWidgetW, clockWidgetH)) // twice the size
	if c.timeFg.TextSize <= before*1.5 {
		t.Errorf("time %v at twice the size, was %v", c.timeFg.TextSize, before)
	}
}

// The Today widget shows the day's focus, sessions and blocks, and the
// goal; it follows the service's events (the goal changed in Settings).
func TestTodayWidget(t *testing.T) {
	u := newTestUI(t)
	d := u.widgets.widget("today")
	d.show()
	b := d.body.(*todayBody)
	if b.stats[0].value.Text != "0m" || b.stats[1].value.Text != "0" || b.stats[2].label.Text != "blocked" {
		t.Fatalf("a day with nothing yet: %q %q %q", b.stats[0].value.Text, b.stats[1].value.Text, b.stats[2].label.Text)
	}
	if !strings.HasPrefix(b.goal.Text, "goal ") || !b.bar.obj.Visible() {
		t.Fatalf("goal %q, bar shown %v", b.goal.Text, b.bar.obj.Visible())
	}
	st := u.svc.Settings()
	st.DailyGoalMin = 0
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the goal gone", func() bool { return b.goal.Text == "" }) // the event reaches the UI thread
	if b.bar.obj.Visible() {
		t.Error("goal bar with no goal")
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
	if m["Clock"] == nil || m["Today"] == nil || m["Clock"].Checked || !m["Arrange widgets"].Disabled {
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
