package app

import (
	"errors"
	"testing"
	"time"

	"nogame/internal/model"
)

// level sets the restriction level (the env starts at Custom with all of
// it off, so any level is a tightening).
func level(t *testing.T, e *env, l string, f func(*model.Settings)) {
	t.Helper()
	tune(t, e, func(st *model.Settings) {
		st.ProtectionLevel = l
		if f != nil {
			f(st)
		}
	})
	if got := e.s.Settings().ProtectionLevel; got != l {
		t.Fatalf("level %q, want %q", got, l)
	}
}

// At Wait an unlock counts down first, on the service's clock: asking
// before it is over is refused, however the answer is sent. A new set
// (a wrong character) doesn't start it again; a new unlock does.
func TestWaitLevelCountsDown(t *testing.T) {
	e := newEnv(t)
	level(t, e, model.LevelWait, func(st *model.Settings) { st.WaitSec = 20 })
	if !e.s.FrictionOn() {
		t.Fatal("Wait asks for an unlock")
	}
	ch := e.s.NewChallenge(ActPause)
	if ch.Text != "" || ch.Password || ch.Reason || ch.Wait != 20*time.Second || !ch.Ready.Equal(e.now.Add(20*time.Second)) {
		t.Fatalf("challenge %+v", ch)
	}
	if _, err := e.s.Unlock(ActPause, "", "", "", ""); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("at once: %v", err)
	}
	e.now = e.now.Add(15 * time.Second)
	if c := e.s.NewSet(ActPause); !c.Ready.Equal(ch.Ready) {
		t.Fatalf("a new set moved the countdown to %v", c.Ready)
	}
	var we *WaitError
	if _, err := e.s.Unlock(ActPause, "", "", "", ""); !errors.As(err, &we) || !we.Until.Equal(ch.Ready) {
		t.Fatalf("5 s early: %v", err)
	}
	e.now = e.now.Add(5 * time.Second)
	tok, err := e.s.Unlock(ActPause, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.proof(tok, ActPause); err != nil {
		t.Fatal(err)
	}
	// Used: the next one counts down again, and one for another action
	// doesn't count for it.
	if _, err := e.s.Unlock(ActPause, "", "", "", ""); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("a used countdown: %v", err)
	}
	e.s.NewChallenge(ActQuit)
	e.now = e.now.Add(time.Minute)
	if _, err := e.s.Unlock(ActPause, "", "", "", ""); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("another action's countdown: %v", err)
	}
}

// Wait asks for the password too when it is ticked; Strict always does,
// with the characters to type and no reason; Password only asks it alone.
// Both need a password set.
func TestLevelsAsk(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelWait, func(st *model.Settings) { st.RequirePassword = true })
	if ch := e.s.NewChallenge(ActQuit); !ch.Password || ch.Text != "" || ch.Wait == 0 {
		t.Fatalf("Wait with the password: %+v", ch)
	}
	level(t, e, model.LevelStrict, nil)
	ch := e.s.NewChallenge(ActPause)
	if !ch.Password || ch.Reason || len(ch.Text) != model.StrictChallengeLen || ch.Wait != 0 {
		t.Fatalf("Strict: %+v", ch)
	}
	if _, err := e.s.Unlock(ActPause, "", ch.Text, "1234", ""); err != nil {
		t.Fatalf("Strict asks no reason: %v", err)
	}

	e = newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelPassword, nil)
	if ch := e.s.NewChallenge(ActPause); !ch.Password || ch.Text != "" || ch.Wait != 0 || ch.Reason || ch.Timer || ch.Level != model.LevelPassword {
		t.Fatalf("Password only: %+v", ch)
	}

	e = newEnv(t)
	for _, l := range []string{model.LevelPassword, model.LevelStrict} {
		if err := e.s.SaveSettings(func() model.Settings { st := e.s.Settings(); st.ProtectionLevel = l; return st }(), ""); !errors.Is(err, ErrNeedPassword) {
			t.Fatalf("%s with no password: %v", l, err)
		}
	}
	// Set with it, the password goes with Strict.
	st := e.s.Settings()
	st.ProtectionLevel, st.Password = model.LevelStrict, "1234"
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if st := e.s.Settings(); !st.RequirePassword || st.ChallengeLen != model.StrictChallengeLen {
		t.Fatalf("Strict: %+v", st)
	}
}

// Raising the level is made at once with no unlock; lowering it takes an
// unlock of the level there is, then is made at once too, all it sets
// going with it.
func TestLoweringTheLevel(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelStrict, nil)
	st := e.s.Settings()
	st.ProtectionLevel = model.LevelWait
	if c := e.s.CostOf(st); !c.Unlock || c.Err != nil {
		t.Fatalf("cost of Wait: %+v", c)
	}
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("no unlock: %v", err)
	}
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatalf("lowered: %v", err)
	}
	got := e.s.Settings()
	if got.ProtectionLevel != model.LevelWait || got.ChallengeLen != 0 || !got.RequirePassword || len(e.s.PendingChanges()) != 0 {
		t.Fatalf("Wait at once: %+v, waiting %+v", got, e.s.PendingChanges())
	}
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelPassword
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatalf("lowered to Password only: %v", err)
	}
	if got := e.s.Settings(); got.ProtectionLevel != model.LevelPassword || !got.RequirePassword || got.StrictCoolOffMin != 0 {
		t.Fatalf("Password only: %+v", got)
	}
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelStrict
	if c := e.s.CostOf(st); c.Unlock {
		t.Fatalf("raising costs %+v", c)
	}
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

// A change to the restriction waiting from before the levels changed at
// once is made at the next check, its wait not over.
func TestRestrictionWaitingFromBefore(t *testing.T) {
	e := newEnv(t)
	level(t, e, model.LevelStrict, func(st *model.Settings) { st.Password = "1234" })
	if _, err := e.st.AddPending(model.PendingChange{Kind: model.PendingSetting, Key: "protection_level",
		Label: "Lower the restriction to Wait", Payload: `"wait"`, CreatedAt: e.now, DueAt: e.now.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AddPending(model.PendingChange{Kind: model.PendingSetting, Key: "password",
		Label: "Change the password", Payload: `"5678"`, CreatedAt: e.now, DueAt: e.now.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	e.s.reloadPending()
	e.s.applyDue(e.now)
	if got := e.s.Settings(); got.ProtectionLevel != model.LevelWait || got.Password != "1234" {
		t.Fatalf("level %q, password %q", got.ProtectionLevel, got.Password)
	}
	if ps := e.s.PendingChanges(); len(ps) != 1 || ps[0].Key != "password" {
		t.Fatalf("the password's change still waits: %+v", ps)
	}
}

// Raising the level brings what it sets at once, even where that is
// looser than before (Wait keeps the most characters Custom had).
func TestRaisingTheLevelBringsItsSettings(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password, st.ChallengeMaxLen = "1234", 300 })
	level(t, e, model.LevelWait, nil)
	if got := e.s.Settings().ChallengeMaxLen; got != 300 {
		t.Fatalf("Wait keeps the most characters: %d", got)
	}
	st := e.s.Settings()
	st.ProtectionLevel = model.LevelStrict
	if c := e.s.CostOf(st); c.Unlock || c.Err != nil {
		t.Fatalf("raising to Strict costs %+v", c)
	}
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Settings(); got.ProtectionLevel != model.LevelStrict || got.ChallengeMaxLen != model.StrictChallengeMaxLen || len(e.s.PendingChanges()) != 0 {
		t.Fatalf("Strict: %+v, waiting %+v", got, e.s.PendingChanges())
	}
}

// At Wait a shorter countdown, or no more password, takes an unlock and
// is made at once; a longer one needs none.
func TestShorterWait(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelWait, func(st *model.Settings) { st.WaitSec, st.RequirePassword = 60, true })
	st := e.s.Settings()
	st.WaitSec, st.RequirePassword = 10, false
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("shorter and no password, no unlock: %v", err)
	}
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatal(err)
	}
	if now := e.s.Settings(); now.WaitSec != 10 || now.RequirePassword {
		t.Fatalf("made at once: %+v", now)
	}
	st = e.s.Settings()
	st.WaitSec = 120
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatalf("a longer countdown: %v", err)
	}
}

// Custom is the settings one by one: one made looser takes an unlock and
// is made at once, and leaving Wait for it keeps its countdown. The level
// isn't lowered while a strict block is protected.
func TestCustomLevel(t *testing.T) {
	e := newEnv(t)
	level(t, e, model.LevelWait, func(st *model.Settings) { st.WaitSec = 30 })
	st := e.s.Settings()
	st.ProtectionLevel, st.ChallengeLen, st.ProtectLeadMin = model.LevelCustom, 10, 30
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("a shorter protected window, no unlock: %v", err)
	}
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatal(err)
	}
	if now := e.s.Settings(); now.ProtectionLevel != model.LevelCustom || now.ChallengeLen != 10 || now.ProtectLeadMin != 30 || now.UnlockWait() != 30*time.Second {
		t.Fatalf("custom now: %+v", now)
	}

	e = newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelStrict, nil)
	e.upcoming(t, true)
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelWait
	if c := e.s.CostOf(st); !errors.Is(c.Err, ErrStrict) {
		t.Fatalf("cost with a strict block: %+v", c)
	}
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); !errors.Is(err, ErrStrict) {
		t.Fatalf("lowered with a strict block: %v", err)
	}
}

// Going to Strict cancels a removal of the password waiting (Strict needs
// one), not a new password waiting: that one is still made.
func TestStrictKeepsANewPasswordWaiting(t *testing.T) {
	e := newEnv(t)
	level(t, e, model.LevelWait, func(st *model.Settings) { st.Password, st.StrictCoolOffMin = "1234", 60 })
	st := e.s.Settings()
	st.ProtectionLevel = model.LevelCustom // keeps Wait's settings and the hour's wait for the password
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	st = e.s.Settings()
	st.Password = "5678"
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); !errors.Is(err, ErrQueued) {
		t.Fatalf("a new password waits: %v", err)
	}
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelStrict
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if ps := e.s.PendingChanges(); len(ps) != 1 || ps[0].Key != "password" {
		t.Fatalf("the new password no longer waits: %+v", ps)
	}
}

// Lowering the level from one that asks nothing costs no unlock, and is
// said to be lowering.
func TestCostOfLoweringFromNothing(t *testing.T) {
	e := newEnv(t) // Custom, nothing asked (a password set, not asked for), the protected hour on
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin, st.Password = 60, "1234" })
	st := e.s.Settings()
	st.RequirePassword = false
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatal(err)
	}
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelPassword
	if c := e.s.CostOf(st); c.Unlock || !c.Looser || c.Err != nil {
		t.Fatalf("cost %+v", c)
	}
	st.ProtectionLevel = model.LevelStrict
	st.Password = "1234"
	if c := e.s.CostOf(st); c.Looser {
		t.Fatalf("Strict looser: %+v", c)
	}
}

// The timer's restriction asks for stopping or skipping a focus session:
// nothing at No restriction, a countdown at Wait, characters at Strict
// (20 at first, growing with its unlocks that day, never more than 50),
// never the password; its unlocks are counted apart from blocking's.
func TestTimerRestriction(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.FocusBlockListID, st.Password = 0, "1234" }) // a session that blocks nothing
	e.s.FocusStart(0)
	if err := e.s.FocusStop("", ""); err != nil {
		t.Fatalf("No restriction: %v", err)
	}
	tune(t, e, func(st *model.Settings) { st.TimerLevel, st.TimerWaitSec = model.LevelWait, 20 })
	e.s.FocusStart(0)
	if err := e.s.FocusSkip(""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("Wait, no unlock: %v", err)
	}
	ch := e.s.NewChallenge(ActStopSession)
	if !ch.Timer || ch.Password || ch.Text != "" || ch.Wait != 20*time.Second || ch.Level != model.LevelWait {
		t.Fatalf("Wait: %+v", ch)
	}
	if _, err := e.s.Unlock(ActStopSession, "", "", "", ""); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("before the countdown: %v", err)
	}
	e.now = e.now.Add(20 * time.Second)
	tok, err := e.s.Unlock(ActStopSession, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.FocusStop("", tok); err != nil || e.s.Focus().Active() {
		t.Fatalf("stopped: %v", err)
	}

	tune(t, e, func(st *model.Settings) { st.TimerLevel = model.LevelStrict })
	// One unlock today (the countdown's): half as long again.
	if ch := e.s.NewChallenge(ActStopSession); ch.Password || len(ch.Text) != model.TimerChallengeLen*3/2 || ch.Today != 1 || ch.Wait != 0 {
		t.Fatalf("Strict: %+v", ch)
	}
	for i := 0; i < 5; i++ {
		e.unlockFor(t, ActStopSession)
	}
	if ch := e.s.NewChallenge(ActLoosenTimer); len(ch.Text) != model.TimerChallengeMaxLen || ch.Today != 6 {
		t.Fatalf("after 6 timer unlocks: %d characters, %d today", len(ch.Text), ch.Today)
	}
	if ch := e.s.NewChallenge(ActPause); ch.Today != 0 || ch.Timer {
		t.Fatalf("blocking's count: %+v", ch)
	}
}

// Stopping a focus session that blocks asks the stronger of the two
// restrictions: blocking's when it asks more, the timer's when that does.
func TestStoppingABlockingSession(t *testing.T) {
	e := newEnv(t) // focus blocks the Games list
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelStrict, nil)
	tune(t, e, func(st *model.Settings) { st.TimerLevel, st.TimerWaitSec = model.LevelWait, 10 })
	e.s.FocusStart(0)
	if ch := e.s.NewChallenge(ActStopSession); ch.Timer || !ch.Password || ch.Text == "" {
		t.Fatalf("blocking's Strict is the stronger: %+v", ch)
	}
	// Its unlock is one of blocking's: the next of blocking's sets is
	// longer, the timer's not.
	if err := e.s.FocusStop("", e.unlockFor(t, ActStopSession)); err != nil {
		t.Fatal(err)
	}
	if b, tm := e.s.NewChallenge(ActPause), e.s.NewChallenge(ActLoosenTimer); b.Today != 1 || tm.Today != 0 {
		t.Fatalf("counted: blocking %d, timer %d", b.Today, tm.Today)
	}
	if us, _ := e.s.Unlocks(time.Time{}); len(us) != 1 || TimerAction(Action(us[0].Action)) {
		t.Fatalf("logged as the timer's: %+v", us)
	}
	e.s.FocusStart(0)
	st := e.s.Settings()
	st.ProtectionLevel = model.LevelPassword
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatal(err)
	}
	if ch := e.s.NewChallenge(ActStopSession); !ch.Timer || ch.Password || ch.Wait != 10*time.Second {
		t.Fatalf("the timer's Wait is the stronger: %+v", ch)
	}
	if err := e.s.FocusStop("", e.unlockFor(t, ActStopSession)); err != nil || e.s.Focus().Active() {
		t.Fatalf("stopped: %v", err)
	}
}

// Loosening the timer (shorter focus, a longer break, Flow's too, a lower
// timer level or a shorter countdown) asks the timer's unlock and is made
// at once; tightening it asks nothing.
func TestLooseningTheTimer(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.TimerLevel, st.TimerWaitSec = model.LevelWait, 30 })
	for name, f := range map[string]func(*model.Settings){
		"shorter focus":       func(st *model.Settings) { st.FocusMin-- },
		"a longer break":      func(st *model.Settings) { st.ShortBreakMin++ },
		"Flow's longer break": func(st *model.Settings) { st.FlowMaxBreakMin++ },
		"Flow never pausing":  func(st *model.Settings) { st.FlowAwayMin = 0 },
		"a shorter countdown": func(st *model.Settings) { st.TimerWaitSec = 10 },
		"no restriction":      func(st *model.Settings) { st.TimerLevel = model.LevelNone },
	} {
		st := e.s.Settings()
		f(&st)
		var need *NeedUnlock
		if err := e.s.SaveSettings(st, ""); !errors.As(err, &need) || need.Action != ActLoosenTimer {
			t.Fatalf("%s: %v", name, err)
		}
		if c := e.s.CostOf(st); !c.Looser || !c.Unlock {
			t.Fatalf("%s costs %+v", name, c)
		}
	}
	st := e.s.Settings()
	st.FocusMin, st.FlowMaxBreakMin, st.TimerWaitSec = 50, 10, 60
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatalf("tighter: %v", err)
	}
	st = e.s.Settings()
	st.FocusMin = 30
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActLoosenTimer)); err != nil || e.s.Settings().FocusMin != 30 {
		t.Fatalf("with the timer's unlock: %v", err)
	}
}
