package focus

import (
	"encoding/json"
	"time"

	"nogame/internal/model"
)

// Flow is the stopwatch-style timer: focus counts up from zero (up to
// MaxFocus) and earns break time as it goes, one minute of break per
// EarnEvery of focus. Break time not taken is kept, for Keep after the
// session that earned it, up to MaxBreak. A break can only be taken after
// MinFocus of focus in the session; it lasts as long as the break time
// saved up, and ending it early keeps the rest for the next one. The long
// break unlocks after LongAfter of focus (within Keep) since the last one,
// and what is left of one ended early is added to the next long break.

// Mode is the kind of timer a phase belongs to.
type Mode string

const (
	ModePomodoro Mode = ""
	ModeFlow     Mode = "flow"
)

// ModeFrom maps the settings' timer name to a Mode.
func ModeFrom(name string) Mode {
	if name == model.TimerFlow {
		return ModeFlow
	}
	return ModePomodoro
}

// FlowConfig holds Flow's lengths and rules.
type FlowConfig struct {
	MaxFocus  time.Duration // a focus session ends here
	MaxBreak  time.Duration // the most short break time that can be saved up
	EarnEvery time.Duration // focus that earns one minute of break
	MinFocus  time.Duration // focus in a session before a break can be taken
	Long      time.Duration // the long break
	LongAfter time.Duration // focus that unlocks the long break
	Keep      time.Duration // how long break time not taken is kept
}

// Lot is an amount of time earned at At.
type Lot struct {
	D  time.Duration `json:"d"`
	At time.Time     `json:"at"`
}

// maxLots bounds a Lots: once full, the two oldest are merged (keeping the
// older time, so nothing lives longer than it should).
const maxLots = 16

// Lots are amounts of time, oldest first. A fixed array keeps State
// comparable.
type Lots struct {
	n int
	l [maxLots]Lot
}

func (s Lots) MarshalJSON() ([]byte, error) { return json.Marshal(s.l[:s.n]) }

func (s *Lots) UnmarshalJSON(b []byte) error {
	var l []Lot
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	*s = Lots{}
	for _, x := range l {
		s.add(x.D, x.At)
	}
	return nil
}

// Len is the number of lots.
func (s Lots) Len() int { return s.n }

func (s *Lots) add(d time.Duration, at time.Time) {
	if d <= 0 {
		return
	}
	if s.n == maxLots {
		s.l[0].D += s.l[1].D
		copy(s.l[1:], s.l[2:s.n])
		s.n--
	}
	s.l[s.n] = Lot{d, at}
	s.n++
}

func (s Lots) sum() time.Duration {
	var d time.Duration
	for _, x := range s.l[:s.n] {
		d += x.D
	}
	return d
}

// take removes d, oldest first.
func (s *Lots) take(d time.Duration) {
	for d > 0 && s.n > 0 {
		if s.l[0].D > d {
			s.l[0].D -= d
			return
		}
		d -= s.l[0].D
		s.drop(1)
	}
}

// cap trims the oldest time so that at most max is left.
func (s *Lots) cap(max time.Duration) {
	if over := s.sum() - max; over > 0 {
		s.take(over)
	}
}

// expire drops the lots earned before since.
func (s *Lots) expire(since time.Time) {
	i := 0
	for i < s.n && s.l[i].At.Before(since) {
		i++
	}
	s.drop(i)
}

func (s *Lots) drop(k int) {
	copy(s.l[:], s.l[k:s.n])
	for i := s.n - k; i < s.n; i++ {
		s.l[i] = Lot{}
	}
	s.n -= k
}

// Bank is Flow's saved-up time.
type Bank struct {
	Breaks Lots `json:"breaks"`        // short break time not taken yet
	Long   Lot  `json:"long,omitzero"` // left of a long break ended early
	Focus  Lots `json:"focus"`         // focus since the last long break, toward the next
}

// expire forgets what was earned more than keep before now.
func (b *Bank) expire(now time.Time, keep time.Duration) {
	since := now.Add(-keep)
	b.Breaks.expire(since)
	b.Focus.expire(since)
	if b.Long.At.Before(since) {
		b.Long = Lot{}
	}
}

// earn is the break time d of focus earns.
func (c FlowConfig) earn(d time.Duration) time.Duration {
	if c.EarnEvery <= 0 || d <= 0 {
		return 0
	}
	return time.Duration(float64(d) * float64(time.Minute) / float64(c.EarnEvery))
}

// FlowView is what Flow offers now.
type FlowView struct {
	Focused   time.Duration // this focus session so far
	Break     time.Duration // the short break that can be taken (this session's earnings included)
	Long      time.Duration // the long break's length (with what is left of the last one)
	LongIn    time.Duration // focus still needed to unlock the long break; 0 = unlocked
	BreakIn   time.Duration // focus still needed in this session before a break; 0 = allowed
	CanBreak  bool          // a short break can be taken now
	CanLong   bool          // the long break can be taken now
	Expiring  time.Duration // the saved break time that expires first…
	ExpiresAt time.Time     // …and when
}

// Elapsed is how long the phase has run at now, pauses left out.
func (s State) Elapsed(now time.Time) time.Duration {
	if !s.Active() {
		return 0
	}
	ref := now
	if s.Paused {
		ref = s.PausedAt
	}
	d := ref.Sub(s.StartedAt) - s.PausedTotal
	if max := s.EndsAt.Sub(s.StartedAt) - s.PausedTotal; d > max {
		d = max
	}
	return max(d, 0)
}

// Flow reports what Flow offers now.
func (t *Timer) Flow() FlowView {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.flowView(t.now().Round(0))
}

// flowView: caller holds the lock.
func (t *Timer) flowView(now time.Time) FlowView {
	c, b := t.cfg.Flow, t.st.Bank
	b.expire(now, c.Keep)
	var v FlowView
	focusing := t.st.Mode == ModeFlow && t.st.Phase == model.PhaseFocus
	if focusing {
		v.Focused = t.st.Elapsed(now)
	}
	v.Break = min(b.Breaks.sum()+c.earn(v.Focused), c.MaxBreak)
	v.Long = c.Long + b.Long.D
	v.LongIn = max(c.LongAfter-b.Focus.sum()-v.Focused, 0)
	if focusing {
		// Never more than a whole session, or no break could be taken.
		v.BreakIn = max(min(c.MinFocus, c.MaxFocus)-v.Focused, 0)
		v.CanBreak = v.BreakIn == 0 && v.Break >= time.Second
		v.CanLong = v.BreakIn == 0 && v.LongIn == 0
	}
	if b.Breaks.n > 0 {
		v.Expiring, v.ExpiresAt = b.Breaks.l[0].D, b.Breaks.l[0].At.Add(c.Keep)
	}
	return v
}

// flowLength is the length of Flow phase p begun at now. Caller holds the
// lock.
func (t *Timer) flowLength(p model.Phase, now time.Time) time.Duration {
	c := t.cfg.Flow
	t.st.Bank.expire(now, c.Keep)
	switch p {
	case model.PhaseShortBreak:
		return min(t.st.Bank.Breaks.sum(), c.MaxBreak)
	case model.PhaseLongBreak:
		return c.Long + t.st.Bank.Long.D
	}
	return c.MaxFocus
}

// flowFinish settles the bank as a Flow phase that ran worked ends at end.
// Caller holds the lock.
func (t *Timer) flowFinish(st State, end time.Time, worked time.Duration) {
	c, b := t.cfg.Flow, &t.st.Bank
	switch st.Phase {
	case model.PhaseFocus:
		b.Focus.add(worked, end)
		b.Breaks.add(c.earn(worked), end)
		b.Breaks.cap(c.MaxBreak)
	case model.PhaseShortBreak:
		// Taken from the oldest first, before what expired during the
		// break is dropped: that is the time the break used up.
		b.Breaks.take(worked)
	case model.PhaseLongBreak:
		// What is left is added to the next long break, up to one more.
		if left := st.Planned - worked; left >= time.Second {
			b.Long = Lot{min(left, c.Long), end}
		}
	}
	b.expire(end, c.Keep)
}

// flowNext is the phase that follows a Flow focus session once it is
// settled (flowFinish): the long break if it is unlocked, else a short
// break if there is break time, else more focus. Caller holds the lock.
func (t *Timer) flowNext(now time.Time) model.Phase {
	c, b := t.cfg.Flow, t.st.Bank
	b.expire(now, c.Keep)
	switch {
	case b.Focus.sum() >= c.LongAfter:
		return model.PhaseLongBreak
	case min(b.Breaks.sum(), c.MaxBreak) >= time.Second:
		return model.PhaseShortBreak
	}
	return model.PhaseFocus
}

// TakeBreak ends a Flow focus session and starts a break with the break
// time saved up (the long break if long), if the session has run long
// enough. It reports whether a break started.
func (t *Timer) TakeBreak(long bool) bool {
	ok := false
	t.do(func(now time.Time) *Transition {
		v := t.flowView(now)
		if long && !v.CanLong || !long && !v.CanBreak {
			return nil
		}
		ok = true
		p := model.PhaseShortBreak
		if long {
			p = model.PhaseLongBreak
		}
		t.finish(now, true, "")
		t.begin(p, now)
		return &Transition{From: model.PhaseFocus, To: p}
	})
	return ok
}

// EndBreak ends a Flow break early and goes back to focus; the break time
// left is kept for the next break of its kind.
func (t *Timer) EndBreak() {
	t.do(func(now time.Time) *Transition {
		if t.st.Mode != ModeFlow || !t.st.Phase.IsBreak() {
			return nil
		}
		from := t.st.Phase
		t.finish(now, false, "ended early")
		t.begin(model.PhaseFocus, now)
		return &Transition{From: from, To: model.PhaseFocus}
	})
}
