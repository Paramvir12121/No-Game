package app

import (
	"os"
	"sync"
	"time"

	"nogame/internal/store"
	"nogame/internal/system"
)

// The clock guard: setting Windows' clock forward mustn't end a block or a
// focus session early, nor back to get the day's pauses again. While
// No-Game runs, time is counted on from the computer's uptime, which goes
// on through sleep and can't be set; a jump of the clock by more than
// clockSlack is taken out (the skew), until Windows restarts.
const clockSlack = 2 * time.Minute

const kvClock = "clock.guard"

type clockGuard struct {
	mu       sync.Mutex
	wall     func() time.Time
	uptime   func() time.Duration
	boot     func() (uint32, bool) // which start of Windows this is
	on       bool
	skew     time.Duration // taken off the clock
	lastWall time.Time     // the clock (unguarded) when last checked
	lastUp   time.Duration // the uptime then
}

// clockState is what is kept between runs: within one Windows session the
// skew carries on.
type clockState struct {
	Wall time.Time     `json:"wall"`
	Up   time.Duration `json:"up"`
	Skew time.Duration `json:"skew"`
	Boot uint32        `json:"boot"` // Windows' boot ID then (0: unknown)
}

func newClockGuard() *clockGuard {
	return &clockGuard{wall: time.Now, uptime: system.Uptime, boot: system.BootID}
}

// wallNow is the clock as Windows says it. Go's times carry a monotonic
// reading, which time differences use when both have one: it is taken
// off, or a change of the clock would never show.
func (c *clockGuard) wallNow() time.Time { return c.wall().Round(0) }

// now is the clock with the jumps taken out.
func (c *clockGuard) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wallNow().Add(-c.skew)
}

// resume carries on from a state saved by an earlier run: within the same
// Windows session (the uptime has grown since), the clock is checked
// against it.
func (c *clockGuard) resume(st clockState, on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.on = on
	if !on || st.Wall.IsZero() || c.uptime() < st.Up {
		return // off, nothing saved, or Windows restarted since
	}
	if id, ok := c.bootID(); ok && st.Boot != 0 && id != st.Boot {
		return // Windows restarted since (uptime alone can't always tell)
	}
	c.skew, c.lastWall, c.lastUp = st.Skew, st.Wall, st.Up
}

// check compares the clock with the uptime since the last check and takes
// a jump out; it returns the jump (0 for none).
func (c *clockGuard) check() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	w, up := c.wallNow(), c.uptime()
	var jump time.Duration
	if c.on && !c.lastWall.IsZero() {
		expected := c.lastWall.Add(up - c.lastUp)
		if d := w.Sub(expected); d > clockSlack || d < -clockSlack {
			jump = d
			c.skew += d
		}
	}
	if !c.on {
		c.skew = 0
	}
	c.lastWall, c.lastUp = w, up
	return jump
}

func (c *clockGuard) setOn(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.on = on
}

func (c *clockGuard) state() clockState {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, _ := c.bootID()
	return clockState{Wall: c.lastWall, Up: c.lastUp, Skew: c.skew, Boot: id}
}

func (c *clockGuard) bootID() (uint32, bool) {
	if c.boot == nil {
		return 0, false
	}
	return c.boot()
}

// guardClock checks the clock (the service loop, every second).
func (s *Service) guardClock() {
	if s.clock == nil {
		return
	}
	s.clock.setOn(s.Settings().ClockGuard)
	if jump := s.clock.check(); jump != 0 {
		s.log.Warn("the clock was changed", "by", jump)
		s.notifier.Notify("The clock was changed",
			"No-Game keeps its own time until Windows restarts, so blocks, pauses and focus sessions keep theirs.")
		s.saveClock()
	}
}

func (s *Service) saveClock() {
	if s.clock == nil {
		return
	}
	if err := s.st.SetJSON(kvClock, s.clock.state()); err != nil {
		s.log.Error("save clock", "err", err)
	}
}

// GuardedNow is the time as the running app counts it, for code that runs
// outside it (the uninstall check, finishing a restore at start-up): the
// clock with any jump taken out, from the clock guard's record in the
// database at path (and a jump since). Without the record, or with the
// guard off, it is the clock.
func GuardedNow(path string) time.Time {
	return guardedNow(path, newClockGuard())
}

func guardedNow(path string, c *clockGuard) time.Time {
	if _, err := os.Stat(path); err != nil {
		return c.wallNow()
	}
	st, err := store.Open(path)
	if err != nil {
		return c.wallNow()
	}
	defer st.Close()
	set, err := st.Settings()
	if err != nil || !set.ClockGuard {
		return c.wallNow()
	}
	var cs clockState
	if ok, err := st.GetJSON(kvClock, &cs); err != nil || !ok {
		return c.wallNow()
	}
	c.resume(cs, true)
	c.check() // a jump since the record was saved
	return c.now()
}
