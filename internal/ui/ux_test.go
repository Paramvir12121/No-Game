package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"

	"nogame/internal/app"
	"nogame/internal/model"
)

// unlockNow is a token for action a: the challenge as asked, with the
// password given.
func unlockNow(t *testing.T, u *UI, a app.Action) string {
	t.Helper()
	ch := u.svc.NewChallenge(a)
	tok, err := u.svc.Unlock(a, "", ch.Text, u.svc.Settings().Password, "a good enough reason")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// Home's Today panel says how hard loosening is, both restrictions, each
// opening its tab, and what waits to take effect, opening its list.
func TestTodaySaysTheRestrictionsAndWhatWaits(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.TimerLevel, st.TimerWaitSec = model.LevelWait, 30
	st.StrictCoolOffMin, st.Password = 60, "1234"
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	g := &u.dash.guard
	if g.timer.text.Text != "Timer: Wait (30 s)" || g.blocking.text.Text != "Blocking: Custom" || g.waiting.Visible() {
		t.Fatalf("levels: %q · %q, waiting %v", g.timer.text.Text, g.blocking.text.Text, g.waiting.Visible())
	}
	st = u.svc.Settings()
	st.Password = "5678" // waits the hour
	if err := u.svc.SaveSettings(st, unlockNow(t, u, app.ActProtection)); !errors.Is(err, app.ErrQueued) {
		t.Fatalf("queued: %v", err)
	}
	if !g.waiting.Visible() || g.waiting.text.Text != "1 change waiting · the next in 1 h" {
		t.Fatalf("waiting: %q", g.waiting.text.Text)
	}
	test.Tap(g.timer)
	if u.current != pageSettings || u.settings.tabs.SelectedIndex() != tabTimers {
		t.Fatal("the timer's level opens its strip")
	}
	u.closeSheet()
	test.Tap(g.waiting)
	if u.current != pageSettings || u.settings.tabs.SelectedIndex() != tabBlocking {
		t.Fatal("what waits opens its list")
	}
}

// With nothing recorded in the range, Stats says so, with a way to start,
// in place of the tiles and charts' zeros.
func TestStatsSaysWhenNothingIsRecorded(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showPage(pageStats)
	p := u.stats
	if !p.empty.Visible() || p.tiles.Visible() || p.numbers.Visible() || !strings.Contains(p.emptyText.Text, "last 30 days") {
		t.Fatalf("empty: %v %v %q", p.empty.Visible(), p.tiles.Visible(), p.emptyText.Text)
	}
	if err := u.svc.AddManualEntry(0, u.svc.Now().Add(-2*time.Hour), 25*time.Minute); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	if p.empty.Visible() || !p.tiles.Visible() || !p.numbers.Visible() {
		t.Fatal("with time recorded: the numbers")
	}
}

// Home's Pomodoro panel names its steppers as Settings does, and names
// the step its row of icons outlines, and the next.
func TestPomodoroStepsAreNamed(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	d := u.dash
	var names []string
	for _, s := range d.steppers {
		names = append(names, s.label)
	}
	if strings.Join(names, ", ") != "Focus, Short break, Long break, Long break after" {
		t.Fatalf("steppers: %v", names)
	}
	d.tick(u.svc.Now())
	if d.stepLbl.Text != "Next: focus session 1 of 4" || !d.stepLbl.Visible() {
		t.Fatalf("idle: %q", d.stepLbl.Text)
	}
	u.svc.FocusStart(0)
	d.tick(u.svc.Now())
	if d.stepLbl.Text != "Now: focus session 1 of 4 · then short break" {
		t.Fatalf("running: %q", d.stepLbl.Text)
	}
	if stepName(7, 4) != "long break" || stepName((7+1)%8, 4) != "focus session 1 of 4" {
		t.Fatal("after the long break, a new set")
	}
}

// A to-do's priority shows as a word in a chip, not as !s in its title.
func TestPriorityIsAChip(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	if _, err := u.svc.QuickAdd("Essay !3"); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageTasks)
	var high, bangs bool
	for _, txt := range deepFind[*canvas.Text](u.tasks.root) {
		high = high || txt.Text == "High"
		bangs = bangs || strings.Contains(txt.Text, "Essay") && strings.Contains(txt.Text, "!")
	}
	if !high || bangs {
		t.Fatalf("chip %v, !s %v", high, bangs)
	}
}
