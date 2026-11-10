package app

import (
	"errors"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/stats"
)

// superset saves a list with all of g's rules and one more.
func superset(t *testing.T, e *env, g model.BlockList) model.BlockList {
	t.Helper()
	l := model.BlockList{Name: "Games and more", Rules: append(append([]model.BlockRule(nil), g.Rules...), model.BlockRule{Value: "extra.exe"})}
	for i := range l.Rules {
		l.Rules[i].ID, l.Rules[i].ListID = 0, 0
	}
	l, err := e.s.SaveBlockList(l, "")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Only an edit that weakens a block that is on asks for the password:
// renaming it, ending it later or blocking more doesn't.
func TestOnlyWeakeningEditsOfAnActiveBlockNeedThePassword(t *testing.T) {
	e := newEnv(t) // Tuesday 09:59
	g := e.games(t)
	more := superset(t, e, g)
	social, err := e.s.SaveBlockList(model.BlockList{Name: "Social", Rules: []model.BlockRule{{Value: "discord.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	protect(t, e)
	allButSunday := model.AllDays &^ 1
	// Each case edits its own new block, Monday to Saturday 09:00–11:00
	// (on now), minimizing Games, with a date range and a focus session.
	mk := func(t *testing.T) model.Schedule {
		sc, err := e.s.SaveSchedule(model.Schedule{Title: "Morning", Color: "#2a78d6", DaysMask: allButSunday, StartMin: 9 * 60, EndMin: 11 * 60,
			ValidFrom: "2026-10-01", ValidUntil: "2026-12-31", BlockListID: g.ID, Action: model.ActionMinimize, AutoStartFocus: true, Enabled: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		if !e.s.activeSchedule(sc.ID) {
			t.Fatal("the block should be on")
		}
		return sc
	}
	weakening := map[string]func(*model.Schedule){
		"turned off":               func(sc *model.Schedule) { sc.Enabled = false },
		"ends sooner":              func(sc *model.Schedule) { sc.EndMin = 10*60 + 30 },
		"starts later on":          func(sc *model.Schedule) { sc.StartMin = 9*60 + 30 },
		"no longer on now":         func(sc *model.Schedule) { sc.StartMin = 10 * 60 },
		"not today":                func(sc *model.Schedule) { sc.DaysMask &^= 1 << uint(time.Tuesday) },
		"fewer days":               func(sc *model.Schedule) { sc.DaysMask &^= 1 << uint(time.Monday) },
		"date range ends earlier":  func(sc *model.Schedule) { sc.ValidUntil = "2026-11-30" },
		"date range starts later":  func(sc *model.Schedule) { sc.ValidFrom = "2026-10-07" },
		"another list":             func(sc *model.Schedule) { sc.BlockListID = social.ID },
		"no list":                  func(sc *model.Schedule) { sc.BlockListID = 0 },
		"weaker action":            func(sc *model.Schedule) { sc.Action = model.ActionNotify },
		"no focus session":         func(sc *model.Schedule) { sc.AutoStartFocus = false },
		"overnight, ending sooner": func(sc *model.Schedule) { sc.StartMin, sc.EndMin = 22*60, 10*60 },
	}
	for name, edit := range weakening {
		t.Run("asks/"+name, func(t *testing.T) {
			sc := mk(t)
			was := sc
			edit(&sc)
			if _, err := e.s.SaveSchedule(sc, ""); !errors.Is(err, ErrUnlock) {
				t.Fatalf("needs the password, got %v", err)
			}
			if got, _ := e.s.schedule(sc.ID); got.StartMin != was.StartMin || got.EndMin != was.EndMin || got.Enabled != was.Enabled ||
				got.BlockListID != was.BlockListID || got.DaysMask != was.DaysMask || got.ValidUntil != was.ValidUntil {
				t.Fatalf("refused edits must not be saved: %+v", got)
			}
			if _, err := e.s.SaveSchedule(sc, e.unlockFor(t, ActChange)); err != nil {
				t.Fatalf("with the password: %v", err)
			}
		})
	}
	neutral := map[string]func(*model.Schedule){
		"title and colour":        func(sc *model.Schedule) { sc.Title, sc.Color, sc.Priority = "Deep work", "#d62a2a", 3 },
		"later end":               func(sc *model.Schedule) { sc.EndMin = 12 * 60 },
		"earlier start":           func(sc *model.Schedule) { sc.StartMin = 8 * 60 },
		"past midnight":           func(sc *model.Schedule) { sc.EndMin = 1 * 60 },
		"more days":               func(sc *model.Schedule) { sc.DaysMask = model.AllDays },
		"strict on":               func(sc *model.Schedule) { sc.Strict = true },
		"stronger action":         func(sc *model.Schedule) { sc.Action = model.ActionTerminate },
		"a list with more":        func(sc *model.Schedule) { sc.BlockListID = more.ID },
		"a skip date to come":     func(sc *model.Schedule) { sc.Exceptions = []string{"2026-10-07", "2026-12-25"} },
		"date range ends later":   func(sc *model.Schedule) { sc.ValidUntil = "2027-06-30" },
		"no end date":             func(sc *model.Schedule) { sc.ValidUntil = "" },
		"start date still before": func(sc *model.Schedule) { sc.ValidFrom = "2026-10-06" },
	}
	for name, edit := range neutral {
		t.Run("doesn't ask/"+name, func(t *testing.T) {
			sc := mk(t)
			edit(&sc)
			got, err := e.s.SaveSchedule(sc, "")
			if err != nil {
				t.Fatalf("no password needed: %v", err)
			}
			if got.Title != sc.Title || got.EndMin != sc.EndMin || got.DaysMask != sc.DaysMask || got.BlockListID != sc.BlockListID {
				t.Fatalf("not saved: %+v", got)
			}
		})
	}

	// Turning off the focus session a block starts doesn't weaken anything
	// when focus sessions don't block. (Making them block nothing, between
	// sessions, takes the unlock.)
	st := e.s.Settings()
	st.FocusBlockListID = 0
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActChange)); err != nil {
		t.Fatal(err)
	}
	sc := mk(t)
	sc.AutoStartFocus = false
	if _, err := e.s.SaveSchedule(sc, ""); err != nil {
		t.Fatalf("focus sessions block nothing: %v", err)
	}
}

// A strict block that is on still refuses every weakening edit, even with
// the password, but can be renamed or made longer.
func TestStrictBlockRefusesOnlyWeakeningEdits(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	protect(t, e)
	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Exam", DaysMask: model.AllDays, StartMin: 9 * 60, EndMin: 11 * 60, BlockListID: g.ID, Enabled: true, Strict: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*model.Schedule){
		"turned off":   func(sc *model.Schedule) { sc.Enabled = false },
		"strict off":   func(sc *model.Schedule) { sc.Strict = false },
		"ends sooner":  func(sc *model.Schedule) { sc.EndMin = 10 * 60 },
		"skips today":  func(sc *model.Schedule) { sc.Exceptions = []string{"2026-10-06"} },
		"another list": func(sc *model.Schedule) { sc.BlockListID = 0 },
	} {
		x := sc
		edit(&x)
		if _, err := e.s.SaveSchedule(x, e.unlockFor(t, ActChange)); !errors.Is(err, ErrStrict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	sc.Title, sc.EndMin = "Final exam", 12*60
	if _, err := e.s.SaveSchedule(sc, ""); err != nil {
		t.Fatalf("renaming and extending a strict block: %v", err)
	}
	if got, _ := e.s.schedule(sc.ID); got.Title != "Final exam" || got.EndMin != 12*60 || !got.Strict {
		t.Fatalf("saved %+v", got)
	}
}

// Adding today's date to the skip dates of a block that is on is "Skip
// today": the editor refuses it and says so, so it can't get round the
// pause rules. A block that is paused, or not on yet, can be.
func TestSkipDateForTheBlockOnNowGoesThroughSkipToday(t *testing.T) {
	e := newEnv(t) // Tuesday 2026-10-06 09:59
	g := e.games(t)
	protect(t, e)
	mk := func(title string, from, to int) model.Schedule {
		sc, err := e.s.SaveSchedule(model.Schedule{Title: title, DaysMask: model.AllDays, StartMin: from, EndMin: to, BlockListID: g.ID, Enabled: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	on := mk("On", 9*60, 11*60)
	x := on
	x.Exceptions = []string{"2026-10-06"}
	if _, err := e.s.SaveSchedule(x, e.unlockFor(t, ActChange)); !errors.Is(err, ErrSkipByEdit) {
		t.Fatalf("got %v", err)
	}
	if !e.s.activeSchedule(on.ID) {
		t.Fatal("the block must still be on")
	}
	// Skip today does it, with its rules: the password and one pause.
	if err := e.s.SkipScheduleToday(on.ID, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("skip today needs the password: %v", err)
	}
	if err := e.s.SkipScheduleToday(on.ID, e.unlockFor(t, ActSkip)); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.st.CountOverridesSince(stats.StartOfDay(e.now)); n != 1 {
		t.Fatalf("the skip counts as a pause: %d", n)
	}

	// An overnight block that began yesterday is skipped by yesterday's date.
	e.now = time.Date(2026, 10, 7, 1, 0, 0, 0, time.Local)
	night := mk("Night", 22*60, 2*60)
	night.Exceptions = []string{"2026-10-06"}
	if !e.s.activeSchedule(night.ID) {
		t.Fatal("the night block should be on")
	}
	if _, err := e.s.SaveSchedule(night, e.unlockFor(t, ActChange)); !errors.Is(err, ErrSkipByEdit) {
		t.Fatalf("overnight: got %v", err)
	}

	// Paused: nothing is blocked, but a paused block is protected, so
	// typing the date in is a weakening change (no wait here). The
	// calendar ends that day's block at the edit, as with Skip today.
	e.now = time.Date(2026, 10, 8, 9, 59, 0, 0, time.Local)
	paused := mk("Paused", 9*60, 11*60)
	st := e.s.Settings()
	st.DailyOverrideBudget = 0
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActProtection)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.RequestOverride(policy.Source{Kind: model.SourceSchedule, ID: paused.ID}, 10, e.unlockFor(t, ActPause), ""); err != nil {
		t.Fatal(err)
	}
	paused.Exceptions = []string{"2026-10-08"}
	if _, err := e.s.SaveSchedule(paused, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("a paused block without an unlock: %v", err)
	}
	got, err := e.s.SaveSchedule(paused, e.unlockFor(t, ActChange))
	if err != nil {
		t.Fatalf("a paused block: %v", err)
	}
	if at := got.SkippedAt["2026-10-08"]; !at.Equal(e.now) {
		t.Fatalf("skipped at %v, want %v", at, e.now)
	}

	// Not on yet: skipping it today is a plain edit, and drops the day.
	later := mk("Later", 14*60, 15*60)
	later.Exceptions = []string{"2026-10-08"}
	if got, err := e.s.SaveSchedule(later, ""); err != nil || len(got.SkippedAt) != 0 {
		t.Fatalf("a block still to come: %v %v", err, got.SkippedAt)
	}
}

// The same principle elsewhere: Focus now and the timer's focus blocking
// can be made stronger without the password (and a strict Focus now made
// longer), but not weaker.
func TestStrengtheningFocusBlockingNeedsNoPassword(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	more := superset(t, e, g)
	protect(t, e)
	if err := e.s.StartManualFocus(g.ID, 60, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartManualFocus(more.ID, 60, model.ActionTerminate, false); err != nil {
		t.Fatalf("a list with more rules: %v", err)
	}
	if err := e.s.StartManualFocus(g.ID, 90, model.ActionTerminate, false); !errors.Is(err, ErrWeakerFocusNow) {
		t.Fatalf("back to a list with fewer rules: %v", err)
	}
	if err := e.s.StartManualFocus(more.ID, 60, model.ActionTerminate, true); err != nil {
		t.Fatalf("strict on: %v", err)
	}
	if err := e.s.StartManualFocus(more.ID, 120, model.ActionTerminate, true); err != nil {
		t.Fatalf("a longer strict block: %v", err)
	}
	for _, c := range []struct {
		minutes int
		strict  bool
	}{{30, true}, {180, false}} {
		if err := e.s.StartManualFocus(more.ID, c.minutes, model.ActionTerminate, c.strict); !errors.Is(err, ErrStrict) {
			t.Errorf("%+v: a weaker block while strict: %v", c, err)
		}
	}
	if m, _ := e.s.ManualFocus(); !m.Strict || m.Until.Sub(e.now) != 2*time.Hour {
		t.Fatalf("the strict block must be unchanged: %+v", m)
	}

	// The timer's focus blocking, changed in Settings while it blocks.
	e.now = e.now.Add(3 * time.Hour)
	st := e.s.Settings()
	st.FocusAction = model.ActionMinimize // weaker, between sessions: at once, with the unlock
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActChange)); err != nil {
		t.Fatal(err)
	}
	e.s.FocusStart(0)
	if !e.s.focusBlocking() {
		t.Fatal("focus should block")
	}
	for name, edit := range map[string]func(*model.Settings){
		"a list with more":   func(st *model.Settings) { st.FocusBlockListID = more.ID },
		"stronger action":    func(st *model.Settings) { st.FocusAction = model.ActionTerminate },
		"block during break": func(st *model.Settings) { st.BlockDuringBreaks = true },
	} {
		st := e.s.Settings()
		edit(&st)
		if err := e.s.SaveSettings(st, ""); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, edit := range map[string]func(*model.Settings){
		"a list with fewer": func(st *model.Settings) { st.FocusBlockListID = g.ID },
		"no list":           func(st *model.Settings) { st.FocusBlockListID = 0 },
		"weaker action":     func(st *model.Settings) { st.FocusAction = model.ActionNotify },
		"not in breaks":     func(st *model.Settings) { st.BlockDuringBreaks = false },
	} {
		st := e.s.Settings()
		edit(&st)
		if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWindowsCover(t *testing.T) {
	now := time.Date(2026, 10, 6, 12, 0, 0, 0, time.Local) // a Tuesday
	at := func(days uint8, from, to int) model.Schedule {
		return model.Schedule{Enabled: true, DaysMask: days, StartMin: from * 60, EndMin: to * 60}
	}
	wed := uint8(1 << time.Wednesday)
	for _, c := range []struct {
		name    string
		sc, old model.Schedule
		want    bool
	}{
		{"same", at(model.AllDays, 9, 11), at(model.AllDays, 9, 11), true},
		{"longer", at(model.AllDays, 8, 12), at(model.AllDays, 9, 11), true},
		{"shorter", at(model.AllDays, 9, 10), at(model.AllDays, 9, 11), false},
		{"overnight, wider", at(model.AllDays, 22, 6), at(model.AllDays, 23, 2), true},
		{"a full day", at(model.AllDays, 9, 9), at(model.AllDays, 22, 2), true},
		{"started the evening before, every day", at(model.AllDays, 23, 6), at(model.AllDays, 0, 6), true},
		// Wed 00:30 moved to "Wed 23:00": a day later, not earlier.
		{"moved across midnight", at(wed, 23, 6), model.Schedule{Enabled: true, DaysMask: wed, StartMin: 30, EndMin: 6 * 60}, false},
		{"off", model.Schedule{}, at(model.AllDays, 9, 11), false},
	} {
		if got := windowsCover(c.sc, c.old, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A block moved across midnight onto the evening before isn't the same
// block: it is weakening, so it waits (and a strict one is refused).
func TestMovedAcrossMidnight(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin, st.CoolOffMin = 60, 15 })
	e.now = time.Date(2026, 10, 6, 23, 50, 0, 0, time.Local) // Tue, 40 min before
	for _, strict := range []bool{false, true} {
		sc, err := e.s.SaveSchedule(model.Schedule{Title: "Night", DaysMask: 1 << time.Wednesday, StartMin: 30, EndMin: 6 * 60,
			BlockListID: e.games(t).ID, Enabled: true, Strict: strict}, "")
		if err != nil {
			t.Fatal(err)
		}
		earlier := sc
		earlier.StartMin = 23 * 60
		_, err = e.s.SaveSchedule(earlier, "")
		if want := map[bool]error{false: ErrQueued, true: ErrStrict}[strict]; !errors.Is(err, want) {
			t.Fatalf("strict=%v: %v, want %v", strict, err, want)
		}
		if got, _ := e.s.schedule(sc.ID); got.StartMin != 30 {
			t.Fatal("made at once")
		}
	}
}

// A block paused while on is still on: cutting it short waits too.
func TestPausedBlockCutShort(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.CoolOffMin = 15 })
	e.now = time.Date(2026, 10, 7, 1, 0, 0, 0, time.Local) // Wed 01:00, in Tuesday's 23:00–06:00
	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Night", DaysMask: model.AllDays, StartMin: 23 * 60, EndMin: 6 * 60,
		BlockListID: e.games(t).ID, Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.PauseAll(10, ""); err != nil {
		t.Fatal(err)
	}
	from := sc
	from.ValidFrom = "2026-10-07" // drops what is left of Tuesday's night
	if _, err := e.s.SaveSchedule(from, ""); !errors.Is(err, ErrQueued) {
		t.Fatalf("cutting a paused block short: %v", err)
	}
}

// A strict block's refusal says which block, and until when; it can have
// the change made then: with an unlock now, it waits until the block is
// over, and is made at the next check after that.
func TestStrictRefusalOffersLater(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	protect(t, e)
	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Exam", DaysMask: model.AllDays, StartMin: 9 * 60, EndMin: 11 * 60, BlockListID: g.ID, Enabled: true, Strict: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	x := sc
	x.EndMin = 10 * 60
	_, err = e.s.SaveSchedule(x, e.unlockFor(t, ActChange))
	var se *StrictError
	if !errors.As(err, &se) || se.Block != "Exam" || se.Until.Hour() != 11 || se.Until.Minute() != 0 || se.Later == nil {
		t.Fatalf("refused: %v (%+v)", err, se)
	}
	if err := se.Later(""); !errors.As(err, new(*NeedUnlock)) {
		t.Fatalf("an unlock first: %v", err)
	}
	var q *Queued
	if err := se.Later(e.unlockFor(t, ActChange)); !errors.As(err, &q) || !q.Due.Equal(se.Until) {
		t.Fatalf("queued for the end: %v", err)
	}
	e.now = se.Until.Add(-time.Minute)
	e.s.applyDue(e.now)
	if got, _ := e.s.schedule(sc.ID); got.EndMin != 11*60 {
		t.Fatal("made while the block is on")
	}
	e.now = se.Until.Add(time.Minute)
	e.s.applyDue(e.now)
	if got, _ := e.s.schedule(sc.ID); got.EndMin != 10*60 {
		t.Fatalf("made once it is over: ends %d", got.EndMin)
	}
	// Refusals with nothing to make later (pausing, quitting) still say
	// until when.
	e.now = time.Date(2026, 10, 7, 9, 30, 0, 0, time.Local)
	err = e.s.CanQuit(e.unlockFor(t, ActQuit))
	if !errors.As(err, &se) || se.Later != nil || se.Until.Hour() != 10 {
		t.Fatalf("quit: %v", err)
	}
}

// Between sessions, weakening what the timer blocks still takes the
// unlock: a weaker action, a list with less, no blocking in breaks or
// between sessions, or rules taken off the timer's list (or deleting it).
// It is made at once, as nothing waits on it; blocking more needs nothing.
func TestWeakeningTheTimersBlockBetweenSessions(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	more := superset(t, e, g)
	other, err := e.s.SaveBlockList(model.BlockList{Name: "Social", Rules: []model.BlockRule{{Value: "discord.exe"}, {Value: "slack.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	tune(t, e, func(st *model.Settings) {
		st.FocusBlockListID, st.FocusAction, st.BlockDuringBreaks, st.BlockBetweenSessions = more.ID, model.ActionTerminate, true, true
	})
	// With no restriction on, nothing to unlock.
	tune(t, e, func(st *model.Settings) { st.FocusAction = model.ActionMinimize })
	tune(t, e, func(st *model.Settings) { st.FocusAction = model.ActionTerminate })
	protect(t, e)
	if e.s.focusBlocking() || !e.s.FrictionOn() {
		t.Fatalf("between sessions, with the restriction on: blocking %v, friction %v", e.s.focusBlocking(), e.s.FrictionOn())
	}
	for name, edit := range map[string]func(*model.Settings){
		"a weaker action":      func(st *model.Settings) { st.FocusAction = model.ActionMinimize },
		"a list with less":     func(st *model.Settings) { st.FocusBlockListID = g.ID },
		"no list":              func(st *model.Settings) { st.FocusBlockListID = 0 },
		"not in breaks":        func(st *model.Settings) { st.BlockDuringBreaks = false },
		"not between sessions": func(st *model.Settings) { st.BlockBetweenSessions = false },
	} {
		st := e.s.Settings()
		edit(&st)
		var need *NeedUnlock
		if err := e.s.SaveSettings(st, ""); !errors.As(err, &need) || need.Action != ActChange {
			t.Fatalf("%s with no unlock: %v", name, err)
		}
		if err := e.s.SaveSettings(st, e.unlockFor(t, ActChange)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := e.s.Settings(); got.FocusAction != st.FocusAction || got.FocusBlockListID != st.FocusBlockListID ||
			got.BlockDuringBreaks != st.BlockDuringBreaks || got.BlockBetweenSessions != st.BlockBetweenSessions || len(e.s.PendingChanges()) != 0 {
			t.Fatalf("%s: not made at once: %+v", name, e.s.PendingChanges())
		}
		// Back, stronger: no unlock.
		tune(t, e, func(st *model.Settings) {
			st.FocusBlockListID, st.FocusAction, st.BlockDuringBreaks, st.BlockBetweenSessions = more.ID, model.ActionTerminate, true, true
		})
	}

	// The timer's list: adding is free, taking off takes the unlock.
	if s := e.s.ListStatus(more.ID); !s.Timer || !s.Unlock || s.Wait != 0 || s.Refused {
		t.Fatalf("the timer's list: %+v", s)
	}
	if s := e.s.ListStatus(other.ID); s.Timer || s.Unlock {
		t.Fatalf("another list: %+v", s)
	}
	l, _ := e.s.BlockList(more.ID)
	l.Rules = append(l.Rules, model.BlockRule{Value: "steam.exe"})
	if l, err = e.s.SaveBlockList(l, ""); err != nil {
		t.Fatalf("adding a rule: %v", err)
	}
	fewer := l
	fewer.Rules = fewer.Rules[1:]
	var need *NeedUnlock
	if _, err := e.s.SaveBlockList(fewer, ""); !errors.As(err, &need) {
		t.Fatalf("taking a rule off with no unlock: %v", err)
	}
	if _, err := e.s.SaveBlockList(fewer, e.unlockFor(t, ActChange)); err != nil {
		t.Fatalf("taking a rule off: %v", err)
	}
	if got, _ := e.s.BlockList(more.ID); len(got.Rules) != len(fewer.Rules) || len(e.s.PendingChanges()) != 0 {
		t.Fatalf("not taken off at once: %d rules", len(got.Rules))
	}
	if err := e.s.DeleteBlockList(more.ID, ""); !errors.As(err, &need) {
		t.Fatalf("deleting the timer's list with no unlock: %v", err)
	}
	// Another list is the user's to change between blocks.
	other.Rules = other.Rules[:1]
	if _, err := e.s.SaveBlockList(other, ""); err != nil {
		t.Fatalf("another list: %v", err)
	}
	if err := e.s.DeleteBlockList(other.ID, ""); err != nil {
		t.Fatalf("deleting another list: %v", err)
	}
	if err := e.s.DeleteBlockList(more.ID, e.unlockFor(t, ActChange)); err != nil {
		t.Fatalf("deleting the timer's list: %v", err)
	}
	if e.s.Settings().FocusBlockListID != 0 {
		t.Fatal("still pointing at the deleted list")
	}
}
