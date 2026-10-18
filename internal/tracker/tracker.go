// Package tracker records which app is in the foreground and, for a
// browser, which website it shows (the site only, never the full link). It
// samples every few seconds, skips time when the user is idle (no keyboard,
// mouse or game controller input, and nothing full screen), aggregates in
// memory and writes one upsert per minute. All data stays on this computer.
package tracker

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"nogame/internal/platform"
	"nogame/internal/policy"
)

// Sink receives aggregated seconds per exe, and per website, for a local day.
type Sink interface {
	AddAppUsage(day string, secs map[string]int) error
	AddSiteUsage(day string, secs map[string]int) error
}

// Tracker samples the foreground window.
type Tracker struct {
	ctl    platform.Controller
	sink   Sink
	now    func() time.Time
	sample time.Duration
	flush  time.Duration

	// flushMu is held while a flush writes, so Forget can't run in the
	// middle of one (the flush would write back what Forget dropped).
	flushMu sync.Mutex

	mu      sync.Mutex
	enabled bool
	idleMax time.Duration
	pending map[string]map[string]int // day → exe → seconds
	sites   map[string]map[string]int // day → site → seconds
	current string                    // exe in foreground at last sample ("" if idle/unknown)
	site    string                    // website in foreground at last sample
	carry   time.Duration             // the part of a second not yet credited
	lastPad time.Time                 // when a game controller was last in use

	// Websites
	trackSites   bool
	skipPrivate  bool
	countPrivate bool
	never        []string
}

// New creates a tracker.
func New(ctl platform.Controller, sink Sink, now func() time.Time) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{ctl: ctl, sink: sink, now: now, sample: 2 * time.Second, flush: time.Minute,
		idleMax: 2 * time.Minute, pending: map[string]map[string]int{}, sites: map[string]map[string]int{}}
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

// ConfigureSites sets how websites are tracked: at all, whether private
// windows are skipped (their site is not recorded) and, if so, whether they
// still count as browser time, and the sites never recorded.
func (t *Tracker) ConfigureSites(enabled, skipPrivate, countPrivate bool, never []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.trackSites, t.skipPrivate, t.countPrivate = enabled, skipPrivate, countPrivate
	t.never = nil
	for _, n := range never {
		if d, err := policy.NormalizeDomain(n); err == nil {
			t.never = append(t.never, d)
		}
	}
}

// CurrentSite returns the website in the foreground at the last sample.
func (t *Tracker) CurrentSite() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.site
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
	on, idleMax, lastPad := t.enabled || t.trackSites, t.idleMax, t.lastPad
	t.mu.Unlock()
	if !on {
		return
	}
	away := t.away(idleMax, &lastPad)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastPad = lastPad
	if !t.enabled && !t.trackSites { // turned off meanwhile
		return
	}
	t.current, t.site = "", ""
	if away {
		return
	}
	pid := t.ctl.ForegroundPID()
	if pid == 0 {
		return
	}
	// Read the path every time: Windows reuses PIDs, so a cache by PID
	// credits a new app's time to the one that had its PID before. The
	// lookup is cheap (one OpenProcess every 2 s).
	path, err := t.ctl.ImagePath(pid)
	if err != nil {
		return
	}
	exe := platform.ExeBase(path)
	site, count := t.siteOf(pid, exe)
	if !count {
		return
	}
	t.current, t.site = exe, site
	// Samples are about 2 s apart but never exactly: crediting whole seconds
	// would drop 1.99 s to 1 s. Carry the fraction to the next sample.
	d += t.carry
	secs := int(d / time.Second)
	t.carry = d - time.Duration(secs)*time.Second
	day := t.now().Format("2006-01-02")
	if t.enabled { // app tracking; websites can be tracked without it
		if t.pending[day] == nil {
			t.pending[day] = map[string]int{}
		}
		t.pending[day][exe] += secs
	}
	if site != "" {
		if t.sites[day] == nil {
			t.sites[day] = map[string]int{}
		}
		t.sites[day][site] += secs
	}
}

// away reports whether the user has been idle for idleMax. Keyboard and
// mouse idle time misses a game controller, so using one restarts the idle
// clock (*lastPad is when it was last used), and a full-screen window (a
// game, a video) counts as in use. The calls are made without the lock:
// they ask the OS. The controller is polled every sample so a change is
// seen when it happens; full screen is only asked about when idle.
func (t *Tracker) away(idleMax time.Duration, lastPad *time.Time) bool {
	now := t.now()
	if t.ctl.GamepadInput() {
		*lastPad = now
	}
	idle := t.ctl.IdleTime()
	if !lastPad.IsZero() {
		idle = min(idle, now.Sub(*lastPad))
	}
	return idle >= idleMax && !t.ctl.FullScreen()
}

// siteOf is the website a browser in the foreground shows, if it is to be
// recorded, and whether the time counts at all (a private window may not).
// A window that can't be read records no site.
func (t *Tracker) siteOf(pid uint32, exe string) (site string, count bool) {
	if !t.trackSites || !platform.IsBrowser(exe) {
		return "", true
	}
	br, ok := t.ctl.(platform.BrowserReader)
	if !ok {
		return "", true
	}
	tab := br.ForegroundTab(pid, exe)
	if !tab.Known {
		return "", true
	}
	if tab.Private && t.skipPrivate {
		return "", t.countPrivate
	}
	s, ok := SiteFromAddress(tab.Address)
	if !ok {
		return "", true
	}
	for _, n := range t.never {
		if s == n || strings.HasSuffix(s, "."+n) {
			return "", true
		}
	}
	return s, true
}

// SiteFromAddress turns a browser's address bar text into the site to
// record ("youtube.com/watch?v=…" → "youtube.com"). Search text being typed,
// the browser's own pages (chrome://, about:) and files are not sites.
func SiteFromAddress(a string) (string, bool) {
	a = strings.TrimSpace(a)
	if a == "" || strings.ContainsAny(a, " \t") {
		return "", false
	}
	l := strings.ToLower(a)
	if i := strings.Index(l, "://"); i >= 0 {
		if scheme := l[:i]; scheme != "http" && scheme != "https" {
			return "", false
		}
	} else if strings.Contains(l, ":") && !strings.Contains(strings.SplitN(l, "/", 2)[0], ".") {
		return "", false // about:blank, edge:… without slashes
	}
	d, err := policy.NormalizeDomain(a)
	if err != nil {
		return "", false
	}
	return d, true
}

// Flush writes pending samples. What couldn't be written is kept for the
// next flush.
func (t *Tracker) Flush() error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.Lock()
	pending, sites := t.pending, t.sites
	t.pending, t.sites = map[string]map[string]int{}, map[string]map[string]int{}
	t.mu.Unlock()
	err := write(pending, t.sink.AddAppUsage)
	if err == nil {
		err = write(sites, t.sink.AddSiteUsage)
	}
	if err != nil {
		t.mu.Lock()
		merge(t.pending, pending)
		merge(t.sites, sites)
		t.mu.Unlock()
	}
	return err
}

// write hands each day to fn, removing the days written from m, so m is
// left with what still has to be written.
func write(m map[string]map[string]int, fn func(string, map[string]int) error) error {
	for day, secs := range m {
		if err := fn(day, secs); err != nil {
			return err
		}
		delete(m, day)
	}
	return nil
}

func merge(into, from map[string]map[string]int) {
	for day, secs := range from {
		if into[day] == nil {
			into[day] = map[string]int{}
		}
		for k, v := range secs {
			into[day][k] += v
		}
	}
}

// ForgetApp drops the time of exe ("" for every app) not written yet, so
// the next flush doesn't bring back history that was just deleted. Call it
// before deleting the recorded time.
func (t *Tracker) ForgetApp(exe string) {
	t.forget(func(m *Tracker) map[string]map[string]int { return m.pending }, func(k string) bool { return exe == "" || k == exe })
}

// ForgetSite is ForgetApp for a website, subdomains included ("" for
// every site).
func (t *Tracker) ForgetSite(site string) {
	t.forget(func(m *Tracker) map[string]map[string]int { return m.sites }, func(k string) bool {
		return site == "" || k == site || strings.HasSuffix(k, "."+site)
	})
}

func (t *Tracker) forget(which func(*Tracker) map[string]map[string]int, match func(string) bool) {
	t.flushMu.Lock() // wait for a flush in progress
	defer t.flushMu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, secs := range which(t) {
		for k := range secs {
			if match(k) {
				delete(secs, k)
			}
		}
	}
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
