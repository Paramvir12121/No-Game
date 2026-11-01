package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// Home's Today panel shows numbers only: no buttons. What blocks now is a
// pill per block, the next block only when it is later today, and Focus
// now and Pause blocking are on the Block page and in the tray, named for
// what they do now.
func TestTodayPanel(t *testing.T) {
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 10, 6, 10, 15, 0, 0, time.Local)
	relaxProtection(t, st)
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	testLook(t, svc)
	u := New(a, svc, assets.Icon, "test", nil)
	u.Show()
	u.w.Resize(fyne.NewSize(1300, 860))
	u.showPage(pageDash)
	d := u.dash
	panel := d.board.item("today").obj
	texts := func() string {
		var out []string
		for _, c := range deepFind[*canvas.Text](d.blockRows) {
			out = append(out, c.Text)
		}
		return strings.Join(out, " | ")
	}

	if n := len(deepFind[*widget.Button](panel)); n != 0 {
		t.Fatalf("%d buttons on the panel", n)
	}
	if d.blockRows.Visible() || d.next.Visible() {
		t.Fatalf("nothing blocked, no block today: nothing but the numbers (%q, %q)", texts(), d.next.Text)
	}
	if f := d.stats[0]; f.label.Text != "of 2h goal" || f.fill.frac != 0 || f.fill.fill.Visible() || !strings.Contains(f.tip, "daily goal of 2h") {
		t.Fatalf("focus today: %q, tip %q, fill %v", f.label.Text, f.tip, f.fill.frac)
	}
	if d.stats[0].value.Color != cMuted() {
		t.Fatal("nothing focused yet: the number is muted")
	}
	if s := d.stats[2]; s.value.Text != "0" || s.label.Text != "streak · 25m to go" {
		t.Fatalf("streak: %q %q", s.value.Text, s.label.Text)
	}
	// Tasks: a to-do due today, one with no date; both ticked off.
	due, _ := svc.QuickAdd("Essay today 5pm")
	other, _ := svc.QuickAdd("Read a book")
	u.onEvent(app.Event{Kind: app.EvTasks})
	if v := d.stats[3]; v.value.Text != "0/1" || v.label.Text != "tasks done" || v.value.Color != cMuted() {
		t.Fatalf("tasks: %q %q", v.value.Text, v.label.Text)
	}
	svc.CompleteTaskUndoable(due.ID)
	svc.CompleteTaskUndoable(other.ID)
	u.onEvent(app.Event{Kind: app.EvTasks})
	if v := d.stats[3]; v.value.Text != "2/1" {
		t.Fatalf("tasks after ticking off: %q", v.value.Text)
	}
	// Half the goal focused: the tile is half filled; today in the streak.
	if err := svc.AddManualEntry(0, now.Add(-70*time.Minute), time.Hour); err != nil {
		t.Fatal(err)
	}
	u.onEvent(app.Event{Kind: app.EvTime})
	u.onEvent(app.Event{Kind: app.EvSettings})
	if f := d.stats[0]; f.value.Text != "1h" || f.fill.frac != 0.5 || !f.fill.fill.Visible() || f.fill.fill.Size().Width < 10 {
		t.Fatalf("an hour of two: %q, fill %v (%v)", f.value.Text, f.fill.frac, f.fill.fill.Size())
	}
	if s := d.stats[2]; s.value.Text != "1" || s.label.Text != "streak incl. today" {
		t.Fatalf("streak with today: %q %q", s.value.Text, s.label.Text)
	}

	// A block on now and one later today.
	games := svc.Settings().FocusBlockListID
	for _, sc := range []model.Schedule{
		{Title: "Study", DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 11 * 60, BlockListID: games, Enabled: true},
		{Title: "Evening", DaysMask: model.AllDays, StartMin: 18 * 60, EndMin: 19 * 60, BlockListID: games, Enabled: true},
	} {
		if _, err := svc.SaveSchedule(sc, ""); err != nil {
			t.Fatal(err)
		}
	}
	u.onEvent(app.Event{Kind: app.EvSchedules})
	u.onEvent(app.Event{Kind: app.EvPolicy})
	if got := texts(); !strings.Contains(got, "Games · until 11:00") || !strings.Contains(got, "Study") {
		t.Fatalf("blocking now: %q", got)
	}
	if !d.next.Visible() || !strings.HasPrefix(d.next.Text, "Next block: Evening, 18:00–19:00") {
		t.Fatalf("next %q (%v)", d.next.Text, d.next.Visible())
	}

	// Paused: a grey pill; the actions say Resume.
	if err := svc.PauseAll(10, ""); err != nil {
		t.Fatal(err)
	}
	u.onEvent(app.Event{Kind: app.EvPolicy})
	if got := texts(); !strings.Contains(got, "Games · paused") {
		t.Fatalf("paused: %q", got)
	}
	u.showPage(pageLists)
	acts := u.lists.actions
	if acts.pause.Text != "Resume blocking" || acts.focusNow.Text != "Focus now…" {
		t.Fatalf("Block page: %q, %q", acts.focusNow.Text, acts.pause.Text)
	}
	test.Tap(acts.pause)
	u.onEvent(app.Event{Kind: app.EvPolicy})
	if acts.pause.Text != "Pause blocking…" || acts.pause.Disabled() {
		t.Fatalf("resumed: %q", acts.pause.Text)
	}

	// Focus now from the Block page: it says Stop, there and in the tray.
	if err := svc.StartManualFocus(games, 30, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	u.onEvent(app.Event{Kind: app.EvPolicy})
	if acts.focusNow.Text != "Stop focus now" {
		t.Fatalf("Focus now on: %q", acts.focusNow.Text)
	}
	if now, pause, off := u.blockingNow().trayLabels(); now != "Stop focus now" || pause != "Pause blocking…" || off {
		t.Fatalf("tray: %q, %q, %v", now, pause, off)
	}

	// Flow on Home: no Pomodoros tile.
	if err := svc.SetTimerMode(model.TimerFlow); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageDash)
	u.onEvent(app.Event{Kind: app.EvSettings})
	if d.stats[1].obj.Visible() {
		t.Fatal("Flow: three tiles, no Pomodoros")
	}

	// A running session's time shows each minute, with no event.
	u.dash.refresh()
	before := d.stats[0].value.Text
	svc.FocusStart(0)
	u.onEvent(app.Event{Kind: app.EvFocus})
	now = now.Add(30 * time.Minute)
	u.everyMinute()
	if after := d.stats[0].value.Text; after == before || d.stats[0].fill.frac <= 0.5 {
		t.Fatalf("focus today while the timer runs: %s, then %s (fill %v)", before, after, d.stats[0].fill.frac)
	}
}

// A focus session's block shows on the Today panel as its pill alone: the
// clock's line and the timer already say a session is running (paused or
// not), so "Focus session" isn't said a third time.
func TestTodayPanelFocusBlockIsJustThePill(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	d := u.dash
	u.svc.FocusStart(0)
	u.svc.FocusPause()
	u.onEvent(app.Event{Kind: app.EvPolicy})
	var got []string
	for _, c := range deepFind[*canvas.Text](d.blockRows) {
		got = append(got, c.Text)
	}
	all := strings.Join(got, " | ")
	if !strings.Contains(all, " · until ") || strings.Contains(all, "Focus session") {
		t.Fatalf("focus block on the panel: %q", all)
	}
}
