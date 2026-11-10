package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/stats"
)

// toWait starts a focus session and skips it and its break: the timer
// waits for the next session.
func toWait(t *testing.T, u *UI) {
	t.Helper()
	u.svc.FocusStart(0)
	if err := u.svc.FocusSkip(""); err != nil || !u.svc.Focus().Phase.IsBreak() {
		t.Fatalf("skip the focus: %v, %+v", err, u.svc.Focus())
	}
	if err := u.svc.FocusSkip(""); err != nil || !u.svc.Focus().Wait.On() {
		t.Fatalf("skip the break: %v, %+v", err, u.svc.Focus())
	}
}

// buttonText is the button in c labelled text.
func buttonText(t *testing.T, objs []*widget.Button, text string) *widget.Button {
	t.Helper()
	for _, b := range objs {
		if b.Text == text {
			return b
		}
	}
	t.Fatalf("no %q button", text)
	return nil
}

// After a break Home waits for the next session: the timer counts the
// time since the break ended, says what coming back earns, and offers
// Start now and Done for now; the line under the clock says it too (and
// that blocking carries on), in ember after a while, and the scene cools.
// The tray offers going back to focus, and Done for now.
func TestHomeWaitsAfterABreak(t *testing.T) {
	u, c := newFlowUI(t)
	d := u.dash
	toWait(t, u)
	d.tick(c.now())
	if !d.waitCtl.Visible() || d.startBtn.Visible() || d.phase.Text != "BREAK OVER" || d.countdown.Text != "00:00" || d.workingOn.Text == "" {
		t.Fatalf("waiting: controls %v, start %v, %q %q %q", d.waitCtl.Visible(), d.startBtn.Visible(), d.phase.Text, d.countdown.Text, d.workingOn.Text)
	}
	if !d.stateLine.Visible() || !strings.HasPrefix(d.stateFg.Text, "Break ended just now") || !strings.HasSuffix(d.stateFg.Text, " · Games blocked") ||
		d.stateFg.Color != cMuted() {
		t.Fatalf("clock line %q", d.stateFg.Text)
	}
	if u.bg.moodNow != moodDrift {
		t.Fatalf("mood %v", u.bg.moodNow)
	}
	u.buildTrayMenu() // tests have no system tray to build it
	u.updateTray()
	done := false
	for _, it := range u.trayMenu.Items {
		done = done || it == u.trayDone
	}
	if !done || !strings.HasPrefix(u.trayFocus.Label, "Back to focus (break over just now)") || u.trayStatus.Label != "Blocking until the next session" {
		t.Fatalf("tray: done %v, %q, %q", done, u.trayFocus.Label, u.trayStatus.Label)
	}

	c.run(u, 6*time.Minute)
	d.tick(c.now())
	if d.countdown.Text != "06:00" || d.phase.Color != cBlocks() || d.stateFg.Color != cBlocks() || !strings.Contains(d.stateFg.Text, "6 min ago") {
		t.Fatalf("6 minutes on: %q in %v, clock line %q", d.countdown.Text, d.phase.Color, d.stateFg.Text)
	}
	test.Tap(buttonText(t, deepFind[*widget.Button](d.waitCtl), "START NOW"))
	d.tick(c.now())
	if fs := u.svc.Focus(); fs.Phase != model.PhaseFocus || fs.Wait.On() || d.waitCtl.Visible() || u.bg.moodNow == moodDrift {
		t.Fatalf("started: %+v, controls %v", fs, d.waitCtl.Visible())
	}
	u.updateTray()
	for _, it := range u.trayMenu.Items {
		if it == u.trayDone {
			t.Fatal("no Done for now in focus")
		}
	}
}

// Done for now ends the wait; with focus set to start on its own, the
// timer counts down to it.
func TestHomeDoneForNowAndStartingOnItsOwn(t *testing.T) {
	u, c := newFlowUI(t)
	d := u.dash
	toWait(t, u)
	d.tick(c.now())
	test.Tap(buttonText(t, deepFind[*widget.Button](d.waitCtl), "DONE FOR NOW"))
	d.tick(c.now())
	if fs := u.svc.Focus(); fs.Wait.On() || d.waitCtl.Visible() || !d.startBtn.Visible() || d.stateLine.Visible() {
		t.Fatalf("done for now: %+v", fs)
	}

	st := u.svc.Settings()
	st.AutoStartFocus = true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	toWait(t, u)
	c.run(u, 15*time.Second)
	d.tick(c.now())
	if d.phase.Text != "BACK TO FOCUS IN" || d.countdown.Text != "00:45" || d.stateFg.Text != "Back to focus in 45 s" || u.bg.moodNow == moodDrift {
		t.Fatalf("on its own: %q %q, clock line %q, mood %v", d.phase.Text, d.countdown.Text, d.stateFg.Text, u.bg.moodNow)
	}
}

// Stats: how long coming back took, on average and break by break.
func TestStatsComingBackFromBreaks(t *testing.T) {
	u, st := newTestUIStore(t)
	day := stats.StartOfDay(time.Now())
	at := func(h, m, s int) time.Time {
		return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second)
	}
	for _, r := range []model.BreakReturn{
		{Break: model.PhaseShortBreak, EndedAt: at(9, 0, 0), ClosedAt: at(9, 3, 30), Outcome: model.ReturnStarted},
		{Break: model.PhaseShortBreak, EndedAt: at(10, 0, 0), ClosedAt: at(10, 1, 0), Outcome: model.ReturnAuto},
		{Break: model.PhaseLongBreak, EndedAt: at(11, 0, 0), ClosedAt: at(11, 4, 0), Outcome: model.ReturnDone},
	} {
		if err := st.RecordBreakReturn(r); err != nil {
			t.Fatal(err)
		}
	}
	u.Show()
	u.showPage(pageStats)
	c := u.stats.returns
	if want := "Back from a break in 2m 15s on average (2 breaks); the longest wait was 3m 30s. Done for now after 1 break."; c.head.Text != want {
		t.Fatalf("summary %q", c.head.Text)
	}
	var lines []string
	for _, o := range c.list.Objects {
		lines = append(lines, o.(*widget.Label).Text)
	}
	if len(lines) != 3 || !strings.HasSuffix(lines[0], "11:00 · Long break · Done for now after 4m") ||
		!strings.HasSuffix(lines[1], "10:00 · Short break · focus started on its own after 1m") ||
		!strings.HasSuffix(lines[2], "09:00 · Short break · back in 3m 30s") {
		t.Fatalf("breaks %q", lines)
	}
}
