package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
)

// protect sets a password that is needed while blocking, with a budget.
func protect(t *testing.T, e *env) {
	t.Helper()
	st := e.s.Settings()
	st.Password, st.RequirePassword, st.DailyOverrideBudget = "1234", true, 1
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

// The timer's buttons don't get around the password: a paused focus phase
// keeps blocking, and stopping or skipping one that blocks needs the
// password, as stopping "Focus now" does.
func TestTimerButtonsDontBypassThePassword(t *testing.T) {
	e := newEnv(t)
	protect(t, e)
	e.s.FocusStart(0)
	if e.s.Policy().Empty() || !e.s.FrictionOn() {
		t.Fatal("a focus session blocks and needs the password")
	}

	e.s.FocusPause()
	if e.s.Policy().Empty() {
		t.Fatal("pausing the timer must not stop the blocking")
	}
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 77, Exe: "steam.exe"}})
	e.s.enf.Tick()
	if e.fake.Alive(77) {
		t.Fatal("a game must still be closed while the timer is paused")
	}
	if err := e.s.CanQuit(""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("quitting while paused needs the password: %v", err)
	}
	e.s.FocusResume()

	for name, end := range map[string]func(pw string) error{
		"stop": func(pw string) error { return e.s.FocusStop("phone", pw) },
		"skip": e.s.FocusSkip,
	} {
		if err := end(""); !errors.Is(err, ErrUnlock) {
			t.Fatalf("%s without the password: %v", name, err)
		}
		if !e.s.Focus().Running() {
			t.Fatalf("%s without the password must leave the session running", name)
		}
	}
	if err := e.s.FocusStop("phone", e.unlockFor(t, ActStopSession)); err != nil || e.s.Focus().Active() {
		t.Fatalf("stop with the password: %v", err)
	}

	// Without a password set, or when nothing blocks, the buttons just work.
	e2 := newEnv(t)
	e2.s.FocusStart(0)
	if err := e2.s.FocusSkip(""); err != nil {
		t.Fatalf("no password set: %v", err)
	}
}

// Importing a No-Game-Python config while blocking needs the current
// password (it replaces it), and saves the imported one only then.
func TestImportNeedsThePasswordWhileBlocking(t *testing.T) {
	e := newEnv(t)
	protect(t, e)
	g := e.games(t)
	if err := e.s.StartManualFocus(g.ID, 120, "", false); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "config.json")
	cfg := `{"settings":{"enforcement":{"override_password":"mine","require_password_for_override":false}},"schedules":[]}`
	if err := os.WriteFile(p, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ImportPython(p, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("import while blocking without the password: %v", err)
	}
	if st := e.s.Settings(); st.Password != "1234" || !st.RequirePassword || !e.s.FrictionOn() {
		t.Fatalf("the password must be unchanged: %+v", st)
	}
	if err := e.s.StopManualFocus(""); !errors.Is(err, ErrUnlock) {
		t.Fatal("blocking still needs the password")
	}

	// With an unlock it imports, but keeps the password set: changing it
	// waits (see SaveSettings).
	res, err := e.s.ImportPython(p, e.unlockFor(t, ActRestore))
	if err != nil || res.PasswordImported {
		t.Fatalf("import with the password: %+v, %v", res, err)
	}
	if st := e.s.Settings(); st.Password != "1234" || !st.RequirePassword {
		t.Fatalf("the password set must stay: %+v", st)
	}
}

// Quitting doesn't hang when the engine is stuck in a call to a program
// that is "Not responding"; the proxy setting is restored first.
func TestShutdownWhenAProgramHangs(t *testing.T) {
	e := newEnv(t)
	st := e.s.Settings()
	st.FocusAction = model.ActionMinimize
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	e.fake.Hang = make(chan struct{})
	defer close(e.fake.Hang)
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 50, Exe: "steam.exe"}, Windows: 1})
	old := shutdownWait
	shutdownWait = 300 * time.Millisecond
	defer func() { shutdownWait = old }()

	e.s.Start()
	e.s.FocusStart(0)
	for deadline := time.Now().Add(3 * time.Second); e.fake.Hung() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the enforcer never tried to minimize the game")
		}
	}
	start := time.Now()
	e.s.Shutdown()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Shutdown took %v with a hung program", d)
	}
}

// A config whose schedule blocks right now still imports in one go (its
// password isn't asked for again halfway, which would import it twice).
func TestImportWithAScheduleBlockingNow(t *testing.T) {
	e := newEnv(t)
	protect(t, e) // a password, but nothing blocking yet
	p := filepath.Join(t.TempDir(), "config.json")
	cfg := `{"settings":{"enforcement":{"override_password":"mine"}},
	 "schedules":[{"id":"s","title":"Now","active":"true","startTime":"00:00","endTime":"23:59",
	  "daysOfWeek":[0,1,2,3,4,5,6],"blockedApps":["steam.exe"]}]}`
	if err := os.WriteFile(p, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ImportPython(p, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("import without an unlock: %v", err)
	}
	res, err := e.s.ImportPython(p, e.unlockFor(t, ActRestore))
	if err != nil || res.Schedules != 1 || res.PasswordImported {
		t.Fatalf("import: %+v, %v", res, err)
	}
	if e.s.Policy().Empty() || e.s.Settings().Password != "1234" {
		t.Fatal("the schedule blocks, and the password set stays")
	}
	if n := len(e.s.Schedules()); n != 1 {
		t.Fatalf("%d schedules after one import", n)
	}
}

// A running "Focus now" can't be swapped for a weaker one (shorter, a
// weaker action, another list) without the password that stopping it
// needs; a stronger one is fine.
func TestReplacingFocusNowWithAWeakerOneNeedsThePassword(t *testing.T) {
	e := newEnv(t)
	protect(t, e)
	g := e.games(t)
	other, err := e.s.SaveBlockList(model.BlockList{Name: "Social", Rules: []model.BlockRule{{Value: "discord.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartManualFocus(g.ID, 120, model.ActionMinimize, false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		list    int64
		minutes int
		action  model.Action
	}{
		{g.ID, 1, model.ActionMinimize},
		{g.ID, 120, model.ActionNotify},
		{other.ID, 120, model.ActionMinimize},
	} {
		if err := e.s.StartManualFocus(c.list, c.minutes, c.action, false); !errors.Is(err, ErrWeakerFocusNow) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if m, _ := e.s.ManualFocus(); m.Action != model.ActionMinimize || m.Until.Sub(e.now) != 2*time.Hour || m.ListID != g.ID {
		t.Fatalf("the running block must be unchanged: %+v", m)
	}
	if err := e.s.StartManualFocus(g.ID, 180, model.ActionTerminate, false); err != nil {
		t.Fatalf("a stronger block: %v", err)
	}
}

// A pause of a "Focus now" or of a timer session ends with that session:
// the next one blocks.
func TestPauseEndsWithItsSession(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	if err := e.s.StartManualFocus(g.ID, 60, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	if err := e.s.PauseAll(30, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StopManualFocus(""); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(5 * time.Minute)
	if err := e.s.StartManualFocus(g.ID, 60, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	if pol := e.s.Policy(); len(pol.Active) != 1 || len(pol.Overridden) != 0 {
		t.Fatalf("the new Focus now should block: active %+v, paused %+v", pol.Active, pol.Overridden)
	}
	e.s.StopManualFocus("")

	// The same for the timer: a pause taken in one session doesn't carry
	// over to the next.
	e.s.FocusStart(0)
	if err := e.s.PauseAll(30, ""); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(25 * time.Minute)
	e.s.timer.Tick() // the break starts on its own
	e.s.FocusStartNow(-1)
	if pol := e.s.Policy(); len(pol.Active) != 1 || len(pol.Overridden) != 0 {
		t.Fatalf("the next session should block: active %+v, paused %+v", pol.Active, pol.Overridden)
	}
}

// Skipping a schedule that is blocking right now is a pause: it needs
// overrides to be allowed and uses one of the day's pauses.
func TestSkippingAnActiveScheduleIsAPause(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	st := e.s.Settings()
	st.DailyOverrideBudget = 1
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	mk := func(title string) model.Schedule {
		sc, err := e.s.SaveSchedule(model.Schedule{Title: title, DaysMask: model.AllDays, StartMin: 600, EndMin: 720, BlockListID: g.ID, Enabled: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	a, b, c := mk("A"), mk("B"), mk("C")
	e.now = e.now.Add(2 * time.Minute) // 10:01, all three blocking
	if err := e.s.SkipScheduleToday(a.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SkipScheduleToday(b.ID, ""); !errors.Is(err, ErrBudget) {
		t.Fatalf("second skip with a budget of 1: %v", err)
	}
	st = e.s.Settings()
	st.AllowOverrides, st.DailyOverrideBudget = false, 0
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SkipScheduleToday(c.ID, ""); !errors.Is(err, ErrNoOverrides) {
		t.Fatalf("skip with overrides off: %v", err)
	}
	// A block that isn't on yet is a pause too, when skipped.
	e.now = e.now.Add(-time.Hour)
	if err := e.s.SkipScheduleToday(c.ID, ""); !errors.Is(err, ErrNoOverrides) {
		t.Fatalf("skipping a later block with overrides off: %v", err)
	}
}

// A list's status says which blocks use it now and what taking rules off
// it would take, as saving it decides.
func TestListStatus(t *testing.T) {
	e := newEnv(t) // Tuesday 09:59
	protect(t, e)
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin, st.CoolOffMin, st.StrictCoolOffMin = 45, 15, 60 })
	g := e.games(t)
	other, err := e.s.SaveBlockList(model.BlockList{Name: "Other", Rules: []model.BlockRule{{Value: "x.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if st := e.s.ListStatus(other.ID); len(st.On)+len(st.Paused)+len(st.Soon) != 0 || st.Wait != 0 || st.Unlock || st.Refused {
		t.Fatalf("a list nothing uses: %+v", st)
	}

	e.upcoming(t, false) // Work, 10:30 to 12:00
	st := e.s.ListStatus(g.ID)
	if len(st.On) != 0 || len(st.Soon) != 1 || st.Soon[0].Title != "Work" || st.Soon[0].Start.Hour() != 10 || st.Soon[0].Start.Minute() != 30 {
		t.Fatalf("starting soon: %+v", st)
	}
	if st.Wait != 15*time.Minute || !st.Unlock || st.Refused {
		t.Fatalf("protected before it starts: %+v", st)
	}

	e.now = e.now.Add(35 * time.Minute) // 10:34
	st = e.s.ListStatus(g.ID)
	if len(st.On) != 1 || st.On[0].Title != "Work" || st.On[0].Until.Hour() != 12 || len(st.Soon) != 0 {
		t.Fatalf("on: %+v", st)
	}
	// As saving decides: taking a rule off waits.
	g.Rules = g.Rules[1:]
	if _, err := e.s.SaveBlockList(g, e.unlockFor(t, ActChange)); !errors.Is(err, ErrQueued) {
		t.Fatalf("taking a rule off should wait: %v", err)
	}

	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Exam", DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 11 * 60,
		BlockListID: other.ID, Enabled: true, Strict: true}, "")
	if err != nil || !sc.Strict {
		t.Fatal(err)
	}
	if st := e.s.ListStatus(other.ID); !st.Refused || len(st.On) != 1 {
		t.Fatalf("a strict block on: %+v", st)
	}
}
