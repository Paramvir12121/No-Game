// Package tracker records which app is in the foreground. It samples every
// few seconds, skips time when the user is idle, aggregates in memory and
// writes one upsert per minute. All data stays on this computer.
package tracker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"nogame/internal/platform"
)

// Sink receives aggregated seconds per exe for a local day.
type Sink interface {
	AddAppUsage(day string, secs map[string]int) error
}

// Tracker samples the foreground window.
type Tracker struct {
	ctl    platform.Controller
	sink   Sink
	now    func() time.Time
	sample time.Duration
	flush  time.Duration

	mu      sync.Mutex
	enabled bool
	idleMax time.Duration
	pending map[string]map[string]int // day → exe → seconds
	names   map[uint32]string         // pid → exe cache
	current string                    // exe in foreground at last sample ("" if idle/unknown)
}

// New creates a tracker.
func New(ctl platform.Controller, sink Sink, now func() time.Time) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{ctl: ctl, sink: sink, now: now, sample: 2 * time.Second, flush: time.Minute,
		idleMax: 2 * time.Minute, pending: map[string]map[string]int{}, names: map[uint32]string{}}
}

// Configure turns tracking on/off and sets the idle threshold.
func (t *Tracker) Configure(enabled bool, idle time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.enabled = enabled
	if idle > 0 {
		t.idleMax = idle
	}
	if !enabled {
		t.current = ""
	}
}

// Current returns the exe in the foreground at the last sample.
func (t *Tracker) Current() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.current
}

// Sample takes one sample worth d of time.
func (t *Tracker) Sample(d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.enabled {
		return
	}
	t.current = ""
	if t.ctl.IdleTime() >= t.idleMax {
		return
	}
	pid := t.ctl.ForegroundPID()
	if pid == 0 {
		return
	}
	exe, ok := t.names[pid]
	if !ok {
		path, err := t.ctl.ImagePath(pid)
		if err != nil {
			return
		}
		exe = platform.ExeBase(path)
		if len(t.names) > 512 {
			t.names = map[uint32]string{}
		}
		t.names[pid] = exe
	}
	t.current = exe
	day := t.now().Format("2006-01-02")
	if t.pending[day] == nil {
		t.pending[day] = map[string]int{}
	}
	t.pending[day][exe] += int(d.Seconds())
}

// Flush writes pending samples.
func (t *Tracker) Flush() error {
	t.mu.Lock()
	pending := t.pending
	t.pending = map[string]map[string]int{}
	t.mu.Unlock()
	for day, m := range pending {
		if err := t.sink.AddAppUsage(day, m); err != nil {
			return err
		}
	}
	return nil
}

// Run samples until ctx is done, then flushes.
func (t *Tracker) Run(ctx context.Context) {
	tick := time.NewTicker(t.sample)
	defer tick.Stop()
	last := time.Now()
	lastFlush := last
	for {
		select {
		case <-ctx.Done():
			t.Flush()
			return
		case now := <-tick.C:
			d := now.Sub(last)
			last = now
			if d > 3*t.sample { // woke from sleep: don't credit the gap
				d = t.sample
			}
			t.Sample(d)
			if now.Sub(lastFlush) >= t.flush {
				lastFlush = now
				if err := t.Flush(); err != nil {
					slog.Error("flush app usage", "err", err)
				}
			}
		}
	}
}
