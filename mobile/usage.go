package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"nogame/internal/stats"
)

// How the phone tracks its use (docs/android/DESIGN.md, section 4): the
// Kotlin app reads Android's usage events for a window of time and hands
// them over as they are; the core turns them into time per app per day.
// Each window starts where the last ended (UsageFrom), and the app in
// front when a window ends is carried into the next, so time is counted
// once and an app used across the boundary isn't lost.

// KV keys for the reading's progress.
const (
	kvUsageUntil   = "usage.until"   // unix ms: read up to here
	kvUsageCurrent = "usage.current" // the app in front when reading stopped
)

// HomeLabel is the name the home screen (the launcher) is counted under.
const HomeLabel = "Home screen"

// UsageEvent is one of Android's usage events, as Kotlin passes it.
type UsageEvent struct {
	T   string `json:"t"`   // "resumed", "paused", "screen_off" or "screen_on"
	Pkg string `json:"pkg"` // the app (resumed, paused)
	At  int64  `json:"at"`  // unix ms
}

// UsageBatch is one reading: the events from From to To.
type UsageBatch struct {
	From   int64             `json:"from"`   // unix ms: UsageFrom
	To     int64             `json:"to"`     // unix ms: now
	Self   string            `json:"self"`   // No-Game's own package, not counted
	Home   string            `json:"home"`   // the launcher's package, counted as HomeLabel
	Events []UsageEvent      `json:"events"` // in any order
	Labels map[string]string `json:"labels"` // app → its name, for the apps in Events
}

// UsageFrom is where the next reading starts (unix ms): where the last
// ended, or the start of today the first time.
func (c *Core) UsageFrom() int64 {
	v, ok, err := c.st.GetKV(kvUsageUntil)
	if err == nil && ok {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
			return ms
		}
	}
	return stats.StartOfDay(time.Now()).UnixMilli()
}

// AddUsage records a reading (a UsageBatch in JSON). Events before where
// the last reading ended are left out, so a window read twice counts once.
func (c *Core) AddUsage(batchJSON string) error {
	var b UsageBatch
	if err := json.Unmarshal([]byte(batchJSON), &b); err != nil {
		return fmt.Errorf("a usage reading: %w", err)
	}
	from := max(b.From, c.UsageFrom())
	if b.To <= from {
		return nil // nothing new
	}
	current, _, _ := c.st.GetKV(kvUsageCurrent)
	if b.From < from {
		current = "" // a window read again: what was in front is already counted
	}
	spans, last := buildSpans(b.Events, from, b.To, current)
	byDay := map[string]map[string]int64{}
	for _, s := range spans {
		if s.app == b.Self || s.app == "" {
			continue
		}
		for day, ms := range splitDays(s.start, s.end) {
			if byDay[day] == nil {
				byDay[day] = map[string]int64{}
			}
			byDay[day][s.app] += ms
		}
	}
	secs := map[string]map[string]int{}
	for day, apps := range byDay {
		secs[day] = map[string]int{}
		for app, ms := range apps {
			secs[day][app] = int((ms + 500) / 1000)
		}
	}
	labels := map[string]string{}
	for app, l := range b.Labels {
		if app != b.Self && l != "" {
			labels[app] = l
		}
	}
	if b.Home != "" {
		labels[b.Home] = HomeLabel
	}
	return c.st.RecordAppUsage(secs, labels, map[string]string{
		kvUsageUntil:   strconv.FormatInt(b.To, 10),
		kvUsageCurrent: last,
	})
}

type span struct {
	app        string
	start, end int64 // unix ms
}

// buildSpans turns events into the time each app was in front, from
// from to to. current is the app in front at from (carried from the last
// reading, or "" if unknown); last is the one in front at to.
func buildSpans(events []UsageEvent, from, to int64, current string) (spans []span, last string) {
	evs := slices.Clone(events)
	slices.SortStableFunc(evs, func(a, b UsageEvent) int {
		switch {
		case a.At < b.At:
			return -1
		case a.At > b.At:
			return 1
		}
		return 0
	})
	cur, since := current, from
	opened := current != "" // something known to be in front in this window
	closeAt := func(at int64) {
		if cur != "" && at > since {
			spans = append(spans, span{cur, since, at})
		}
		cur = ""
	}
	for _, e := range evs {
		if e.At < from || e.At >= to {
			continue
		}
		switch e.T {
		case "resumed":
			closeAt(e.At)
			cur, since, opened = e.Pkg, e.At, true
		case "paused":
			switch {
			case cur == e.Pkg:
				closeAt(e.At)
			case cur == "" && !opened:
				// The first reading: an app already in front when it began.
				spans = append(spans, span{e.Pkg, from, e.At})
			}
			opened = true
		case "screen_off":
			closeAt(e.At)
			opened = true
		}
	}
	last = cur
	closeAt(to)
	return spans, last
}

// splitDays splits a span at local midnights: day (YYYY-MM-DD) → ms.
func splitDays(start, end int64) map[string]int64 {
	out := map[string]int64{}
	for start < end {
		t := time.UnixMilli(start)
		next := stats.AddDays(stats.StartOfDay(t), 1).UnixMilli()
		stop := min(end, next)
		out[t.Format(stats.DayLayout)] += stop - start
		start = stop
	}
	return out
}

// AppTime is one app's time, as UsageJSON gives it.
type AppTime struct {
	App   string `json:"app"`
	Label string `json:"label"`
	Sec   int    `json:"sec"`
}

// DayTime is one day's screen time.
type DayTime struct {
	Day string `json:"day"` // YYYY-MM-DD
	Sec int    `json:"sec"`
}

// Usage is the phone's use over some days, as UsageJSON gives it.
type Usage struct {
	TotalSec int       `json:"total_sec"`
	Days     []DayTime `json:"days"` // each day, oldest first
	Apps     []AppTime `json:"apps"` // the most used first
}

// UsageJSON is the phone's use over the last days days (today one), as a
// Usage in JSON.
func (c *Core) UsageJSON(days int) (string, error) {
	u, err := c.usage(time.Now(), days)
	if err != nil {
		return "", err
	}
	return mustJSON(u), nil
}

func (c *Core) usage(now time.Time, days int) (Usage, error) {
	if days < 1 {
		return Usage{}, errors.New("days must be 1 or more")
	}
	today := stats.StartOfDay(now)
	first := stats.AddDays(today, -(days - 1))
	rows, err := c.st.AppUsageBetween(first.Format(stats.DayLayout), today.Format(stats.DayLayout))
	if err != nil {
		return Usage{}, err
	}
	labels, err := c.st.AppLabels()
	if err != nil {
		return Usage{}, err
	}
	u := Usage{Days: []DayTime{}, Apps: []AppTime{}}
	perDay := map[string]int{}
	perApp := map[string]int{}
	for _, r := range rows {
		perDay[r.Day] += r.Seconds
		perApp[r.Exe] += r.Seconds
		u.TotalSec += r.Seconds
	}
	for d := first; !d.After(today); d = stats.AddDays(d, 1) {
		day := d.Format(stats.DayLayout)
		u.Days = append(u.Days, DayTime{Day: day, Sec: perDay[day]})
	}
	for app, sec := range perApp {
		label := labels[app]
		if label == "" {
			label = app
		}
		u.Apps = append(u.Apps, AppTime{App: app, Label: label, Sec: sec})
	}
	slices.SortFunc(u.Apps, func(a, b AppTime) int {
		if a.Sec != b.Sec {
			return b.Sec - a.Sec
		}
		if a.Label < b.Label {
			return -1
		}
		return 1
	})
	return u, nil
}

// DesktopUsageJSON is the paired desktop's screen time over the last days
// days (today one), as sync brought it: an app.OtherUsage in JSON.
func (c *Core) DesktopUsageJSON(days int) (string, error) {
	u, err := c.svc.OtherDeviceUsage("", time.Now(), days)
	if err != nil {
		return "", err
	}
	return mustJSON(u), nil
}
