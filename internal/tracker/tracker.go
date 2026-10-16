// Package tracker records which app is in the foreground and, for a
// browser, which website it shows (the site only, never the full link). It
// samples every few seconds, skips time when the user is idle, aggregates in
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

	mu      sync.Mutex
	enabled bool
	idleMax time.Duration
	pending map[string]map[string]int // day → exe → seconds
	sites   map[string]map[string]int // day → site → seconds
	names   map[uint32]string         // pid → exe cache
	current string                    // exe in foreground at last sample ("" if idle/unknown)
	site    string                    // website in foreground at last sample
	carry   time.Duration             // the part of a second not yet credited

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
		idleMax: 2 * time.Minute, pending: map[string]map[string]int{}, sites: map[string]map[string]int{}, names: map[uint32]string{}}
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
	defer t.mu.Unlock()
	if !t.enabled && !t.trackSites {
		return
	}
	t.current, t.site = "", ""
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

// Flush writes pending samples.
func (t *Tracker) Flush() error {
	t.mu.Lock()
	pending, sites := t.pending, t.sites
	t.pending, t.sites = map[string]map[string]int{}, map[string]map[string]int{}
	t.mu.Unlock()
	for day, m := range pending {
		if err := t.sink.AddAppUsage(day, m); err != nil {
			return err
		}
	}
	for day, m := range sites {
		if err := t.sink.AddSiteUsage(day, m); err != nil {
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
