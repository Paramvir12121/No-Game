// Package stats aggregates recorded data for the dashboard. All bucketing
// is by local day/hour in the location of the times passed in; data volumes
// for one person are small, so it aggregates in Go rather than in SQL.
package stats

import (
	"encoding/csv"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// DayLayout is the key format for days.
const DayLayout = "2006-01-02"

// StartOfDay returns the first instant of t's date: midnight, or where
// midnight doesn't exist because summer time starts at 00:00 (Chile, Cuba,
// Paraguay, Egypt), the moment the clocks jump forward. Go turns a missing
// midnight into 23:00 the day before, which would put a day's start on the
// previous date.
func StartOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	s := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	if s.Day() != d {
		_, s = s.ZoneBounds() // the end of the zone in effect: the jump
	}
	return s
}

// AddDays moves t by n calendar days. The start of a day gives the start of
// that day; another time keeps its clock time (moved past the jump if the
// clocks skip it that day). It goes by date, so a day that starts at 01:00
// doesn't shift the days after it.
func AddDays(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	day := time.Date(y, m, d+n, 12, 0, 0, 0, t.Location()) // noon always exists
	if t.Equal(StartOfDay(t)) {
		return StartOfDay(day)
	}
	y, m, d = day.Date()
	out := time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	if out.Day() != d { // in the gap before the clocks jump forward
		h, mi, sec := t.Clock()
		out = StartOfDay(day).Add(time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute +
			time.Duration(sec)*time.Second + time.Duration(t.Nanosecond()))
	}
	return out
}

// ParseDay reads a day key (DayLayout) as the start of that day in loc.
func ParseDay(s string, loc *time.Location) (time.Time, error) {
	t, err := time.Parse(DayLayout, s)
	if err != nil {
		return time.Time{}, err
	}
	return StartOfDay(time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, loc)), nil
}

// Named is a labelled number.
type Named struct {
	Name  string
	Value int
}

// TaskStat is time and pomodoros per task.
type TaskStat struct {
	TaskID        int64
	Title         string
	Seconds       int
	Pomodoros     int
	EstimatePomos int
}

// UsageDay is foreground time by category for one day.
type UsageDay struct {
	Productive, Neutral, Distracting int
}

// Report is everything the Stats page shows for a range of days.
type Report struct {
	From, To time.Time // [From, To) local midnights
	Days     []time.Time

	FocusSec     []int // pomodoro + manual time per day
	ScheduledSec []int // time inside scheduled blocks per day
	Pomodoros    []int // completed focus phases per day
	TasksDone    []int // daily tasks ticked and to-dos completed, per day
	TasksMissed  []int // daily tasks not ticked and to-dos past their due date, per day
	Blocks       []int
	Usage        []UsageDay // computer time by category: apps, with browser time on categorised sites counted by the site

	HourWeekday [7][24]int // focus seconds by weekday (0=Sun) and hour

	ByTask         []TaskStat
	Interruptions  []Named
	BlocksByApp    []Named
	BlocksBySource []Named
	TopApps        []Named
	TopSites       []Named // websites by time in the foreground browser

	TotalFocusSec int
	// Productive computer time (apps and websites marked productive),
	// tracked apart from focus time.
	TotalProductiveSec  int
	AvgProductivePerDay int
	BestProductiveDay   time.Time
	BestProductiveSec   int
	TotalPomodoros      int
	TotalTasksDone      int
	TotalMissed         int
	TotalBlocks         int
	FocusPhases         int // all focus phases, completed or not
	CompletionRate      float64
	AvgFocusPerDay      int
	BestDay             time.Time
	BestDaySec          int
	// AvgDays is how many days the daily averages divide by: the range's,
	// or fewer when it starts before the user started (see AverageSince).
	AvgDays int
}

// Source is what Compute reads. *store.Store satisfies it.
type Source interface {
	TimeEntriesOverlapping(from, to time.Time) ([]model.TimeEntry, error)
	FocusSessionsBetween(from, to time.Time) ([]model.FocusSession, error)
	BlockEventsBetween(from, to time.Time) ([]model.BlockEvent, error)
	AppUsageBetween(fromDay, toDay string) ([]store.AppUsage, error)
	SiteUsageBetween(fromDay, toDay string) ([]store.SiteUsage, error)
	SiteCategories() (map[string]model.Category, error)
	Tasks() ([]model.Task, error)
	TaskLog(fromDay, toDay string) ([]model.TaskLogEntry, error)
	Apps() ([]model.App, error)
	Schedules() ([]model.Schedule, error)
}

// Compute builds a report for local days [from, to). extra are live entries
// not yet in the database (the running Pomodoro phase). now caps running
// entries.
func Compute(src Source, from, to, now time.Time, extra []model.TimeEntry) (*Report, error) {
	from, to = StartOfDay(from), StartOfDay(to)
	r := &Report{From: from, To: to}
	var idx map[string]int
	r.Days, idx = dayIndex(from, to)
	n := len(r.Days)
	r.FocusSec, r.ScheduledSec, r.Pomodoros = make([]int, n), make([]int, n), make([]int, n)
	r.TasksDone, r.TasksMissed, r.Blocks, r.Usage = make([]int, n), make([]int, n), make([]int, n), make([]UsageDay, n)

	tasks, err := src.Tasks()
	if err != nil {
		return nil, err
	}
	taskByID := map[int64]model.Task{}
	for _, t := range tasks {
		taskByID[t.ID] = t
	}
	entries, err := src.TimeEntriesOverlapping(from, to)
	if err != nil {
		return nil, err
	}
	focus, sched := toSpans(append(entries, extra...), now)
	for _, sp := range flatten(sched) {
		Distribute(sp.start, sp.end, sp.secs, func(h time.Time, s int) {
			if i, ok := idx[h.Format(DayLayout)]; ok && !h.Before(from) && h.Before(to) {
				r.ScheduledSec[i] += s
			}
		})
	}
	byTask := map[int64]*TaskStat{}
	flat := flatten(focus)
	counted := make([]int, len(flat))
	focusHours(flat, from, to, idx, func(k, i int, h time.Time, s int) {
		counted[k] += s
		r.FocusSec[i] += s
		r.HourWeekday[h.Weekday()][h.Hour()] += s
	})
	for k, sp := range flat {
		if counted[k] == 0 {
			continue
		}
		if t, hasTask := taskByID[sp.taskID]; hasTask {
			ts := byTask[t.ID]
			if ts == nil {
				ts = &TaskStat{TaskID: t.ID, Title: t.Title, EstimatePomos: t.EstimatePomos}
				byTask[t.ID] = ts
			}
			ts.Seconds += counted[k]
		}
	}

	sessions, err := src.FocusSessionsBetween(from, to)
	if err != nil {
		return nil, err
	}
	reasons := map[string]int{}
	for _, f := range sessions {
		// Pomodoros are Pomodoro focus sessions; Flow's have no set
		// length to complete (their time counts as focus all the same).
		if f.Kind != model.PhaseFocus || f.EndedAt.IsZero() || f.Mode == model.TimerFlow {
			continue
		}
		r.FocusPhases++
		if f.Completed {
			if i, ok := idx[f.StartedAt.Format(DayLayout)]; ok {
				r.Pomodoros[i]++
			}
			if ts := byTask[f.TaskID]; ts != nil {
				ts.Pomodoros++
			}
		} else if f.InterruptReason != "" {
			reasons[f.InterruptReason]++
		}
	}

	if n > 0 {
		log, err := src.TaskLog(r.Days[0].Format(DayLayout), r.Days[n-1].Format(DayLayout))
		if err != nil {
			return nil, err
		}
		for _, e := range log {
			i, ok := idx[e.Day]
			if !ok {
				continue
			}
			if e.Status == model.LogDone {
				r.TasksDone[i]++
			} else {
				r.TasksMissed[i]++
			}
		}
	}

	events, err := src.BlockEventsBetween(from, to)
	if err != nil {
		return nil, err
	}
	schedTitle := map[int64]string{}
	if scheds, err := src.Schedules(); err == nil {
		for _, s := range scheds {
			schedTitle[s.ID] = s.Title
		}
	}
	byApp, bySource := map[string]int{}, map[string]int{}
	for _, ev := range events {
		if i, ok := idx[ev.At.Format(DayLayout)]; ok {
			r.Blocks[i]++
		}
		byApp[ev.Exe]++
		name := "Focus session"
		switch ev.Source {
		case model.SourceSchedule:
			name = schedTitle[ev.SourceID]
			if name == "" {
				name = "Deleted schedule"
			}
		case model.SourceManual:
			name = "Focus now"
		}
		bySource[name]++
	}

	if n > 0 {
		usage, err := src.AppUsageBetween(r.Days[0].Format(DayLayout), r.Days[n-1].Format(DayLayout))
		if err != nil {
			return nil, err
		}
		apps, err := src.Apps()
		if err != nil {
			return nil, err
		}
		cat := map[string]model.Category{}
		for _, a := range apps {
			cat[a.ExeName] = a.Category
		}
		sites, err := src.SiteUsageBetween(r.Days[0].Format(DayLayout), r.Days[n-1].Format(DayLayout))
		if err != nil {
			return nil, err
		}
		siteCat, err := src.SiteCategories()
		if err != nil {
			return nil, err
		}
		// A site without a category of its own takes its parent domain's
		// (m.youtube.com as youtube.com); looked up once per site.
		effective := map[string]model.Category{}
		for _, u := range sites {
			if _, seen := effective[u.Site]; !seen {
				c, _, _ := SiteCategory(siteCat, u.Site)
				effective[u.Site] = c
			}
		}
		add := func(i int, c model.Category, secs float64) {
			switch c {
			case model.CategoryProductive:
				r.Usage[i].Productive += int(secs + 0.5)
			case model.CategoryDistracting:
				r.Usage[i].Distracting += int(secs + 0.5)
			default:
				r.Usage[i].Neutral += int(secs + 0.5)
			}
		}
		// A site's time is part of its browser's. On a site with a category
		// it counts by the site's category, so the browsers count only for
		// the rest; time on other sites keeps the browser's category.
		siteSecs, otherSecs, browserSecs := make([]int, n), make([]int, n), make([]int, n)
		bySite := map[string]int{}
		for _, u := range sites {
			if i, ok := idx[u.Day]; ok {
				bySite[u.Site] += u.Seconds
				if c := effective[u.Site]; c != "" {
					add(i, c, float64(u.Seconds))
					siteSecs[i] += u.Seconds
				} else {
					otherSecs[i] += u.Seconds
				}
			}
		}
		for _, u := range usage {
			if i, ok := idx[u.Day]; ok && platform.IsBrowser(u.Exe) {
				browserSecs[i] += u.Seconds
			}
		}
		// Websites can be tracked without apps: time on other sites that
		// no browser time covers has no category to keep, so it is neutral.
		for i := range otherSecs {
			if left := otherSecs[i] - max(browserSecs[i]-siteSecs[i], 0); left > 0 {
				add(i, model.CategoryNeutral, float64(left))
			}
		}
		top := map[string]int{}
		for _, u := range usage {
			i, ok := idx[u.Day]
			if !ok {
				continue
			}
			secs := float64(u.Seconds)
			if platform.IsBrowser(u.Exe) && browserSecs[i] > 0 {
				left := max(browserSecs[i]-siteSecs[i], 0)
				secs *= float64(left) / float64(browserSecs[i])
			}
			add(i, cat[u.Exe], secs)
			top[u.Exe] += u.Seconds
		}
		r.TopApps = sorted(top, 10)
		r.TopSites = sorted(bySite, 10)
	}

	r.Interruptions = sorted(reasons, 0)
	r.BlocksByApp = sorted(byApp, 10)
	r.BlocksBySource = sorted(bySource, 0)
	for _, ts := range byTask {
		r.ByTask = append(r.ByTask, *ts)
	}
	sort.Slice(r.ByTask, func(i, j int) bool { return r.ByTask[i].Seconds > r.ByTask[j].Seconds })

	for i := range r.Days {
		r.TotalFocusSec += r.FocusSec[i]
		r.TotalPomodoros += r.Pomodoros[i]
		r.TotalTasksDone += r.TasksDone[i]
		r.TotalMissed += r.TasksMissed[i]
		r.TotalBlocks += r.Blocks[i]
		if r.FocusSec[i] > r.BestDaySec {
			r.BestDaySec, r.BestDay = r.FocusSec[i], r.Days[i]
		}
		r.TotalProductiveSec += r.Usage[i].Productive
		if r.Usage[i].Productive > r.BestProductiveSec {
			r.BestProductiveSec, r.BestProductiveDay = r.Usage[i].Productive, r.Days[i]
		}
	}
	if r.FocusPhases > 0 {
		completed := 0
		for _, f := range sessions {
			if f.Kind == model.PhaseFocus && f.Completed && f.Mode != model.TimerFlow {
				completed++
			}
		}
		r.CompletionRate = float64(completed) / float64(r.FocusPhases)
	}
	r.AvgDays = n
	r.average()
	return r, nil
}

func (r *Report) average() {
	if r.AvgDays > 0 {
		r.AvgFocusPerDay = r.TotalFocusSec / r.AvgDays
		r.AvgProductivePerDay = r.TotalProductiveSec / r.AvgDays
	}
}

// AverageSince makes the daily averages count only the days on or after
// the day of first, when the user started using the app, so a new user's
// year isn't divided by 365. A day before it with anything recorded
// (imported, say) counts from there instead. It never divides by less than
// one day.
func (r *Report) AverageSince(first time.Time) {
	n := len(r.Days)
	if n == 0 || first.IsZero() {
		return
	}
	start := StartOfDay(first.In(r.From.Location()))
	skip := 0
	for skip < n && r.Days[skip].Before(start) && !r.recorded(skip) {
		skip++
	}
	r.AvgDays = max(n-skip, 1)
	r.average()
}

// recorded reports whether day i has anything recorded.
func (r *Report) recorded(i int) bool {
	u := r.Usage[i]
	return r.FocusSec[i] > 0 || r.ScheduledSec[i] > 0 || r.Pomodoros[i] > 0 || r.TasksDone[i] > 0 || r.TasksMissed[i] > 0 ||
		r.Blocks[i] > 0 || u.Productive > 0 || u.Neutral > 0 || u.Distracting > 0
}

// span is time worked: secs over the wall-clock time [start, end) (less
// than its length for a Pomodoro with pauses).
type span struct {
	start, end time.Time
	secs       int
	taskID     int64
}

// dayIndex lists the local days [from, to) (starts of days) and maps each
// day's key to its place in the list.
func dayIndex(from, to time.Time) ([]time.Time, map[string]int) {
	var days []time.Time
	idx := map[string]int{}
	for d := from; d.Before(to); d = AddDays(d, 1) {
		idx[d.Format(DayLayout)] = len(days)
		days = append(days, d)
	}
	return days, idx
}

// toSpans turns entries into time worked, focus (Pomodoro and manual) and
// schedules apart: overlapping time counts once (a manual timer left
// running during a Pomodoro, "Add time" over time already recorded, or two
// schedules at once), so the two are merged apart. A running entry (no
// end) runs to now; entries with no time are left out.
func toSpans(entries []model.TimeEntry, now time.Time) (focus, sched []span) {
	for _, e := range entries {
		end, secs := e.End, e.Seconds
		if end.IsZero() { // still running
			end = now
			secs = int(now.Sub(e.Start).Seconds())
		}
		if secs <= 0 || !end.After(e.Start) {
			continue
		}
		sp := span{start: e.Start, end: end, secs: secs, taskID: e.TaskID}
		if e.Source == model.EntrySchedule {
			sched = append(sched, sp)
		} else {
			focus = append(focus, sp)
		}
	}
	return focus, sched
}

// focusHours spreads merged focus spans over the local hours of [from,
// to), calling fn with the span's place in flat, the day's index, the
// hour's start and its seconds. Compute and Streak both count focus time
// this way, so they agree.
func focusHours(flat []span, from, to time.Time, idx map[string]int, fn func(k, day int, hour time.Time, secs int)) {
	for k, sp := range flat {
		Distribute(sp.start, sp.end, sp.secs, func(h time.Time, s int) {
			if i, ok := idx[h.Format(DayLayout)]; ok && !h.Before(from) && h.Before(to) {
				fn(k, i, h, s)
			}
		})
	}
}

// MergeOverlaps returns time entries that don't overlap, with overlapping
// time counted once the way the report counts it (see flatten), so other
// views (the Calendar) add up to the same as Stats. Entries with no time are
// left out; the results carry only the task, times and seconds.
func MergeOverlaps(es []model.TimeEntry) []model.TimeEntry {
	var in []span
	for _, e := range es {
		if e.End.After(e.Start) && e.Seconds > 0 {
			in = append(in, span{start: e.Start, end: e.End, secs: e.Seconds, taskID: e.TaskID})
		}
	}
	out := make([]model.TimeEntry, 0, len(in))
	for _, sp := range flatten(in) {
		out = append(out, model.TimeEntry{TaskID: sp.taskID, Start: sp.start, End: sp.end, Seconds: sp.secs})
	}
	return out
}

// flatten returns spans that don't overlap. Where spans overlap, the time
// goes to the one that worked the larger share of its length (a paused
// Pomodoro worked less than its wall time), the one that started first on
// a tie; the others keep the time outside the overlap. Spans that overlap
// nothing come back as they were.
func flatten(in []span) []span {
	sort.SliceStable(in, func(i, j int) bool { return in[i].start.Before(in[j].start) })
	bounds := make([]time.Time, 0, 2*len(in))
	for _, sp := range in {
		bounds = append(bounds, sp.start, sp.end)
	}
	sort.Slice(bounds, func(i, j int) bool { return bounds[i].Before(bounds[j]) })
	rate := func(sp span) float64 { return float64(sp.secs) / float64(sp.end.Sub(sp.start)) }
	type piece struct {
		of         int // index in in
		start, end time.Time
	}
	var pieces []piece
	var active []int
	next := 0
	for k := 0; k+1 < len(bounds); k++ {
		a, b := bounds[k], bounds[k+1]
		if !b.After(a) {
			continue
		}
		for next < len(in) && !in[next].start.After(a) {
			active = append(active, next)
			next++
		}
		kept := active[:0]
		for _, i := range active {
			if in[i].end.After(a) {
				kept = append(kept, i)
			}
		}
		active = kept
		best := -1
		for _, i := range active {
			if best < 0 || rate(in[i]) > rate(in[best]) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		if n := len(pieces); n > 0 && pieces[n-1].of == best && pieces[n-1].end.Equal(a) {
			pieces[n-1].end = b
			continue
		}
		pieces = append(pieces, piece{best, a, b})
	}
	// Each piece gets its share of its span's seconds, rounded so that the
	// shares of a span add up.
	covered := map[int]time.Duration{}
	out := make([]span, 0, len(pieces))
	for _, p := range pieces {
		sp := in[p.of]
		total := float64(sp.end.Sub(sp.start))
		before := covered[p.of]
		covered[p.of] += p.end.Sub(p.start)
		secs := int(float64(sp.secs)*float64(covered[p.of])/total+0.5) - int(float64(sp.secs)*float64(before)/total+0.5)
		out = append(out, span{start: p.start, end: p.end, secs: secs, taskID: sp.taskID})
	}
	return out
}

// Distribute spreads secs over the local hours of [start, end) in
// proportion to overlap, calling fn with each hour's start. Long spans are
// capped at 8 days to bound the work.
func Distribute(start, end time.Time, secs int, fn func(hour time.Time, secs int)) {
	total := end.Sub(start)
	if total <= 0 || secs <= 0 {
		return
	}
	if total > 8*24*time.Hour {
		start = end.Add(-8 * 24 * time.Hour)
		total = end.Sub(start)
	}
	assigned := 0
	cur := start
	for cur.Before(end) {
		y, m, d := cur.Date()
		hStart := time.Date(y, m, d, cur.Hour(), 0, 0, 0, cur.Location())
		next := time.Date(y, m, d, cur.Hour()+1, 0, 0, 0, cur.Location())
		if !next.After(cur) { // DST oddity; step one real hour
			next = cur.Add(time.Hour)
		}
		if next.After(end) {
			next = end
		}
		var s int
		if next.Equal(end) {
			s = secs - assigned // remainder avoids rounding loss
		} else {
			s = int(float64(secs) * float64(next.Sub(cur)) / float64(total))
		}
		assigned += s
		if s > 0 {
			fn(hStart, s)
		}
		cur = next
	}
}

func sorted(m map[string]int, limit int) []Named {
	out := make([]Named, 0, len(m))
	for k, v := range m {
		out = append(out, Named{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Value != out[j].Value {
			return out[i].Value > out[j].Value
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// FocusSource is what Streak reads. *store.Store satisfies it.
type FocusSource interface {
	// FocusTimeOverlapping returns the Pomodoro and manual time entries
	// overlapping [from, to), running ones with End zero.
	FocusTimeOverlapping(from, to time.Time) ([]model.TimeEntry, error)
}

// Streak returns the current and longest run of days with at least minSec
// of focus, looking back up to a year from now. Today counts toward the
// current streak only once it qualifies; an unfinished today does not break it.
// It reads only the focus time, as the dashboard asks for it on every
// change, and counts it the way Compute does.
func Streak(src FocusSource, now time.Time, minSec int, extra []model.TimeEntry) (current, longest int, err error) {
	to := AddDays(StartOfDay(now), 1)
	from := AddDays(to, -366)
	entries, err := src.FocusTimeOverlapping(from, to)
	if err != nil {
		return 0, 0, err
	}
	days, idx := dayIndex(from, to)
	focusSec := make([]int, len(days))
	focus, _ := toSpans(append(entries, extra...), now)
	focusHours(flatten(focus), from, to, idx, func(_, i int, _ time.Time, s int) { focusSec[i] += s })
	run := 0
	for _, s := range focusSec {
		if s >= minSec {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	i := len(focusSec) - 1
	if i >= 0 && focusSec[i] < minSec {
		i-- // today not reached yet
	}
	for ; i >= 0 && focusSec[i] >= minSec; i-- {
		current++
	}
	return current, longest, nil
}

// SiteCategory returns a website's category: its own or, without one, that
// of its nearest parent domain with one, so marking youtube.com covers
// m.youtube.com and music.youtube.com. A public suffix ("com", "co.uk",
// "github.io") is never a parent: its sites belong to different people.
// from is the site the category is set on; ok is false when there is none.
func SiteCategory(cats map[string]model.Category, site string) (c model.Category, from string, ok bool) {
	if c, ok := cats[site]; ok {
		return c, site, true
	}
	if len(cats) == 0 || strings.ContainsRune(site, ':') || net.ParseIP(site) != nil {
		return "", "", false
	}
	suffix, _ := publicsuffix.PublicSuffix(site)
	for d := site; ; {
		i := strings.IndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[i+1:]
		if len(d) <= len(suffix) { // the suffix itself
			break
		}
		if c, ok := cats[d]; ok {
			return c, d, true
		}
	}
	return "", "", false
}

// FormatDuration renders seconds as "1h 05m" / "25m" / "40s".
func FormatDuration(secs int) string {
	if secs < 0 {
		secs = 0
	}
	h, m := secs/3600, (secs%3600)/60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm", m)
	case secs == 0:
		return "0m" // none: as Home says it, not "0s"
	}
	return fmt.Sprintf("%ds", secs)
}

// ExportTimeEntriesCSV writes the entries overlapping [from, to). A
// running entry has no end and its seconds so far, at now.
func ExportTimeEntriesCSV(w io.Writer, src Source, from, to, now time.Time) error {
	entries, err := src.TimeEntriesOverlapping(from, to)
	if err != nil {
		return err
	}
	tasks, err := src.Tasks()
	if err != nil {
		return err
	}
	tt := map[int64]model.Task{}
	for _, t := range tasks {
		tt[t.ID] = t
	}
	rows := [][]string{{"start", "end", "seconds", "source", "task"}}
	for _, e := range entries {
		end, secs := "", e.Seconds
		if e.End.IsZero() {
			secs = max(int(now.Sub(e.Start).Seconds()), 0)
		} else {
			end = e.End.Format(time.RFC3339)
		}
		rows = append(rows, []string{e.Start.Format(time.RFC3339), end, strconv.Itoa(secs), string(e.Source), cell(tt[e.TaskID].Title)})
	}
	return writeCSV(w, rows)
}

// ExportFocusSessionsCSV writes the Pomodoro phases started in [from, to).
func ExportFocusSessionsCSV(w io.Writer, src Source, from, to time.Time) error {
	sessions, err := src.FocusSessionsBetween(from, to)
	if err != nil {
		return err
	}
	tasks, err := src.Tasks()
	if err != nil {
		return err
	}
	tt := map[int64]string{}
	for _, t := range tasks {
		tt[t.ID] = t.Title
	}
	rows := [][]string{{"started", "ended", "kind", "planned_sec", "actual_sec", "paused_sec", "completed", "interrupt_reason", "task"}}
	for _, f := range sessions {
		end := ""
		if !f.EndedAt.IsZero() {
			end = f.EndedAt.Format(time.RFC3339)
		}
		rows = append(rows, []string{f.StartedAt.Format(time.RFC3339), end, string(f.Kind), strconv.Itoa(f.PlannedSec), strconv.Itoa(f.ActualSec),
			strconv.Itoa(f.PausedSec), strconv.FormatBool(f.Completed), cell(f.InterruptReason), cell(tt[f.TaskID])})
	}
	return writeCSV(w, rows)
}

func writeCSV(w io.Writer, rows [][]string) error {
	cw := csv.NewWriter(w)
	if err := cw.WriteAll(rows); err != nil {
		return err
	}
	return cw.Error()
}

// cell makes text typed by the user safe to open in a spreadsheet: Excel
// and Sheets run a cell starting with = + - @ (or a tab or carriage return
// before one) as a formula, e.g. =HYPERLINK(...). A leading ' keeps it text.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
