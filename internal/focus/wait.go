package focus

import (
	"time"

	"nogame/internal/model"
)

// A break that ends leaves the timer waiting for the next focus session:
// State.Wait says which break ended and when. The wait ends when focus
// begins again (started by the user, or on its own RestartAfter the break
// with Config.AutoStartFocus), with Done for now, or after WaitMax with
// neither; each wait is recorded (Store.RecordBreakReturn), so Stats can
// show how long coming back takes. While it lasts, blocking can carry on
// (the service's choice) and the UI shows how long it has been.

// RestartAfter is how long after a break focus starts on its own, when the
// settings say it should: a minute to come back to the desk, or to choose
// Done for now.
const RestartAfter = time.Minute

// WaitMax is how long a wait after a break lasts with no focus: after it,
// the break wasn't come back from.
const WaitMax = 2 * time.Hour

// Wait is the wait after a break.
type Wait struct {
	Break     model.Phase `json:"break"` // the break that ended
	EndedAt   time.Time   `json:"ended_at"`
	RestartAt time.Time   `json:"restart_at,omitzero"` // focus starts on its own then; zero: it doesn't
}

// On reports whether the timer waits after a break.
func (w Wait) On() bool { return !w.EndedAt.IsZero() }

// Until is when the wait ends with no focus.
func (w Wait) Until() time.Time { return w.EndedAt.Add(WaitMax) }

// waitAfter starts the wait after break b, which ended at end. Caller
// holds the lock; the timer is idle, focus next.
func (t *Timer) waitAfter(b model.Phase, end time.Time) {
	t.st.Wait = Wait{Break: b, EndedAt: end}
	if t.cfg.AutoStartFocus {
		t.st.Wait.RestartAt = end.Add(RestartAfter)
	}
}

// endWait ends the wait at at, as outcome says, and records it. Caller
// holds the lock.
func (t *Timer) endWait(at time.Time, outcome model.ReturnOutcome) {
	w := t.st.Wait
	if !w.On() {
		return
	}
	t.st.Wait = Wait{}
	r := model.BreakReturn{Break: w.Break, Mode: string(t.st.Mode), EndedAt: w.EndedAt, ClosedAt: later(at, w.EndedAt), Outcome: outcome}
	t.write(func() {
		if err := t.store.RecordBreakReturn(r); err != nil {
			t.log.Error("record break return", "err", err)
		}
	})
}

// tickWait starts focus on its own when the wait says so, or ends a wait
// that ran out. A start missed by much (the computer slept) doesn't
// happen: the wait goes on, for the user to answer. Caller holds the lock.
func (t *Timer) tickWait(now time.Time) *Transition {
	w := t.st.Wait
	switch {
	case !now.Before(w.Until()):
		t.endWait(w.Until(), model.ReturnLapsed)
	case !w.RestartAt.IsZero() && !now.Before(w.RestartAt):
		if now.Sub(w.RestartAt) > sleepGap {
			t.st.Wait.RestartAt = time.Time{}
			return nil
		}
		t.endWait(now, model.ReturnAuto)
		t.begin(model.PhaseFocus, now)
		return &Transition{From: model.PhaseIdle, To: model.PhaseFocus}
	}
	return nil
}

// DoneForNow ends the wait after a break with no focus: no more sessions
// for now.
func (t *Timer) DoneForNow() {
	t.do(func(now time.Time) *Transition {
		if !t.st.Active() {
			t.endWait(now, model.ReturnDone)
		}
		return nil
	})
}
