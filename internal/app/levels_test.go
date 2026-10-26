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
// with the characters to type and no reason; No restriction asks nothing.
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
	level(t, e, model.LevelNone, nil)
	if e.s.FrictionOn() {
		t.Fatal("No restriction asks for an unlock")
	}
	if err := e.s.SaveSettings(func() model.Settings { st := e.s.Settings(); st.ProtectionLevel = model.LevelStrict; return st }(), ""); !errors.Is(err, ErrNeedPassword) {
		t.Fatalf("Strict with no password: %v", err)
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

// Raising the level is made at once; lowering it takes an unlock of the
// level there is and waits StrictCoolOffMin, all it sets going with it,
// and can be cancelled. Raising it meanwhile cancels it.
func TestLoweringTheLevelWaits(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelStrict, nil)
	st := e.s.Settings()
	st.ProtectionLevel = model.LevelWait
	cost := e.s.CostOf(st)
	if !cost.Unlock || !cost.Due.Equal(e.now.Add(24*time.Hour)) || cost.Err != nil {
		t.Fatalf("cost of Wait: %+v", cost)
	}
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("no unlock: %v", err)
	}
	err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection))
	var q *Queued
	if !errors.As(err, &q) || q.More != 0 || q.Label != "Lower the restriction to Wait" {
		t.Fatalf("lowered: %v", err)
	}
	if now := e.s.Settings(); now.ProtectionLevel != model.LevelStrict || now.ChallengeLen != model.StrictChallengeLen {
		t.Fatalf("Strict until it is due: %+v", now)
	}
	e.now = e.now.Add(24 * time.Hour)
	e.s.applyDue(e.now)
	got := e.s.Settings()
	if got.ProtectionLevel != model.LevelWait || got.ChallengeLen != 0 || !got.RequirePassword {
		t.Fatalf("Wait once due: %+v", got)
	}
	// Down to No restriction, then back up: made at once, and the
	// change waiting goes.
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelNone
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); !errors.Is(err, ErrQueued) {
		t.Fatalf("lowered to none: %v", err)
	}
	st = e.s.Settings()
	st.ProtectionLevel = model.LevelStrict
	if c := e.s.CostOf(st); c.Unlock || !c.Due.IsZero() {
		t.Fatalf("raising costs %+v", c)
	}
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if ps := e.s.PendingChanges(); len(ps) != 0 {
		t.Fatalf("still waiting: %+v", ps)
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
	if c := e.s.CostOf(st); c.Unlock || !c.Due.IsZero() {
		t.Fatalf("raising to Strict costs %+v", c)
	}
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Settings(); got.ProtectionLevel != model.LevelStrict || got.ChallengeMaxLen != model.StrictChallengeMaxLen || len(e.s.PendingChanges()) != 0 {
		t.Fatalf("Strict: %+v, waiting %+v", got, e.s.PendingChanges())
	}
}

// At Wait a shorter countdown, or no more password, waits too.
func TestShorterWaitWaits(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.Password = "1234" })
	level(t, e, model.LevelWait, func(st *model.Settings) { st.WaitSec, st.RequirePassword = 60, true })
	st := e.s.Settings()
	st.WaitSec, st.RequirePassword = 10, false
	err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection))
	var q *Queued
	if !errors.As(err, &q) || q.More != 1 {
		t.Fatalf("shorter and no password: %v", err)
	}
	if now := e.s.Settings(); now.WaitSec != 60 || !now.RequirePassword {
		t.Fatalf("as it was until due: %+v", now)
	}
	st = e.s.Settings()
	st.WaitSec = 120
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatalf("a longer countdown: %v", err)
	}
}

// Custom is the settings one by one: each made looser waits, and leaving
// Wait for it keeps its countdown. The level isn't lowered while a strict
// block is protected.
func TestCustomLevel(t *testing.T) {
	e := newEnv(t)
	level(t, e, model.LevelWait, func(st *model.Settings) { st.WaitSec = 30 })
	st := e.s.Settings()
	st.ProtectionLevel, st.ChallengeLen, st.ProtectLeadMin = model.LevelCustom, 10, 30
	err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection))
	var q *Queued
	if !errors.As(err, &q) || q.Label != "Protect blocks 30 minutes before they start" || q.More != 0 {
		t.Fatalf("custom: %v", err)
	}
	if now := e.s.Settings(); now.ProtectionLevel != model.LevelCustom || now.ChallengeLen != 10 || now.ProtectLeadMin != 60 || now.UnlockWait() != 30*time.Second {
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
