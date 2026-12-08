package app

import (
	"strings"
	"testing"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/store"
)

// loseSharedTimer empties the shared timer, as a crash that lost the
// timer's state would (tests of crash repair lose the old setting too).
func loseSharedTimer(t *testing.T, e *env) {
	t.Helper()
	if _, err := e.st.DB().Exec(`UPDATE timer SET state = '' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
}

// The timer is saved to the shared row, as No-Game's.
func TestTimerIsSavedToTheSharedRow(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	var fs focus.State
	rev, by, ok, err := e.st.SharedTimer(&fs)
	if err != nil || !ok {
		t.Fatalf("shared timer: ok=%v err=%v", ok, err)
	}
	if fs.Phase != model.PhaseFocus || by != store.AppNoGame || rev == 0 || rev != e.s.timerRev.Load() {
		t.Fatalf("shared timer: phase %s by %q rev %d (known %d)", fs.Phase, by, rev, e.s.timerRev.Load())
	}
	// And to the old setting, for an older No-Game.
	var old focus.State
	if ok, _ := e.st.GetJSON(kvFocusState, &old); !ok || old.Phase != model.PhaseFocus {
		t.Fatalf("old setting: %v %s", ok, old.Phase)
	}
}

// Requests from Voxel Study are carried out by No-Game's own timer, and
// their result recorded.
func TestRequestsAreCarriedOut(t *testing.T) {
	e := newEnv(t)
	id, err := e.st.SendTimerRequest(ReqStart, 0, store.AppVoxel, e.now)
	if err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if e.s.Focus().Phase != model.PhaseFocus {
		t.Fatalf("after a start request: %s", e.s.Focus().Phase)
	}
	r, err := e.st.TimerRequest(id)
	if err != nil || r.Result != "ok" || r.DoneAt.IsZero() {
		t.Fatalf("request: %+v %v", r, err)
	}
	e.st.SendTimerRequest(ReqPause, 0, store.AppVoxel, e.now)
	e.s.shareTimer(e.now)
	if !e.s.Focus().Paused {
		t.Fatal("after a pause request the timer should be paused")
	}
	e.st.SendTimerRequest(ReqResume, 0, store.AppVoxel, e.now)
	e.st.SendTimerRequest(ReqExtend, 5, store.AppVoxel, e.now)
	bad, _ := e.st.SendTimerRequest(ReqExtend, 500, store.AppVoxel, e.now)
	odd, _ := e.st.SendTimerRequest("explode", 0, store.AppVoxel, e.now)
	ends := e.s.Focus().EndsAt
	e.s.shareTimer(e.now)
	if e.s.Focus().Paused || !e.s.Focus().EndsAt.After(ends) {
		t.Fatal("resume and +5 should both have been carried out, in order")
	}
	for _, id := range []int64{bad, odd} {
		if r, _ := e.st.TimerRequest(id); r.Result == "ok" || r.DoneAt.IsZero() {
			t.Fatalf("a bad request should be closed with why: %+v", r)
		}
	}
	// Nothing left open: each is carried out once.
	if open, _ := e.st.OpenTimerRequests(); len(open) != 0 {
		t.Fatalf("open requests: %+v", open)
	}
}

// A request sent while No-Game was closed is not carried out when it opens:
// focus starting long after it was asked for would surprise.
func TestOldRequestsAreDropped(t *testing.T) {
	e := newEnv(t)
	id, _ := e.st.SendTimerRequest(ReqStart, 0, store.AppVoxel, e.now.Add(-time.Hour))
	e.s.shareTimer(e.now)
	if e.s.Focus().Active() {
		t.Fatal("an hour-old start request started the timer")
	}
	if r, _ := e.st.TimerRequest(id); !strings.HasPrefix(r.Result, "too old") {
		t.Fatalf("result: %q", r.Result)
	}
}

// Stopping a session No-Game protects needs its unlock: Voxel Study can't
// get round it with a request.
func TestARequestCantStopAProtectedSession(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen = 10 })
	if e.s.Settings().FocusBlockListID == 0 {
		t.Skip("no focus list")
	}
	e.s.FocusStart(0)
	for _, kind := range []string{ReqStop, ReqSkip} {
		id, _ := e.st.SendTimerRequest(kind, 0, store.AppVoxel, e.now)
		e.s.shareTimer(e.now)
		if e.s.Focus().Phase != model.PhaseFocus {
			t.Fatalf("a %s request ended a protected session", kind)
		}
		if r, _ := e.st.TimerRequest(id); r.Result == "ok" {
			t.Fatalf("a %s request of a protected session should be refused", kind)
		}
	}
}

// The timer's settings are published for Voxel Study, and kept up to date.
func TestTimerSettingsArePublished(t *testing.T) {
	e := newEnv(t)
	var ts TimerSettings
	if ok, err := e.st.SharedSetting("timer", &ts); !ok || err != nil || ts.FocusMin != e.s.Settings().FocusMin {
		t.Fatalf("published: %+v ok=%v err=%v", ts, ok, err)
	}
	tune(t, e, func(st *model.Settings) { st.FocusMin = st.FocusMin + 5 })
	e.st.SharedSetting("timer", &ts)
	if ts.FocusMin != e.s.Settings().FocusMin {
		t.Fatalf("after a change: %d, want %d", ts.FocusMin, e.s.Settings().FocusMin)
	}
}

// If the other app changed the timer anyway, No-Game takes its change up
// rather than writing over it.
func TestAForeignChangeIsTakenUp(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	idle := focus.State{Phase: model.PhaseIdle, Next: model.PhaseFocus}
	if _, err := e.st.SaveSharedTimer(idle, store.AppVoxel, e.now); err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if e.s.Focus().Active() {
		t.Fatal("No-Game kept its running phase over the other app's change")
	}
}

// No-Game says it is open, every few seconds.
func TestNoGameSaysItIsOpen(t *testing.T) {
	e := newEnv(t)
	if open, _ := e.st.AppOpen(store.AppNoGame, 15*time.Second, e.now); open {
		t.Fatal("open before any heartbeat")
	}
	e.s.shareTimer(e.now)
	if open, _ := e.st.AppOpen(store.AppNoGame, 15*time.Second, e.now); !open {
		t.Fatal("not open after a heartbeat")
	}
	if open, _ := e.st.AppOpen(store.AppNoGame, 15*time.Second, e.now.Add(time.Minute)); open {
		t.Fatal("still open a minute after the last heartbeat")
	}
}

// A database from before sharing: the timer is read from the old setting,
// and a restart reads it back from the shared row.
func TestTimerCarriesOverFromTheOldSetting(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	old := focus.State{Phase: model.PhaseIdle, Next: model.PhaseShortBreak, Cycle: 2}
	if err := st.SetJSON(kvFocusState, old); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Store: st, Controller: newEnv(t).fake, Notifier: &notes{}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if f := s.Focus(); f.Cycle != 2 || f.Next != model.PhaseShortBreak {
		t.Fatalf("carried over: %+v", f)
	}
	s.FocusStart(0)
	s2, err := New(Options{Store: st, Controller: newEnv(t).fake, Notifier: &notes{}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if !s2.Focus().Active() {
		t.Fatal("a restart didn't read the timer back from the shared row")
	}
}
