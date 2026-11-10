package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// BlockLists returns all block lists.
func (s *Service) BlockLists() []model.BlockList {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.BlockList, 0, len(s.lists))
	for _, l := range s.lists {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// BlockList returns one list.
func (s *Service) BlockList(id int64) (model.BlockList, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	l, ok := s.lists[id]
	return l, ok
}

// strictLists returns the list IDs used by active strict sources.
func (s *Service) strictLists() map[int64]bool {
	out := map[int64]bool{}
	for _, src := range s.Policy().Active {
		if src.Strict {
			out[src.ListID] = true
		}
	}
	return out
}

// activeLists returns the list IDs used by active sources (strict or not).
func (s *Service) activeLists() map[int64]bool {
	out := map[int64]bool{}
	for _, src := range s.Policy().Active {
		out[src.ListID] = true
	}
	return out
}

// SaveBlockList validates and stores a list (rules tidied by
// policy.NormalizeRule). Removing rules from a list a protected block uses
// (on, paused or about to start) needs an unlock and waits (a *Queued
// error), and is refused while that block is strict; from a list a strict
// block uses at other times, it waits longer. Renaming it, recolouring it
// or adding rules applies at once.
func (s *Service) SaveBlockList(l model.BlockList, token string) (model.BlockList, error) {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	l.Name = strings.TrimSpace(l.Name)
	if l.Name == "" {
		return l, fmt.Errorf("a block list needs a name")
	}
	seen := map[string]bool{}
	rules := make([]model.BlockRule, 0, len(l.Rules))
	for _, r := range l.Rules {
		r = policy.NormalizeRule(r)
		if err := policy.ValidateRule(r); err != nil {
			return l, err
		}
		key := ruleKey(r)
		if seen[key] {
			continue
		}
		seen[key] = true
		rules = append(rules, r)
	}
	l.Rules = rules
	if l.ID != 0 {
		old, _ := s.BlockList(l.ID)
		weaker := false
		for _, r := range old.Rules {
			// Compared as saved now: a full path with * made into a
			// pattern is the same rule.
			if !seen[ruleKey(policy.NormalizeRule(r))] {
				weaker = true
				break
			}
		}
		if weaker {
			p := model.PendingChange{Kind: model.PendingListSave, Target: l.ID, Label: "Take rules off " + l.Name, Payload: jsonPayload(l)}
			if wait, ok, err := s.listWait(l.ID, token); err != nil || ok {
				if err != nil {
					s.offerLater(err, p)
					return l, err
				}
				return l, s.later(p, wait)
			}
		}
		s.dropPending(model.PendingListSave, l.ID, "")
	}
	l, err := s.st.SaveBlockList(l)
	if err != nil {
		return l, err
	}
	s.afterChange(EvLists)
	return l, nil
}

// listWait says whether weakening list id waits, and how long: a list a
// protected block uses waits CoolOffMin, after an unlock (refused while
// that block is strict); one a strict block uses, StrictCoolOffMin. The
// timer's list, between sessions, is weakened at once after an unlock.
func (s *Service) listWait(id int64, token string) (time.Duration, bool, error) {
	prot, strict := s.listProtection(id)
	if prot && strict {
		return 0, false, s.strictErr(func(src policy.Source) bool { return src.ListID == id && src.Strict })
	}
	if !prot && !s.listOfStrictSchedule(id) {
		if s.timersList(id) {
			return 0, false, s.proof(token, ActChange)
		}
		return 0, false, nil
	}
	if err := s.proof(token, ActChange); err != nil {
		return 0, false, err
	}
	return s.coolOff(!prot), true, nil
}

// timersList reports whether list id is the one focus sessions block.
func (s *Service) timersList(id int64) bool {
	return id != 0 && s.Settings().FocusBlockListID == id
}

// ListStatus is what a block list is doing now, for its editor and the
// list of lists.
type ListStatus struct {
	On     []policy.Source // blocks using it that are blocking now
	Paused []policy.Source // ones that would, but are paused
	// Soon are its schedules starting within the protected lead, with
	// their starts.
	Soon []SoonBlock
	// Taking rules off is refused while a strict block using it is
	// protected; otherwise it waits Wait (0: at once), after an unlock if
	// Unlock. Adding rules always applies at once.
	Refused bool
	Wait    time.Duration
	Unlock  bool
	Timer   bool // focus sessions block it
}

// SoonBlock is a schedule about to start.
type SoonBlock struct {
	Title string
	Start time.Time
}

// ListStatus says what list id is doing now and what taking rules off it
// would take (as SaveBlockList decides).
func (s *Service) ListStatus(id int64) ListStatus {
	var st ListStatus
	pol := s.Policy()
	for _, src := range pol.Active {
		if src.ListID == id {
			st.On = append(st.On, src)
		}
	}
	for _, src := range pol.Overridden {
		if src.ListID == id {
			st.Paused = append(st.Paused, src)
		}
	}
	now := s.now()
	lead := max(time.Duration(s.Settings().ProtectLeadMin)*time.Minute, 0)
	for _, sc := range s.Schedules() {
		if sc.BlockListID != id || !sc.Enabled {
			continue
		}
		for _, w := range schedule.Windows(sc, now, now.Add(lead)) {
			if w.Start.After(now) {
				st.Soon = append(st.Soon, SoonBlock{Title: sc.Title, Start: w.Start})
				break
			}
		}
	}
	prot, strict := s.listProtection(id)
	st.Timer = s.timersList(id)
	switch {
	case prot && strict:
		st.Refused = true
	case prot || s.listOfStrictSchedule(id):
		st.Wait, st.Unlock = s.coolOff(!prot), s.FrictionOn()
	case st.Timer:
		st.Unlock = s.FrictionOn()
	}
	return st
}

// DeleteBlockList removes a list: as taking all of its rules off, a list a
// protected or strict block uses is deleted only after a wait.
func (s *Service) DeleteBlockList(id int64, token string) error {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	l, ok := s.BlockList(id)
	if !ok {
		return fmt.Errorf("list not found")
	}
	p := model.PendingChange{Kind: model.PendingListDelete, Target: id, Label: "Delete " + l.Name}
	wait, later, err := s.listWait(id, token)
	if err != nil {
		s.offerLater(err, p)
		return err
	}
	if later {
		return s.later(p, wait)
	}
	return s.removeList(id)
}

// removeList deletes a list, with no checks.
func (s *Service) removeList(id int64) error {
	s.dropPending(model.PendingListDelete, id, "")
	// Point focus blocking away from the list first, and straight in the
	// store: deleting the list was allowed above, and SaveSettings' guards
	// (e.g. under another strict block) would refuse and leave the setting
	// pointing at a deleted list.
	s.setMu.Lock()
	if st := s.Settings(); st.FocusBlockListID == id {
		st.FocusBlockListID = 0
		if err := s.st.SaveSettings(st); err != nil {
			s.setMu.Unlock()
			return err
		}
		s.mu.Lock()
		s.settings = st
		s.mu.Unlock()
	}
	s.setMu.Unlock()
	if err := s.st.DeleteBlockList(id); err != nil {
		return err
	}
	s.afterChange(EvLists)
	s.emit(Event{Kind: EvSchedules})
	return nil
}

func (s *Service) afterChange(kind EventKind) {
	if err := s.reload(); err != nil {
		s.log.Error("reload", "err", err)
	}
	s.enf.Wake()
	s.emit(Event{Kind: kind})
	s.emit(Event{Kind: EvPolicy})
}

// RunningApps lists exe names of running processes (deduplicated, sorted),
// excluding system processes, for the "pick a running app" dialog.
func (s *Service) RunningApps() ([]string, error) {
	procs, err := s.ctl.Snapshot()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range procs {
		if p.Exe == "" || seen[p.Exe] || platform.IsProtected(p.Exe) || p.PID == 0 {
			continue
		}
		seen[p.Exe] = true
		out = append(out, p.Exe)
	}
	sort.Strings(out)
	return out, nil
}

// InstalledApps lists the programs installed on the computer (the Start
// Menu's, and those Windows knows by name), by name, for the "pick from
// installed apps" dialog. It reads the disk: call it off the UI's thread.
func (s *Service) InstalledApps() ([]platform.InstalledApp, error) {
	if l, ok := s.ctl.(platform.AppLister); ok {
		return l.InstalledApps()
	}
	return platform.InstalledApps()
}

// MostUsedApps lists the apps used most in the foreground over the last
// days days (from activity tracking), busiest first, leaving out system
// processes and No-Game itself.
func (s *Service) MostUsedApps(days int) ([]string, error) {
	today := stats.StartOfDay(s.now())
	usage, err := s.st.AppUsageBetween(stats.AddDays(today, 1-days).Format(stats.DayLayout), today.Format(stats.DayLayout))
	if err != nil {
		return nil, err
	}
	self := map[string]bool{"nogame.exe": true}
	if exe, err := os.Executable(); err == nil {
		self[strings.ToLower(filepath.Base(exe))] = true
	}
	secs := map[string]int{}
	for _, u := range usage {
		if u.Exe == "" || self[strings.ToLower(u.Exe)] || platform.IsProtected(u.Exe) {
			continue
		}
		secs[u.Exe] += u.Seconds
	}
	out := make([]string, 0, len(secs))
	for exe := range secs {
		out = append(out, exe)
	}
	sort.Slice(out, func(i, j int) bool {
		if secs[out[i]] != secs[out[j]] {
			return secs[out[i]] > secs[out[j]]
		}
		return out[i] < out[j]
	})
	return out, nil
}

// Schedules returns all schedules.
func (s *Service) Schedules() []model.Schedule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Schedule(nil), s.schedules...)
}

// activeSchedule reports whether schedule id is blocking now.
func (s *Service) activeSchedule(id int64) bool {
	for _, src := range s.Policy().Active {
		if src.Kind == model.SourceSchedule && src.ID == id {
			return true
		}
	}
	return false
}

// activeStrictSchedule reports whether schedule id is active and strict now.
func (s *Service) activeStrictSchedule(id int64) bool {
	for _, src := range s.Policy().Active {
		if src.Kind == model.SourceSchedule && src.ID == id && src.Strict {
			return true
		}
	}
	return false
}

// ErrSkipByEdit refuses an edit that adds today's date to the skip dates of
// a block that is on now: that is what "Skip today" is for, and it counts as
// a pause.
var ErrSkipByEdit = errors.New("this block is on now: to skip it today, use Skip today instead of adding today's date")

// SaveSchedule validates and stores a schedule. An edit that weakens a
// protected block (on, paused or about to start; see weakensPlan and
// weakensSchedule) needs an unlock and waits (a *Queued error), and is
// refused while it is strict; weakening a strict block at other times waits
// longer. Other edits (title, colour, a later end…) apply at once.
func (s *Service) SaveSchedule(sc model.Schedule, token string) (model.Schedule, error) {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	sc.Title = strings.TrimSpace(sc.Title)
	if sc.Title == "" {
		return sc, fmt.Errorf("a schedule needs a title")
	}
	if sc.DaysMask&model.AllDays == 0 {
		return sc, fmt.Errorf("pick at least one day")
	}
	if sc.StartMin < 0 || sc.StartMin >= 24*60 || sc.EndMin < 0 || sc.EndMin >= 24*60 {
		return sc, fmt.Errorf("times must be between 00:00 and 23:59")
	}
	for _, d := range []string{sc.ValidFrom, sc.ValidUntil} {
		if d != "" {
			if _, err := time.Parse(stats.DayLayout, d); err != nil {
				return sc, fmt.Errorf("dates must look like 2026-10-31")
			}
		}
	}
	if sc.ValidFrom != "" && sc.ValidUntil != "" && sc.ValidUntil < sc.ValidFrom {
		return sc, fmt.Errorf("the end date is before the start date")
	}
	if !sc.Action.Valid() {
		sc.Action = model.ActionTerminate
	}
	now := s.now()
	if sc.ID == 0 {
		// In use from now: the calendar's past days had no such block.
		sc.ShownFrom, sc.EndedAt = now, time.Time{}
		sc, err := s.st.SaveSchedule(sc)
		if err != nil {
			return sc, err
		}
		s.afterChange(EvSchedules)
		return sc, nil
	}
	old, ok := s.schedule(sc.ID)
	if !ok {
		return sc, fmt.Errorf("schedule not found")
	}
	{
		if w, on := schedule.ActiveWindow(old, now); on && skipsWindow(old, sc, w) {
			if s.activeSchedule(sc.ID) {
				// That is "Skip today", with its checks (strict, pauses
				// allowed, the budget): it is done there, not here.
				if s.activeStrictSchedule(sc.ID) {
					return sc, s.strictErr(scheduleSource(sc.ID))
				}
				return sc, ErrSkipByEdit
			}
			// Like "Skip today" too: the calendar ends the block now
			// instead of dropping the whole day.
			date := w.Start.Format(stats.DayLayout)
			skipped := map[string]time.Time{date: now}
			for d, at := range sc.SkippedAt {
				if d != date {
					skipped[d] = at
				}
			}
			sc.SkippedAt = skipped
		}
	}
	// "On now" counts a paused block too: its pause ends, and it blocks again.
	weaker := s.weakensPlan(old, sc) || (schedule.IsActive(old, now) && s.weakensSchedule(old, sc, now))
	p := model.PendingChange{Kind: model.PendingScheduleSave, Target: sc.ID, Label: "Weaken " + old.Title, Payload: jsonPayload(sc)}
	if wait, later, err := s.scheduleWait(old, weaker, token); err != nil {
		s.offerLater(err, p)
		return sc, err
	} else if later {
		return sc, s.later(p, wait)
	}
	s.dropPending(model.PendingScheduleSave, sc.ID, "")
	return s.writeSchedule(old, sc)
}

// scheduleWait says whether a change to old that weakens it (weaker) waits,
// and how long: a protected block (on, paused or about to start) waits
// CoolOffMin after an unlock, and is refused while strict; a strict one at
// other times waits StrictCoolOffMin. Other changes don't wait.
func (s *Service) scheduleWait(old model.Schedule, weaker bool, token string) (time.Duration, bool, error) {
	if !weaker {
		return 0, false, nil
	}
	prot, strict := s.scheduleProtection(old.ID)
	if prot && (strict || old.Strict) {
		return 0, false, s.strictErr(scheduleSource(old.ID))
	}
	if !prot && !old.Strict {
		return 0, false, nil
	}
	if err := s.proof(token, ActChange); err != nil {
		return 0, false, err
	}
	return s.coolOff(!prot), true, nil
}

// writeSchedule stores an edit of old, with no checks.
func (s *Service) writeSchedule(old, sc model.Schedule) (model.Schedule, error) {
	now := s.now()
	var err error
	sc.ShownFrom, sc.EndedAt = old.ShownFrom, time.Time{}
	if timingChanged(old, sc) && shownBefore(old, now) {
		// The calendar's past days keep the old times: the old
		// version ends now, and the new one is drawn from now on.
		old.EndedAt, sc.ShownFrom = now, now
		sc, err = s.st.ReplaceSchedule(old, sc)
	} else {
		sc, err = s.st.SaveSchedule(sc)
	}
	if err != nil {
		return sc, err
	}
	s.afterChange(EvSchedules)
	return sc, nil
}

// weakensPlan reports whether changing schedule old into sc makes it block
// less at some time, whether or not it is on now: it is turned off, runs on
// fewer days or for less of the day, its dates are cut short, it gets new
// skip dates, blocks a list that doesn't hold all of the old one's rules,
// with a weaker action, isn't strict any more, or no longer starts a focus
// session (when those block).
func (s *Service) weakensPlan(old, sc model.Schedule) bool {
	if old.Enabled && !sc.Enabled {
		return true
	}
	now := s.now()
	if old.DaysMask&^sc.DaysMask != 0 || !windowsCover(sc, old, now) {
		return true
	}
	if sc.ValidUntil != "" && (old.ValidUntil == "" || sc.ValidUntil < old.ValidUntil) {
		return true
	}
	if sc.ValidFrom > old.ValidFrom && sc.ValidFrom > now.Format(stats.DayLayout) {
		return true // days to come are dropped (a later start of days gone by changes nothing)
	}
	// A skip date is weakening for a strict block, or on a day the block is
	// protected (on, or starting within the lead); other days aren't
	// protected yet.
	protected := map[string]bool{}
	lead := time.Duration(s.Settings().ProtectLeadMin) * time.Minute
	for _, w := range schedule.Windows(old, now, now.Add(lead+time.Second)) {
		protected[w.Start.Format(stats.DayLayout)] = true
	}
	for _, d := range sc.Exceptions {
		if !slices.Contains(old.Exceptions, d) && (old.Strict || protected[d]) {
			return true
		}
	}
	if old.Strict && !sc.Strict {
		return true
	}
	oldAction := old.Action
	if !oldAction.Valid() {
		oldAction = model.ActionTerminate // as the policy reads it
	}
	if sc.Action.Strength() < oldAction.Strength() || !s.listCovers(sc.BlockListID, old.BlockListID) {
		return true
	}
	return old.AutoStartFocus && !sc.AutoStartFocus && s.Settings().FocusBlockListID != 0
}

// weakensSchedule reports whether changing old, which is blocking now, into
// sc makes it block less: it is no longer on now or ends sooner, runs on
// fewer days or for less of the day, its date range ends earlier, it blocks
// a list that doesn't hold all of the old one's rules (or none), with a
// weaker action, or strict is turned off. Turning off the focus session it
// starts counts when focus sessions block. A later start date doesn't
// count once the block is on (it only changes past days), nor do skip
// dates after today, the title, colour or task.
func (s *Service) weakensSchedule(old, sc model.Schedule, now time.Time) bool {
	wo, ok := schedule.ActiveWindow(old, now)
	if !ok {
		return true // it just ended: as before, ask
	}
	if wn, ok := schedule.ActiveWindow(sc, now); !ok || wn.End.Before(wo.End) {
		return true
	}
	if old.DaysMask&^sc.DaysMask != 0 || !windowsCover(sc, old, now) {
		return true
	}
	if sc.ValidUntil != "" && (old.ValidUntil == "" || sc.ValidUntil < old.ValidUntil) {
		return true
	}
	if old.Strict && !sc.Strict {
		return true
	}
	if !old.Action.Valid() {
		old.Action = model.ActionTerminate // as the policy reads it
	}
	if sc.Action.Strength() < old.Action.Strength() || !s.listCovers(sc.BlockListID, old.BlockListID) {
		return true
	}
	return old.AutoStartFocus && !sc.AutoStartFocus && s.Settings().FocusBlockListID != 0
}

// skipsWindow reports whether an edit of old adds the date of its window w
// (running now) to the skip dates.
func skipsWindow(old, sc model.Schedule, w schedule.Window) bool {
	date := w.Start.Format(stats.DayLayout)
	return !slices.Contains(old.Exceptions, date) && slices.Contains(sc.Exceptions, date)
}

// coverDays is how far ahead windowsCover looks: a week and a day, so
// every weekday's block, and one running past midnight into the next week,
// is compared.
const coverDays = 8

// windowsCover reports whether sc blocks at least whenever old would from
// now on, over the next coverDays: each of old's blocks (what is left of
// it, for one on now) lies within sc's. The real dates are compared, so a
// block moved across midnight onto the day before doesn't count as the
// same one. The skip dates are left out (old's are used for both): adding
// one is judged on its own (see weakensPlan).
func windowsCover(sc, old model.Schedule, now time.Time) bool {
	sc.Exceptions = old.Exceptions
	until := now.AddDate(0, 0, coverDays)
	have := schedule.Windows(sc, now.AddDate(0, 0, -2), until.AddDate(0, 0, 2))
	for _, w := range schedule.Windows(old, now, until) {
		at := w.Start
		if at.Before(now) {
			at = now
		}
		for at.Before(w.End) { // walk along w through sc's blocks
			next := at
			for _, h := range have {
				if !h.Start.After(at) && h.End.After(next) {
					next = h.End
				}
			}
			if !next.After(at) {
				return false // at isn't blocked by sc
			}
			at = next
		}
	}
	return true
}

// listCovers reports whether list a blocks everything list b does: it is
// the same list, or has all of b's rules. No list (0) blocks nothing.
func (s *Service) listCovers(a, b int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return listCovers(s.lists, a, b)
}

func listCovers(lists map[int64]model.BlockList, a, b int64) bool {
	if a == b {
		return true
	}
	lb, ok := lists[b]
	if !ok {
		return true
	}
	la, ok := lists[a]
	if !ok {
		return false
	}
	have := map[string]bool{}
	for _, r := range la.Rules {
		have[ruleKey(r)] = true
	}
	for _, r := range lb.Rules {
		if !have[ruleKey(r)] {
			return false
		}
	}
	return true
}

// ruleKey identifies a rule within a list, ignoring case.
func ruleKey(r model.BlockRule) string {
	if r.Kind == "" {
		r.Kind = model.RuleExeName
	}
	return string(r.Kind) + "|" + strings.ToLower(strings.TrimSpace(r.Value))
}

// schedule returns the schedule in use with id.
func (s *Service) schedule(id int64) (model.Schedule, bool) {
	for _, sc := range s.Schedules() {
		if sc.ID == id {
			return sc, true
		}
	}
	return model.Schedule{}, false
}

// CalendarSchedules returns the schedules in use and those that ended (were
// deleted, or replaced by an edit), for the calendar: a past day shows what
// was scheduled then.
func (s *Service) CalendarSchedules() []model.Schedule {
	out := s.Schedules()
	ended, err := s.st.EndedSchedules()
	if err != nil {
		s.log.Error("ended schedules", "err", err)
	}
	return append(out, ended...)
}

// timingChanged reports whether an edit changes when a schedule is on.
func timingChanged(a, b model.Schedule) bool {
	return a.DaysMask != b.DaysMask || a.StartMin != b.StartMin || a.EndMin != b.EndMin ||
		a.Enabled != b.Enabled || a.ValidFrom != b.ValidFrom || a.ValidUntil != b.ValidUntil
}

// shownBefore reports whether the calendar draws sc anywhere before now,
// that is whether it was on at some point since it was made.
func shownBefore(sc model.Schedule, now time.Time) bool {
	from := sc.ShownFrom
	if from.IsZero() {
		from = now.AddDate(-1, 0, 0) // made before schedules had a history
	}
	return len(schedule.Drawn(sc, from, now)) > 0
}

// DeleteSchedule removes a schedule, as turning it off for good: a
// protected or strict block waits first (see scheduleWait). One the
// calendar already drew in the past ends now instead, so those days keep
// it.
func (s *Service) DeleteSchedule(id int64, token string) error {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	sc, ok := s.schedule(id)
	if !ok {
		return fmt.Errorf("schedule not found")
	}
	p := model.PendingChange{Kind: model.PendingScheduleDelete, Target: id, Label: "Delete " + sc.Title}
	if wait, later, err := s.scheduleWait(sc, true, token); err != nil {
		s.offerLater(err, p)
		return err
	} else if later {
		return s.later(p, wait)
	}
	return s.removeSchedule(id)
}

// removeSchedule deletes a schedule, with no checks.
func (s *Service) removeSchedule(id int64) error {
	s.dropPending(model.PendingScheduleDelete, id, "")
	sc, ok := s.schedule(id)
	if !ok {
		return fmt.Errorf("the block was deleted meanwhile")
	}
	now := s.now()
	var err error
	if shownBefore(sc, now) {
		err = s.st.EndSchedule(id, now)
	} else {
		err = s.st.DeleteSchedule(id)
	}
	if err != nil {
		return err
	}
	s.afterChange(EvSchedules)
	return nil
}

// SkipScheduleToday adds today's date as an exception, with when. A skip
// is a pause until the block's end, so the pause rules apply, whenever it
// is: pauses allowed, an unlock, and one of the day's pauses. A strict
// block can't be skipped.
func (s *Service) SkipScheduleToday(id int64, token string) error {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	for _, sc := range s.Schedules() {
		if sc.ID != id {
			continue
		}
		now := s.now()
		w, ok := schedule.ActiveWindow(sc, now)
		day := now
		if ok {
			day = w.Start
		}
		// When, too: the calendar ends a block skipped while it was on
		// there, and leaves one skipped after it ended as it was.
		date := day.Format(stats.DayLayout)
		if slices.Contains(sc.Exceptions, date) {
			return nil // already skipped (it can't be on then)
		}
		// Only a skip that drops blocking still to come today is a pause;
		// one of a block that already ended changes nothing.
		active := ok
		for _, w := range schedule.Windows(sc, now, stats.AddDays(stats.StartOfDay(now), 1)) {
			active = active || (w.End.After(now) && w.Start.Format(stats.DayLayout) == date)
		}
		if active {
			if _, strict := s.scheduleProtection(id); strict || sc.Strict {
				return s.strictErr(scheduleSource(id))
			}
			if !s.Settings().AllowOverrides {
				return ErrNoOverrides
			}
			if err := s.proof(token, ActSkip); err != nil {
				return err
			}
			if err := s.checkBudget(); err != nil {
				return err
			}
		}
		sc.Exceptions = append(sc.Exceptions, date)
		skipped := map[string]time.Time{date: now}
		for d, at := range sc.SkippedAt {
			if d != date {
				skipped[d] = at
			}
		}
		sc.SkippedAt = skipped
		if _, err := s.st.SaveSchedule(sc); err != nil {
			return err
		}
		if active {
			// Counted in the budget; it ends at once, as the skip does
			// the rest.
			if _, err := s.st.AddOverride(model.Override{Source: model.SourceSchedule, SourceID: id, CreatedAt: now,
				Until: now, Reason: "skip today"}); err != nil {
				s.log.Error("record skip", "err", err)
			}
		}
		s.afterChange(EvSchedules)
		return nil
	}
	return fmt.Errorf("schedule not found")
}

// checkBudget refuses a pause when today's pauses are used up.
func (s *Service) checkBudget() error {
	budget := s.Settings().DailyOverrideBudget
	if budget <= 0 {
		return nil
	}
	n, err := s.st.CountOverridesSince(stats.StartOfDay(s.now()))
	if err != nil {
		return err
	}
	if n >= budget {
		return ErrBudget
	}
	return nil
}

// NextBlock returns the next scheduled window to start, within a week (one
// on now is not next).
func (s *Service) NextBlock() (model.Schedule, schedule.Window, bool) {
	now := s.now()
	var best model.Schedule
	var bw schedule.Window
	found := false
	for _, sc := range s.Schedules() {
		for _, w := range schedule.Windows(sc, now, now.AddDate(0, 0, 8)) {
			if !w.Start.After(now) {
				continue
			}
			if !found || w.Start.Before(bw.Start) {
				best, bw, found = sc, w, true
			}
		}
	}
	return best, bw, found
}

// RequestOverride suspends one non-strict source for minutes, with an
// unlock.
func (s *Service) RequestOverride(src policy.Source, minutes int, token, reason string) error {
	st := s.Settings()
	if src.Strict {
		return &StrictError{Block: src.Title, Until: src.Until}
	}
	if !st.AllowOverrides {
		return ErrNoOverrides
	}
	if err := s.proof(token, ActPause); err != nil {
		return err
	}
	now := s.now()
	if st.DailyOverrideBudget > 0 {
		n, err := s.st.CountOverridesSince(stats.StartOfDay(now))
		if err != nil {
			return err
		}
		if n >= st.DailyOverrideBudget {
			return ErrBudget
		}
	}
	if minutes <= 0 {
		minutes = st.MaxOverrideMin
	}
	if minutes > st.MaxOverrideMin {
		minutes = st.MaxOverrideMin
	}
	if _, err := s.st.AddOverride(model.Override{Source: src.Kind, SourceID: src.ID, CreatedAt: now,
		Until: now.Add(time.Duration(minutes) * time.Minute), Reason: reason}); err != nil {
		return err
	}
	s.refreshOverrides(now)
	s.enf.Wake()
	s.emit(Event{Kind: EvPolicy})
	return nil
}

// PauseAll overrides every active, non-strict source (one budget unit),
// with an unlock.
func (s *Service) PauseAll(minutes int, token string) error {
	pol := s.Policy()
	if len(pol.Active) == 0 {
		return ErrNothingActive
	}
	if pol.Strict() {
		return s.strictErr(anyStrict)
	}
	st := s.Settings()
	if !st.AllowOverrides {
		return ErrNoOverrides
	}
	if err := s.proof(token, ActPause); err != nil {
		return err
	}
	now := s.now()
	if st.DailyOverrideBudget > 0 {
		n, err := s.st.CountOverridesSince(stats.StartOfDay(now))
		if err != nil {
			return err
		}
		if n >= st.DailyOverrideBudget {
			return ErrBudget
		}
	}
	if minutes <= 0 || minutes > st.MaxOverrideMin {
		minutes = st.MaxOverrideMin
	}
	until := now.Add(time.Duration(minutes) * time.Minute)
	for i, src := range pol.Active {
		created := now
		if i > 0 {
			created = time.Unix(0, 0) // count the whole pause as one override in the budget
		}
		if _, err := s.st.AddOverride(model.Override{Source: src.Kind, SourceID: src.ID, CreatedAt: created, Until: until, Reason: "pause all"}); err != nil {
			return err
		}
	}
	s.refreshOverrides(now)
	s.enf.Wake()
	s.emit(Event{Kind: EvPolicy})
	return nil
}

// ResumeBlocking ends all overrides now.
func (s *Service) ResumeBlocking() {
	now := s.now()
	for _, src := range s.Policy().Overridden {
		s.st.EndOverrides(src.Kind, src.ID, now)
	}
	s.refreshOverrides(now)
	s.enf.Wake()
	s.emit(Event{Kind: EvPolicy})
}

// ErrWeakerFocusNow refuses to replace a running "Focus now" with a weaker
// one while stopping it needs an unlock.
var ErrWeakerFocusNow = errors.New("Focus now is running: stop it first (with an unlock) to start a shorter or weaker one")

// StartManualFocus blocks a list for minutes ("Focus now"). Replacing a
// running one with a weaker block (ending sooner, a weaker action, a list
// without all of its rules, or not strict) would be a way round the
// unlock that stopping it needs, so it is refused then, and always while
// it is strict. A block that is at least as strong is fine.
func (s *Service) StartManualFocus(listID int64, minutes int, action model.Action, strict bool) error {
	if _, ok := s.BlockList(listID); !ok {
		return fmt.Errorf("pick a block list")
	}
	if minutes < 1 || minutes > 12*60 {
		return fmt.Errorf("duration must be 1 minute to 12 hours")
	}
	if !action.Valid() {
		action = model.ActionTerminate
	}
	needPw := s.FrictionOn()
	s.mu.Lock()
	old := s.manual
	m := policy.ManualInput{ListID: listID, Action: action, Until: s.now().Add(time.Duration(minutes) * time.Minute), Strict: strict}
	weaker := old != nil && old.Until.After(s.now()) && (m.Until.Before(old.Until) || !listCovers(s.lists, m.ListID, old.ListID) ||
		m.Action.Strength() < old.Action.Strength() || (old.Strict && !m.Strict))
	if weaker && old.Strict {
		s.mu.Unlock()
		return &StrictError{Block: "Focus now", Until: old.Until}
	}
	if weaker && needPw {
		s.mu.Unlock()
		return ErrWeakerFocusNow
	}
	s.manual = &m
	s.mu.Unlock()
	s.endSessionOverrides(model.SourceManual)
	if err := s.st.SetJSON(kvManual, m); err != nil {
		return err
	}
	s.enf.Wake()
	s.emit(Event{Kind: EvPolicy})
	return nil
}

// endSessionOverrides ends the pauses of the "Focus now" or timer session
// that just started or ended. Those sources have no ID of their own
// ("manual:0", "focus:0"), so a pause would otherwise carry over to the
// next session and silence it.
func (s *Service) endSessionOverrides(kind model.SourceKind) {
	now := s.now()
	if err := s.st.EndOverrides(kind, 0, now); err != nil {
		s.log.Error("end overrides", "err", err)
	}
	s.refreshOverrides(now)
}

// ManualFocus returns the running "Focus now" block, if any.
func (s *Service) ManualFocus() (policy.ManualInput, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.manual == nil || !s.manual.Until.After(s.now()) {
		return policy.ManualInput{}, false
	}
	return *s.manual, true
}

// StopManualFocus ends "Focus now", with an unlock (not possible while
// strict).
func (s *Service) StopManualFocus(token string) error {
	s.mu.Lock()
	m := s.manual
	s.mu.Unlock()
	if m == nil {
		return nil
	}
	if m.Strict && m.Until.After(s.now()) {
		return &StrictError{Block: "Focus now", Until: m.Until}
	}
	if err := s.proof(token, ActStopFocus); err != nil {
		return err
	}
	s.mu.Lock()
	if s.manual != m {
		// Replaced meanwhile (maybe by a strict block): check that one.
		s.mu.Unlock()
		return s.StopManualFocus(token)
	}
	s.manual = nil
	s.mu.Unlock()
	s.st.DeleteKV(kvManual)
	s.endSessionOverrides(model.SourceManual)
	s.enf.Wake()
	s.emit(Event{Kind: EvPolicy})
	return nil
}

// Apps returns apps seen by the activity tracker with their categories.
func (s *Service) Apps() ([]model.App, error) { return s.st.Apps() }

// SetAppCategory classifies an app for the activity charts.
func (s *Service) SetAppCategory(exe string, c model.Category) error {
	return s.st.SetAppCategory(exe, c)
}

// SiteCategories returns the category of every website that has one.
func (s *Service) SiteCategories() (map[string]model.Category, error) { return s.st.SiteCategories() }

// SetSiteCategory classifies a website for the activity stats.
func (s *Service) SetSiteCategory(site string, c model.Category) error {
	return s.st.SetSiteCategory(site, c)
}

// DeleteActivityHistory removes foreground-app history.
func (s *Service) DeleteActivityHistory() error {
	// Time sampled but not yet written would come back at the next flush.
	s.trk.ForgetApp("")
	s.trk.ForgetSite("")
	return s.st.DeleteActivityHistory()
}
