package focus

import (
	"testing"
	"time"

	"nogame/internal/model"
)

// Following the other app's timer: nothing is changed or written here, the
// state shown is the other app's, and a change of phase is told as Followed.
func TestFollowingChangesNothing(t *testing.T) {
	m := newMem()
	c := &clock{t: time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)}
	var trs []*Transition
	tm := New(Config{Focus: 25 * time.Minute, Short: 5 * time.Minute, Long: 15 * time.Minute, LongEvery: 4}, m, c.now,
		func(_ State, tr *Transition) { trs = append(trs, tr) })
	tm.Start(0)
	saved := m.saved
	tm.SetFollowing(true)
	if !tm.Following() {
		t.Fatal("not following")
	}
	tm.Pause()
	tm.Stop("x")
	tm.Skip()
	tm.Extend(time.Minute)
	tm.SetConfig(Config{Focus: 50 * time.Minute, Short: 5 * time.Minute, Long: 15 * time.Minute, LongEvery: 4})
	c.jump(30 * time.Minute)
	tm.Tick()
	if m.saved != saved || len(m.sessions) != 1 || m.sessions[1].EndedAt.IsZero() == false {
		t.Fatalf("written while following: %+v %+v", m.saved, m.sessions)
	}
	n := len(trs)
	other := State{Phase: model.PhaseShortBreak, Next: model.PhaseFocus, StartedAt: c.t, EndsAt: c.t.Add(5 * time.Minute), RunStart: c.t, Planned: 5 * time.Minute, SessionID: 9}
	tm.Follow(other)
	if tm.State() != other || len(trs) != n+1 || trs[n] == nil || !trs[n].Followed || trs[n].From != model.PhaseFocus {
		t.Fatalf("followed: %+v %+v", tm.State(), trs[n:])
	}
	tm.Follow(other)
	if len(trs) != n+1 {
		t.Fatal("the same state told twice")
	}
	// Leading again: Restore runs it from the row, with the config set meanwhile.
	tm.Restore(other, c.t)
	if tm.Following() || tm.cfg.Focus != 50*time.Minute {
		t.Fatalf("still following, or the config lost: %v %v", tm.Following(), tm.cfg.Focus)
	}
	c.add(6 * time.Minute)
	tm.Tick()
	if tm.State().Phase != model.PhaseIdle || m.saved.Phase != model.PhaseIdle {
		t.Fatalf("not run after leading again: %+v", tm.State())
	}
}
