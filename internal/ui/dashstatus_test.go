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
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	relaxProtection(t, svc)
	keepAccent(t, svc)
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
	if f := d.stats[0]; f.label.Text != "of 2h goal" || !f.bar.obj.Visible() || !strings.Contains(f.tip, "daily goal of 2h") {
		t.Fatalf("focus today: %q, tip %q", f.label.Text, f.tip)
	}
	if d.stats[0].value.Color != cMuted() {
		t.Fatal("nothing focused yet: the number is muted")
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
	if d.stats[1].obj.Visible() || d.statCols != 3 {
		t.Fatal("Flow: three tiles, no Pomodoros")
	}
}
