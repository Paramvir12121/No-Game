package app

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
	"nogame/internal/system"
)

// tune sets the protection's tuning (the env starts with all of it off).
func tune(t *testing.T, e *env, f func(*model.Settings)) {
	t.Helper()
	st := e.s.Settings()
	f(&st)
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

// A block at 10:30 (the env's clock says 09:59).
func (e *env) upcoming(t *testing.T, strict bool) model.Schedule {
	t.Helper()
	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Work", DaysMask: model.AllDays, StartMin: 10*60 + 30, EndMin: 12 * 60,
		BlockListID: e.games(t).ID, Enabled: true, Strict: strict}, "")
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

// The set to type grows with bigger steps and each unlock that day, up to
// the most; typing it wrong makes a new one.
func TestChallenge(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen, st.ChallengeMaxLen = 20, 50 })
	pause := e.s.NewChallenge(ActPause)
	if len(pause.Text) != 20 || pause.Password || pause.Reason {
		t.Fatalf("pause: %+v", pause)
	}
	if strings.ContainsAny(pause.Text, "0O1lI") {
		t.Fatalf("look-alikes in %q", pause.Text)
	}
	if q := e.s.NewChallenge(ActQuit); len(q.Text) != 40 {
		t.Fatalf("quit: %d characters, want twice as many", len(q.Text))
	}
	ch := e.s.NewChallenge(ActPause)
	// The last character typed wrong: 0 is never in a set (a look-alike).
	if _, err := e.s.Unlock(ActPause, "", ch.Text[:19]+"0", "", ""); !errors.Is(err, ErrMistyped) {
		t.Fatalf("mistyped: %v", err)
	}
	if _, err := e.s.Unlock(ActPause, "", ch.Text, "", ""); !errors.Is(err, ErrMistyped) {
		t.Fatal("the old set is gone once mistyped")
	}
	ch = e.s.NewChallenge(ActPause)
	spaced := ch.Text[:5] + " " + ch.Text[5:] // typed in groups
	tok, err := e.s.Unlock(ActPause, "Pause 10 min", spaced, "", "")
	if err != nil || tok == "" {
		t.Fatalf("typed right: %v", err)
	}
	// One unlock today: the next set is half as long again.
	if ch := e.s.NewChallenge(ActPause); len(ch.Text) != 30 || ch.Today != 1 {
		t.Fatalf("after one unlock: %d characters", len(ch.Text))
	}
	for i := 0; i < 5; i++ {
		ch := e.s.NewChallenge(ActPause)
		e.s.Unlock(ActPause, "", ch.Text, "", "")
	}
	if ch := e.s.NewChallenge(ActPause); len(ch.Text) != 50 {
		t.Fatalf("capped at the most: %d", len(ch.Text))
	}
	us, _ := e.s.Unlocks(e.now.Add(-time.Hour))
	if len(us) != 6 || us[len(us)-1].Label != "Pause 10 min" {
		t.Fatalf("recorded: %+v", us)
	}
}

// A token is for one kind of action, for a couple of minutes.
func TestUnlockToken(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen = 10 })
	e.s.StartManualFocus(e.games(t).ID, 60, "", false)
	tok := e.unlockFor(t, ActPause)
	if err := e.s.StopManualFocus(tok); !errors.Is(err, ErrUnlock) {
		t.Fatalf("a pause token stopping Focus now: %v", err)
	}
	e.now = e.now.Add(3 * time.Minute)
	if err := e.s.PauseAll(5, tok); !errors.Is(err, ErrUnlock) {
		t.Fatalf("an old token: %v", err)
	}
	if err := e.s.PauseAll(5, e.unlockFor(t, ActPause)); err != nil {
		t.Fatal(err)
	}
}

// Wrong passwords lock unlocking for longer and longer; a reason has to
// have enough words.
func TestUnlockPasswordAndReason(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password, st.RequireReason, st.ReasonMinWords = "1234", true, 3 })
	if !e.s.Settings().RequirePassword {
		t.Fatal("setting a password turns on asking for it")
	}
	try := func(pw, reason string) error {
		ch := e.s.NewChallenge(ActQuit)
		_, err := e.s.Unlock(ActQuit, "", ch.Text, pw, reason)
		return err
	}
	if err := try("1234", "just because"); err == nil {
		t.Fatal("a two-word reason")
	}
	for i := 0; i < 2; i++ {
		if err := try("nope", "the end of the day"); !errors.Is(err, ErrPassword) {
			t.Fatalf("wrong password %d: %v", i+1, err)
		}
	}
	var lock *LockedError
	if err := try("nope", "the end of the day"); !errors.As(err, &lock) || lock.Until.Sub(e.now) != 30*time.Second {
		t.Fatalf("third wrong password: %v", err)
	}
	if err := try("1234", "the end of the day"); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked, even with the password: %v", err)
	}
	e.now = e.now.Add(31 * time.Second)
	if err := try("nope", "the end of the day"); !errors.As(err, &lock) || lock.Until.Sub(e.now) != 2*time.Minute {
		t.Fatalf("fourth: %v", err)
	}
	e.now = e.now.Add(2*time.Minute + time.Second)
	if err := try("1234", "the end of the day"); err != nil {
		t.Fatal(err)
	}
}

// A block about to start is protected: skipping it is a pause (an unlock,
// the budget), weakening it waits, and quitting before a strict one is
// refused.
func TestBlockAboutToStart(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) {
		st.ChallengeLen, st.ProtectLeadMin, st.CoolOffMin, st.StrictCoolOffMin = 10, 60, 15, 24*60
	})
	sc := e.upcoming(t, false)
	if err := e.s.SkipScheduleToday(sc.ID, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("skip at 9:59 for 10:30: %v", err)
	}
	off := sc
	off.Enabled = false
	if _, err := e.s.SaveSchedule(off, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("turning it off: %v", err)
	}
	var q *Queued
	if _, err := e.s.SaveSchedule(off, e.unlockFor(t, ActChange)); !errors.As(err, &q) || !q.Due.Equal(e.now.Add(15*time.Minute)) {
		t.Fatalf("waits 15 min: %v", err)
	}
	if got, _ := e.s.schedule(sc.ID); !got.Enabled {
		t.Fatal("changed before its time")
	}
	ps := e.s.PendingChanges()
	if len(ps) != 1 || ps[0].Label != "Weaken Work" {
		t.Fatalf("pending: %+v", ps)
	}
	e.now = e.now.Add(15 * time.Minute)
	e.s.applyDue(e.now)
	if got, _ := e.s.schedule(sc.ID); got.Enabled || len(e.s.PendingChanges()) != 0 {
		t.Fatal("not made when due")
	}

	// A strict one can't be weakened at all now, nor the app quit.
	e.now = time.Date(2026, 10, 7, 9, 59, 0, 0, time.Local)
	strict := e.upcoming(t, true)
	if err := e.s.CanQuit(e.unlockFor(t, ActQuit)); !errors.Is(err, ErrStrict) {
		t.Fatalf("quit before a strict block: %v", err)
	}
	if err := e.s.DeleteSchedule(strict.ID, e.unlockFor(t, ActChange)); !errors.Is(err, ErrStrict) {
		t.Fatalf("delete a strict block about to start: %v", err)
	}
	if err := e.s.SkipScheduleToday(strict.ID, e.unlockFor(t, ActSkip)); !errors.Is(err, ErrStrict) {
		t.Fatalf("skip a strict block: %v", err)
	}
	// Far from its start, weakening it waits a day; and when due while the
	// block is on, it waits on until the block ends.
	e.now = time.Date(2026, 10, 7, 13, 0, 0, 0, time.Local)
	if err := e.s.DeleteSchedule(strict.ID, e.unlockFor(t, ActChange)); !errors.As(err, &q) || !q.Due.Equal(e.now.Add(24*time.Hour)) {
		t.Fatalf("delete a strict block later: %v", err)
	}
	e.now = time.Date(2026, 10, 8, 13, 0, 0, 0, time.Local) // due, but not protected now
	e.s.applyDue(e.now)
	if _, ok := e.s.schedule(strict.ID); ok {
		t.Fatal("not deleted when due")
	}
}

// Due while a strict block is on: it waits until the block ends.
func TestPendingHeldByAStrictBlock(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin, st.StrictCoolOffMin = 0, 60 })
	sc := e.upcoming(t, true) // 10:30–12:00
	if err := e.s.DeleteSchedule(sc.ID, ""); !errors.Is(err, ErrQueued) {
		t.Fatalf("waits an hour: %v", err)
	}
	e.now = time.Date(2026, 10, 6, 11, 0, 0, 0, time.Local) // due, in the block
	e.s.applyDue(e.now)
	if _, ok := e.s.schedule(sc.ID); !ok {
		t.Fatal("deleted during the strict block")
	}
	e.now = time.Date(2026, 10, 6, 12, 1, 0, 0, time.Local)
	e.s.applyDue(e.now)
	if _, ok := e.s.schedule(sc.ID); ok {
		t.Fatal("not deleted after the block")
	}
}

// Pausing a block doesn't open the way to deleting it: a paused block is
// protected too.
func TestPausedBlockStaysProtected(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen, st.CoolOffMin = 10, 15 })
	e.now = time.Date(2026, 10, 6, 10, 45, 0, 0, time.Local)
	sc := e.upcoming(t, false) // on now
	if err := e.s.PauseAll(10, e.unlockFor(t, ActPause)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteSchedule(sc.ID, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("delete while paused: %v", err)
	}
	g := e.games(t)
	g.Rules = nil
	if _, err := e.s.SaveBlockList(g, e.unlockFor(t, ActChange)); !errors.Is(err, ErrQueued) {
		t.Fatalf("emptying its list while paused: %v", err)
	}
	if l, _ := e.s.BlockList(g.ID); len(l.Rules) == 0 {
		t.Fatal("emptied at once")
	}
	// Cancelling keeps the list.
	if err := e.s.CancelPending(e.s.PendingChanges()[0].ID); err != nil || len(e.s.PendingChanges()) != 0 {
		t.Fatal(err)
	}
}

// Loosening the protection itself needs an unlock and waits; limits wait
// for the next day; stricter changes and the tuning apply at once.
func TestProtectionSettingsWait(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) {
		st.Password, st.ChallengeLen, st.StrictCoolOffMin, st.CoolOffMin, st.LimitsNextDay = "1234", 10, 24*60, 15, true
		st.DailyOverrideBudget = 2
	})
	st := e.s.Settings()
	st.Password = ""
	st.DailyOverrideBudget = 5
	st.FocusMin = 50 // not protection: now
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("without an unlock: %v", err)
	}
	var q *Queued
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); !errors.As(err, &q) || q.More != 1 {
		t.Fatalf("waits: %v", err)
	}
	got := e.s.Settings()
	if got.Password != "1234" || got.DailyOverrideBudget != 2 || got.FocusMin != 50 {
		t.Fatalf("now: %+v", got)
	}
	ps := e.s.PendingChanges()
	if len(ps) != 2 || ps[0].Key != "daily_override_budget" || !ps[0].DueAt.Equal(tomorrow(e.now)) ||
		ps[1].Key != "password" || !ps[1].DueAt.Equal(e.now.Add(24*time.Hour)) {
		t.Fatalf("pending: %+v", ps)
	}
	e.now = tomorrow(e.now)
	e.s.applyDue(e.now)
	if got := e.s.Settings(); got.DailyOverrideBudget != 5 || got.Password != "1234" {
		t.Fatalf("next day: %+v", got)
	}
	// Setting it back cancels what waits for it.
	st = e.s.Settings()
	st.Password = "1234"
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if len(e.s.PendingChanges()) != 1 {
		t.Fatal("unchanged settings don't cancel")
	}
	st.Password = "5678"
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); !errors.Is(err, ErrQueued) {
		t.Fatal(err)
	}
	if ps := e.s.PendingChanges(); len(ps) != 1 || ps[0].Label != "Change the password" {
		t.Fatalf("a newer change replaces the older: %+v", ps)
	}
	// Turning the watchdog off waits; while a strict block is protected,
	// it is refused.
	e.upcoming(t, true)
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin = 24 * 60 })
	st = e.s.Settings()
	st.Watchdog = false
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); !errors.Is(err, ErrStrict) {
		t.Fatalf("watchdog off before a strict block: %v", err)
	}
}

// The clock guard takes a jump of the clock out, and carries it on after a
// restart in the same Windows session.
func TestClockGuard(t *testing.T) {
	wall := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	up := time.Hour
	c := &clockGuard{wall: func() time.Time { return wall }, uptime: func() time.Duration { return up }}
	c.resume(clockState{}, true)
	c.check()
	wall, up = wall.Add(time.Minute), up+time.Minute
	if c.check() != 0 || !c.now().Equal(wall) {
		t.Fatal("time going on isn't a jump")
	}
	wall = wall.Add(3 * time.Hour) // set forward
	if c.check() != 3*time.Hour || !c.now().Equal(wall.Add(-3*time.Hour)) {
		t.Fatalf("jump: now %v", c.now())
	}
	wall, up = wall.Add(10*time.Minute), up+10*time.Minute
	if c.check() != 0 || !c.now().Equal(time.Date(2026, 10, 6, 10, 11, 0, 0, time.Local)) {
		t.Fatalf("after: %v", c.now())
	}
	// A restart in the same session keeps the skew; a new session drops it.
	saved := c.state()
	c2 := &clockGuard{wall: func() time.Time { return wall }, uptime: func() time.Duration { return up + time.Minute }}
	wall = wall.Add(time.Minute)
	c2.resume(saved, true)
	c2.check()
	if !c2.now().Equal(time.Date(2026, 10, 6, 10, 12, 0, 0, time.Local)) {
		t.Fatalf("after a restart: %v", c2.now())
	}
	c3 := &clockGuard{wall: func() time.Time { return wall }, uptime: func() time.Duration { return time.Minute }}
	c3.resume(saved, true)
	c3.check()
	if !c3.now().Equal(wall) {
		t.Fatal("a new Windows session keeps the clock")
	}
	// Off: no guarding.
	c.setOn(false)
	wall = wall.Add(time.Hour)
	c.check()
	if !c.now().Equal(wall) {
		t.Fatal("off still guards")
	}
}

// Skipping a block today doesn't open the way to deleting it: it stays
// protected until it would have ended.
func TestSkippedBlockStaysProtected(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.CoolOffMin = 15 })
	e.now = time.Date(2026, 10, 6, 10, 45, 0, 0, time.Local)
	sc := e.upcoming(t, false) // on now, until 12:00
	if err := e.s.SkipScheduleToday(sc.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteSchedule(sc.ID, ""); !errors.Is(err, ErrQueued) {
		t.Fatalf("delete after skipping it: %v", err)
	}
	e.s.CancelPending(e.s.PendingChanges()[0].ID)
	e.now = time.Date(2026, 10, 6, 12, 1, 0, 0, time.Local)
	if err := e.s.DeleteSchedule(sc.ID, ""); err != nil {
		t.Fatalf("delete once it would have ended: %v", err)
	}
}

// A change to a block that waits doesn't undo a "Skip today" made
// meanwhile.
func TestPendingSaveKeepsASkip(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.CoolOffMin = 15 })
	e.now = time.Date(2026, 10, 6, 10, 45, 0, 0, time.Local)
	sc := e.upcoming(t, false)
	shorter := sc
	shorter.EndMin = 11 * 60
	if _, err := e.s.SaveSchedule(shorter, ""); !errors.Is(err, ErrQueued) {
		t.Fatalf("shorter while on: %v", err)
	}
	e.now = e.now.Add(time.Minute)
	if err := e.s.SkipScheduleToday(sc.ID, ""); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(15 * time.Minute)
	e.s.applyDue(e.now)
	got, _ := e.s.schedule(sc.ID)
	if got.EndMin != 11*60 || !slices.Contains(got.Exceptions, "2026-10-06") || got.SkippedAt["2026-10-06"].IsZero() {
		t.Fatalf("after the change: %+v", got)
	}
}

// A change cancelled while it was due isn't made.
func TestCancelledChangeIsNotMade(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin, st.CoolOffMin = 60, 15 })
	sc := e.upcoming(t, false)
	if err := e.s.DeleteSchedule(sc.ID, ""); !errors.Is(err, ErrQueued) {
		t.Fatal(err)
	}
	// The loop read the list before the cancel came.
	p := e.s.PendingChanges()[0]
	e.s.st.DeletePending(p.ID)
	e.now = e.now.Add(15 * time.Minute)
	e.s.applyDue(e.now) // the list it holds still has the change
	if _, ok := e.s.schedule(sc.ID); !ok {
		t.Fatal("deleted after cancelling")
	}
	// And the other way: cancelling one already made says so.
	if err := e.s.DeleteSchedule(sc.ID, ""); !errors.Is(err, ErrQueued) {
		t.Fatal(err)
	}
	p = e.s.PendingChanges()[0]
	e.now = e.now.Add(15 * time.Minute)
	e.s.applyDue(e.now)
	if err := e.s.CancelPending(p.ID); !errors.Is(err, ErrAlreadyMade) {
		t.Fatalf("cancel after it was made: %v", err)
	}
}

// Pausing blocking while a focus session blocks doesn't make its blocking
// weaker to change, nor the session free to stop.
func TestPausedFocusStaysGuarded(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen, st.CoolOffMin = 10, 15 })
	st := e.s.Settings()
	st.FocusBlockListID = e.games(t).ID
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	e.s.FocusStart(0)
	if err := e.s.PauseAll(10, e.unlockFor(t, ActPause)); err != nil {
		t.Fatal(err)
	}
	if !e.s.focusBlocking() {
		t.Fatal("paused focus isn't blocking")
	}
	st = e.s.Settings()
	st.FocusBlockListID = 0
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("no list while paused: %v", err)
	}
	if err := e.s.FocusStop("", ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("stop while paused: %v", err)
	}
}

// Turning the watchdog off, asked for before a strict block, waits on
// while it's protected.
func TestSystemSettingHeldByAStrictBlock(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.CoolOffMin = 15 })
	st := e.s.Settings()
	st.Watchdog = false
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrQueued) {
		t.Fatal(err)
	}
	e.upcoming(t, true) // 10:30
	e.now = time.Date(2026, 10, 6, 10, 40, 0, 0, time.Local)
	e.s.applyDue(e.now)
	if !e.s.Settings().Watchdog {
		t.Fatal("turned off during a strict block")
	}
	e.now = time.Date(2026, 10, 6, 12, 1, 0, 0, time.Local)
	e.s.applyDue(e.now)
	if e.s.Settings().Watchdog {
		t.Fatal("not turned off after the block")
	}
}

// A restart of Windows drops the skew even when the uptime has grown past
// the saved one (Fast Startup, a long session before): the boot ID tells.
func TestClockGuardNewBoot(t *testing.T) {
	wall := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	boot := uint32(7)
	c := &clockGuard{wall: func() time.Time { return wall }, uptime: func() time.Duration { return time.Hour },
		boot: func() (uint32, bool) { return boot, true }}
	saved := clockState{Wall: wall.Add(-time.Hour), Up: time.Minute, Skew: time.Hour, Boot: 7}
	c.resume(saved, true)
	if c.now().Equal(wall) {
		t.Fatal("same boot: the skew carries on")
	}
	boot = 8
	c2 := &clockGuard{wall: func() time.Time { return wall }, uptime: func() time.Duration { return time.Hour },
		boot: func() (uint32, bool) { return boot, true }}
	c2.resume(saved, true)
	if !c2.now().Equal(wall) {
		t.Fatal("a new boot keeps the skew")
	}
	if c2.state().Boot != 8 {
		t.Fatal("the boot ID isn't saved")
	}
}

// Off Windows the uptime is the process's own, so a record from an earlier
// run of the app can't be checked against it: each run starts afresh, and
// the time the app was closed isn't taken for a change of the clock.
func TestClockGuardEachRunOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows' uptime is the system's")
	}
	id, ok := system.BootID()
	if !ok || id == 0 {
		t.Fatalf("this run's ID: %v %v", id, ok)
	}
	c := newClockGuard()
	c.resume(clockState{Wall: time.Now().Add(-3 * time.Hour), Up: 0, Boot: id + 2}, true) // closed 3 hours ago
	if jump := c.check(); jump != 0 || time.Since(c.now()).Abs() > time.Minute {
		t.Fatalf("the 3 hours closed taken for a change of the clock: jump %v, now %v", jump, c.now())
	}
}

// Outside the running app (the uninstall check, a restore at start-up) the
// time is the clock guard's too: a jump of the clock is taken out.
func TestGuardedNowOutsideTheApp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	wall := time.Date(2026, 10, 6, 18, 0, 0, 0, time.Local) // set 3 h forward at 15:00 (real)
	saved := clockState{Wall: wall.Add(-time.Hour), Up: 5 * time.Hour, Skew: 3 * time.Hour, Boot: 7}
	if err := st.SetJSON(kvClock, saved); err != nil {
		t.Fatal(err)
	}
	st.Close()
	guard := func() *clockGuard {
		return &clockGuard{wall: func() time.Time { return wall }, uptime: func() time.Duration { return 6 * time.Hour },
			boot: func() (uint32, bool) { return 7, true }}
	}
	if got := guardedNow(path, guard()); !got.Equal(wall.Add(-3 * time.Hour)) {
		t.Fatalf("guarded: %v, want %v", got, wall.Add(-3*time.Hour))
	}
	// The guard off: the clock.
	st, _ = store.Open(path)
	set, _ := st.Settings()
	set.ClockGuard = false
	st.SaveSettings(set)
	st.Close()
	if got := guardedNow(path, guard()); !got.Equal(wall) {
		t.Fatalf("guard off: %v", got)
	}
	// No database: the clock.
	if got := guardedNow(filepath.Join(t.TempDir(), "none.db"), guard()); !got.Equal(wall) {
		t.Fatalf("no database: %v", got)
	}
}
