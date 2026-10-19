package ui

import (
	"sync"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/sound"
)

// cueAt is a cue played before (or at) the end of a phase.
type cueAt struct {
	before time.Duration
	cue    sound.Cue
}

// longBreakSoon is how long before the end of a long break it is announced.
const longBreakSoon = time.Minute

// phaseCues are the cues of a phase that runs for length:
//   - focus: a tick on each of the last three seconds, then a brighter
//     chime as it ends;
//   - short break: one soft sound as it ends;
//   - long break: a soft sound a minute before the end (if it is long
//     enough for that to mean something), a tick on each of the last three
//     seconds, then a sound as it ends.
func phaseCues(p model.Phase, length time.Duration) []cueAt {
	countdown := func(tick, end sound.Cue) []cueAt {
		return []cueAt{{3 * time.Second, tick}, {2 * time.Second, tick}, {time.Second, tick}, {0, end}}
	}
	switch p {
	case model.PhaseFocus:
		return countdown(sound.CueFocusTick, sound.CueFocusEnd)
	case model.PhaseShortBreak:
		return []cueAt{{0, sound.CueShortBreakEnd}}
	case model.PhaseLongBreak:
		cues := countdown(sound.CueBreakTick, sound.CueLongBreakEnd)
		if length >= 2*longBreakSoon {
			cues = append([]cueAt{{longBreakSoon, sound.CueLongBreakSoon}}, cues...)
		}
		return cues
	}
	return nil
}

// cueLate is how late a cue may still play. A timer that fires later than
// this (the computer slept through it) stays quiet rather than sounding
// out of place.
const cueLate = 1500 * time.Millisecond

// cuePlayer schedules the timer's sound cues. It is told every change of
// the Pomodoro state and plans the cues of the running phase from when it
// ends; pausing, skipping, stopping or extending the phase cancels them and
// plans them again.
type cuePlayer struct {
	mu      sync.Mutex
	play    func(sound.Cue)
	enabled func() bool
	flow    func() focus.FlowView // what Flow offers now (nil: no Flow cue)
	now     func() time.Time
	after   func(time.Duration, func()) (stop func())

	timers []func()
	gen    int // bumped by every update: a timer stopped too late does nothing
	// The end cue of the running phase, so that it still plays if the
	// timer's own tick ends the phase a moment before the cue's timer fires.
	end struct {
		phase  model.Phase
		at     time.Time
		cue    sound.Cue
		played bool
	}
}

func newCuePlayer(play func(sound.Cue), enabled func() bool) *cuePlayer {
	return &cuePlayer{play: play, enabled: enabled, now: time.Now,
		after: func(d time.Duration, f func()) func() { t := time.AfterFunc(d, f); return func() { t.Stop() } }}
}

// update plans the cues for the timer state st; tr is the phase change
// that led to it, if any.
func (c *cuePlayer) update(st focus.State, tr *focus.Transition) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, stop := range c.timers {
		stop()
	}
	c.timers = nil
	c.gen++
	if !c.enabled() {
		return
	}
	now := c.now().Round(0)

	if tr != nil && tr.Completed && tr.From == c.end.phase && !c.end.played && now.Sub(c.end.at) <= cueLate+time.Second {
		c.end.played = true // the phase ended a moment before its end cue's timer
		c.play(c.end.cue)
	}
	// The first focus session of a set, started by you (not run on into
	// from a break, which has its own sound).
	// (Flow has no set: each session started by hand is one.)
	if tr != nil && !tr.Completed && tr.To == model.PhaseFocus && tr.From != model.PhaseFocus &&
		(st.Cycle == 0 || st.Mode == focus.ModeFlow) && st.Running() {
		c.play(sound.CueStart)
	}

	c.end.phase = ""
	if !st.Running() {
		return
	}
	// Flow: a soft chime as the long break is earned.
	if st.Mode == focus.ModeFlow && st.Phase == model.PhaseFocus && c.flow != nil {
		if in := c.flow().LongIn; in > 0 {
			at, q, gen := now.Add(in), cueAt{before: -1, cue: sound.CueLongBreakSoon}, c.gen
			c.timers = append(c.timers, c.after(in, func() { c.fire(gen, at, q) }))
		}
	}
	for _, q := range phaseCues(st.Phase, st.EndsAt.Sub(st.StartedAt)) {
		at := st.EndsAt.Add(-q.before)
		if at.Before(now) {
			continue
		}
		q, gen := q, c.gen
		if q.before == 0 {
			c.end.phase, c.end.at, c.end.cue, c.end.played = st.Phase, at, q.cue, false
		}
		c.timers = append(c.timers, c.after(at.Sub(now), func() { c.fire(gen, at, q) }))
	}
}

func (c *cuePlayer) fire(gen int, at time.Time, q cueAt) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if late := c.now().Round(0).Sub(at); late > cueLate || late < -cueLate {
		return
	}
	if q.before == 0 {
		if c.end.played {
			return
		}
		c.end.played = true
	}
	c.play(q.cue)
}
