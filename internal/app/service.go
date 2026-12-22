// Package app is the application service: it owns the engine goroutines and
// exposes the operations the UI calls. The UI never touches the store or the
// OS directly.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"nogame/internal/enforcer"
	"nogame/internal/focus"
	"nogame/internal/importer"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
	"nogame/internal/schedule"
	"nogame/internal/store"
	"nogame/internal/system"
	"nogame/internal/tracker"
	"nogame/internal/webblock"
)

// EventKind says what changed.
type EventKind int

const (
	EvFocus     EventKind = iota // timer state changed
	EvPolicy                     // blocking sources changed
	EvBlock                      // a process was blocked
	EvTasks                      // tasks or projects changed
	EvSchedules                  // schedules changed
	EvLists                      // block lists changed
	EvSettings                   // settings changed
	EvTime                       // time entries changed (stopwatch, manual entries)
	EvMusic                      // the music library changed
	EvAway                       // back after a Flow session was paused while away (Event.Away)
	EvPending                    // changes waiting to take effect changed
	EvUnlocks                    // an unlock was made
	EvNotes                      // notes changed
)

// Event is delivered to subscribers. Handlers run on a service goroutine:
// UI code must hop to the UI thread (fyne.Do).
type Event struct {
	Kind       EventKind
	Focus      focus.State
	Transition *focus.Transition
	Block      *enforcer.Event
	Away       time.Duration // EvAway: how long the session was paused
}

// Notifier shows desktop notifications.
type Notifier interface {
	Notify(title, body string)
}

// Errors surfaced to the UI.
var (
	ErrStrict        = errors.New("a strict block is active; it can't be weakened or stopped until it ends")
	ErrPassword      = errors.New("wrong password")
	ErrNoOverrides   = errors.New("pausing blocks is turned off in Settings → Blocking → Protection")
	ErrBudget        = errors.New("you have used all of today's pauses")
	ErrNothingActive = errors.New("nothing is being blocked right now")
)

const (
	kvFocusState = "focus.state"
	kvManual     = "manual.focus"
	kvSeeded     = "seeded"
	kvFirstUse   = "first.use" // unix seconds: when the user started using the app
)

// Service is the application core.
type Service struct {
	// The shared timer (shared.go): the revision No-Game last saved or
	// took up, when the heartbeat was last written, and when No-Game started.
	timerRev  atomic.Int64
	lastShare time.Time
	lastStats time.Time
	// The blocking published for Voxel Study: when last worked out, as last written, and the suggestions.
	lastBlockPub time.Time
	lastBlocking string
	suggestedAt  time.Time
	suggested    *blockSuggestions
	startedAt    time.Time
	lastGuard    string           // the timer guard as last published (follow.go)
	lastRevs     map[string]int64 // the shared change counters as last seen (together.go)
	lastVillager villagerJSON     // what Voxel Study's villager does, as last told (villager.go)

	st       *store.Store
	ctl      platform.Controller
	now      func() time.Time
	log      *slog.Logger
	notifier Notifier
	dataDir  string

	timer *focus.Timer
	enf   *enforcer.Enforcer
	trk   *tracker.Tracker
	web   *webblock.Blocker
	// openURL opens a page in the browser (Options.OpenURL); nil: none.
	openURL func(string) error

	mu         sync.RWMutex
	settings   model.Settings
	schedules  []model.Schedule
	lists      map[int64]model.BlockList
	overrides  []model.Override
	manual     *policy.ManualInput
	lastFP     string
	lastActive string
	schedEntry map[int64]*schedRun  // active schedule ID → its running time entry
	stopwatch  *model.TimeEntry     // its Seconds: worked before a sleep split it
	swBeat     time.Time            // the manual timer's last heartbeat
	cooldown   map[string]time.Time // exe → last block notification
	webSites   map[string]policy.Decision
	hidden     map[int64]bool        // tasks deleted while the UI still offers Undo
	pending    []model.PendingChange // changes waiting to take effect, soonest first

	// what Voxel Study blocks now, so No-Game leaves it alone (handover.go)
	voxelApps, voxelWeb bool

	unlock unlockState // the challenge shown, unlocks made, wrong passwords
	clock  *clockGuard // nil with a test's clock
	fresh  bool        // the first run: a new user (see FirstRun)

	// away: a running Flow session is paused once no input came for
	// FlowAwayMin (see watchAway). Only the loop uses it.
	away struct {
		pad    time.Time // last game controller input seen
		paused bool      // the timer is paused at at because of it
		at     time.Time
		asked  time.Time // when Voxel Study's timer was last asked to pause for it (follow.go)
	}

	subMu sync.Mutex
	subs  []func(Event)

	// bgMu makes each change to the background settings and the accent
	// colour (read, change, save, delete files) one step: copies finish
	// on other goroutines.
	bgMu sync.Mutex
	// setMu makes each settings save one step, against a waiting setting
	// coming due on the loop: neither undoes the other.
	setMu sync.Mutex
	// changeMu makes each edit of a block or a list one step against a
	// change of them coming due (or cancelled): a due change doesn't undo
	// a newer edit. Taken before setMu when both are.
	changeMu sync.Mutex

	// companion: the phone's core (see Options.Companion).
	companion bool
	sync      syncState
	started   startedBy // the device that started the session, if another

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Options configures New.
type Options struct {
	Store      *store.Store
	Controller platform.Controller
	Notifier   Notifier
	Now        func() time.Time
	Logger     *slog.Logger
	// DataDir holds files the app manages (background images). Defaults
	// to %APPDATA%\NoGame.
	DataDir string
	// SystemProxy changes the OS proxy setting for website blocking
	// (webblock.NewSystemProxy()); nil leaves website blocking off.
	SystemProxy webblock.SystemProxy
	// Companion runs the service as the phone's core (package mobile):
	// the timer, tasks, notes and stats, without the desktop's own
	// machinery. Start runs neither the process blocker, the window
	// tracker nor the website proxy; the loop leaves out the away check
	// (the desktop's input), blocking schedules' time (the desktop
	// records it) and website rules; the built-in background photos
	// aren't offered.
	Companion bool
	// DeviceName names this device to the others it syncs with ("Home
	// PC", "Pixel 8") until the user names it; empty: the computer's name.
	DeviceName string
	// OpenURL opens a web page in the default browser: the block page,
	// when a blocked website is tried. Nil: it isn't opened.
	OpenURL func(string) error
	// PageFonts are the block page's fonts by file name (blockPageFonts).
	PageFonts map[string][]byte
}

type nopNotifier struct{}

func (nopNotifier) Notify(string, string) {}

// New loads state, repairs anything left open by a crash and prepares the
// engine. Call Start to run it.
func New(o Options) (*Service, error) {
	var clock *clockGuard
	if o.Now == nil { // the real clock: guarded (a test's own clock isn't)
		clock = newClockGuard()
		o.Now = clock.now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Notifier == nil {
		o.Notifier = nopNotifier{}
	}
	if o.DataDir == "" {
		o.DataDir, _ = system.DataDir()
	}
	s := &Service{st: o.Store, ctl: o.Controller, now: o.Now, log: o.Logger, notifier: o.Notifier, dataDir: o.DataDir,
		schedEntry: map[int64]*schedRun{}, cooldown: map[string]time.Time{}, clock: clock, companion: o.Companion, openURL: o.OpenURL}

	kind := runtime.GOOS
	if o.Companion {
		kind = store.DeviceAndroid
	}
	if o.DeviceName == "" {
		o.DeviceName, _ = os.Hostname()
	}
	if err := s.st.SetSelf(o.DeviceName, kind); err != nil {
		return nil, fmt.Errorf("naming this device: %w", err)
	}

	fresh, err := s.seed()
	if err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}
	s.fresh = fresh
	s.FirstUse() // saved now on first run, worked out once for older databases
	if err := s.reload(); err != nil {
		return nil, err
	}
	if clock != nil {
		var cs clockState
		_, err := s.st.GetJSON(kvClock, &cs)
		s.logged("reading the clock guard's state", err)
		clock.resume(cs, s.Settings().ClockGuard)
		clock.check()
	}
	s.reloadPending()
	var m policy.ManualInput
	if ok, err := s.st.GetJSON(kvManual, &m); err == nil && ok && m.Until.After(s.now()) {
		s.manual = &m
	}

	// Crash repair: close entries left running, then restore the timer.
	if n, err := s.st.CloseDanglingTimeEntries(); err != nil {
		return nil, err
	} else if n > 0 {
		s.log.Info("closed dangling time entries", "count", n)
	}
	s.startedAt = s.now()
	s.timer = focus.New(focus.ConfigFrom(s.settings), focusStore{s.st, s}, s.now, s.onFocus)
	if !s.companion && s.voxelLeads(s.now()) {
		// Voxel Study is open and runs the timer (follow.go): shown as it is, nothing closed or
		// written; said before No-Game's first heartbeat, so Voxel Study never stops leading.
		s.timer.SetFollowing(true)
		s.sayFollowing(true)
		s.followRow()
	} else if fs, lastBeat, has := s.timerToTakeUp(); has {
		s.timer.Restore(fs, lastBeat)
	}
	if on, ok := s.voxelTaskSetting(); ok && !s.companion && on != s.settings.SubtasksCompleteTask {
		// Changed in Voxel Study while No-Game was closed: taken up, not published over.
		s.settings.SubtasksCompleteTask = on
		s.logged("taking up the task setting Voxel Study changed", s.st.SaveSettings(s.settings))
	}
	s.publishTimerSettings(s.settings)
	s.enf = enforcer.New(enforcer.Options{
		Controller: s.ctl,
		Resolve:    s.enforced, // nothing while Voxel Study blocks the apps (handover.go)
		Now:        s.now,
		OnEvent:    s.onBlock,
		Interval:   time.Duration(s.settings.PollSeconds) * time.Second,
		SelfPID:    uint32(os.Getpid()),
		Logger:     s.log,
	})
	sys := o.SystemProxy
	if sys == nil {
		sys = webOff{}
	}
	s.web = webblock.New(sys, s.log, s.onWebHit)
	s.web.SetPage(s.renderBlockPage, o.PageFonts)
	s.web.OnTamper(func(string) {
		s.notifier.Notify("Website blocking", "Something changed the proxy setting, so No-Game has turned website blocking back on.")
	})
	s.trk = tracker.New(s.ctl, s.st, s.now)
	s.trk.Configure(s.settings.TrackActivity, time.Duration(s.settings.IdleMin)*time.Minute)
	s.configureSites(s.settings)
	// After the timer: saving the settings asks the blocking policy.
	if s.companion {
		return s, nil
	}
	if err := s.offerBuiltinBackgrounds(fresh); err != nil {
		s.log.Warn("offering the built-in backgrounds", "err", err)
	}
	return s, nil
}

// closeOrphanSession finishes a phase whose state was lost.
func (s *Service) closeOrphanSession(f model.FocusSession) {
	end := f.HeartbeatAt
	if end.IsZero() || end.Before(f.StartedAt) {
		end = f.StartedAt
	}
	worked := int(end.Sub(f.StartedAt).Seconds())
	if worked > f.PlannedSec {
		worked = f.PlannedSec
	}
	f.EndedAt, f.ActualSec, f.InterruptReason = end, worked, "app closed"
	s.logged("closing a session left open", s.st.FinishFocusSession(f))
	if f.Kind != model.PhaseFocus {
		return
	}
	// Stretches recorded when it was paused stay; the rest, from the last
	// of them, is one more.
	start, left := f.StartedAt, worked
	if es, err := s.st.TimeEntriesOverlapping(f.StartedAt, end.Add(time.Second)); err == nil {
		for _, e := range es {
			if e.Source == model.EntryPomodoro && e.SourceID == f.ID {
				left -= e.Seconds
				if e.End.After(start) {
					start = e.End
				}
			}
		}
	}
	if left > 0 && end.After(start) {
		_, err := s.st.StartTimeEntry(model.TimeEntry{TaskID: f.TaskID, Source: model.EntryPomodoro, SourceID: f.ID,
			Start: start, End: end, Seconds: min(left, int(end.Sub(start).Seconds()))})
		s.logged("recording the focus of a session left open", err)
	}
}

// seed creates the default "Games" list on first run and points focus
// blocking at it. It reports whether this is the first run (a new user).
func (s *Service) seed() (bool, error) {
	if _, ok, err := s.st.GetKV(kvSeeded); err != nil || ok {
		return false, err
	}
	if s.companion {
		// The phone blocks nothing: its lists and protection are the
		// desktop's, by sync. A list of its own would make its focus
		// "blocking", and stopping it ask for an unlock for nothing.
		return true, s.st.SetKV(kvSeeded, "1")
	}
	l, err := s.st.SaveBlockList(importer.DefaultGames())
	if err != nil {
		return false, err
	}
	st, err := s.st.Settings()
	if err != nil {
		return false, err
	}
	st.FocusBlockListID = l.ID
	if err := s.st.SaveSettings(st); err != nil {
		return false, err
	}
	return true, s.st.SetKV(kvSeeded, "1")
}

// FirstRun reports whether this run made the database: a new user, whom
// the window greets with the getting-started guide.
func (s *Service) FirstRun() bool { return s.fresh }

// reload refreshes the in-memory copies used by the resolver.
func (s *Service) reload() error {
	// The settings are read and put in memory as one step against a save
	// (which writes the store, then memory): an older copy can't win.
	s.setMu.Lock()
	st, err := s.st.Settings()
	if err == nil {
		s.mu.Lock()
		s.settings = st
		s.mu.Unlock()
	}
	s.setMu.Unlock()
	if err != nil {
		return err
	}
	scheds, err := s.st.Schedules()
	if err != nil {
		return err
	}
	ls, err := s.st.BlockLists()
	if err != nil {
		return err
	}
	ov, err := s.st.ActiveOverrides(s.now())
	if err != nil {
		return err
	}
	lists := make(map[int64]model.BlockList, len(ls))
	for _, l := range ls {
		lists[l.ID] = l
	}
	s.mu.Lock()
	s.schedules, s.lists, s.overrides = scheds, lists, ov
	s.mu.Unlock()
	return nil
}

// Start runs the enforcer, the tracker and the service loop, and cleans
// up files earlier runs left behind (off the startup path).
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	if !s.companion {
		if err := s.web.Start(); err != nil {
			s.log.Error("website blocking", "err", err)
		}
		s.wg.Add(2)
		go func() { defer s.wg.Done(); s.enf.Run(ctx) }()
		go func() { defer s.wg.Done(); s.trk.Run(ctx) }()
	}
	// The desktop serves its paired phone, if it has one, and Voxel Study
	// doesn't.
	if !s.companion {
		s.sayYieldsSync()
		s.syncHandOver(s.now())
	}
	s.logged("starting the sync server", s.startSyncServer(false))
	s.wg.Add(2)
	go func() { defer s.wg.Done(); s.loop(ctx) }()
	go func() { defer s.wg.Done(); s.purgeOldNotes(); s.cleanLeftovers(ctx) }()
}

// webOff is the system proxy when website blocking isn't wired up.
type webOff struct{}

func (webOff) Install(string) (webblock.Upstream, error) { return webblock.Upstream{}, errWebOff }
func (webOff) Current() (string, error)                  { return "", nil }
func (webOff) Uninstall() error                          { return nil }

var errWebOff = errors.New("website blocking is not available")

// Shutdown stops the goroutines and closes running entries at now. The
// Pomodoro state stays saved so a restart resumes it.
func (s *Service) Shutdown() {
	if s.cancel != nil {
		s.cancel()
	}
	// Restore the proxy setting first, so it is undone even if an engine
	// goroutine is stuck (e.g. in a call to a hung program); Update does
	// nothing after Stop.
	s.web.Stop()
	s.stopSyncServer()
	if s.cancel != nil {
		done := make(chan struct{})
		go func() { s.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(shutdownWait):
			s.log.Warn("shutdown: the engine didn't stop in time; quitting anyway")
		}
	}
	now := s.now()
	s.mu.Lock()
	for id, r := range s.schedEntry {
		s.logged("closing a scheduled block's time at shutdown", s.st.FinishTimeEntry(r.entry, r.endAt(now), -1))
		delete(s.schedEntry, id)
	}
	if s.stopwatch != nil {
		s.logged("closing the manual timer at shutdown", s.st.FinishTimeEntry(s.stopwatch.ID, now, -1))
		s.stopwatch = nil
	}
	s.mu.Unlock()
}

// shutdownWait is how long Shutdown waits for the engine's goroutines.
var shutdownWait = 3 * time.Second

// Subscribe registers fn for all events.
func (s *Service) Subscribe(fn func(Event)) {
	s.subMu.Lock()
	s.subs = append(s.subs, fn)
	s.subMu.Unlock()
}

// logged logs err from what, if there is one: a write the caller can do
// no more about than say so (recovering at start, closing at shutdown),
// rather than lose it without a trace.
func (s *Service) logged(what string, err error) {
	if err != nil {
		s.log.Warn(what, "err", err)
	}
}

func (s *Service) emit(e Event) {
	if e.Kind == EvFocus || e.Kind == EvSettings { // the timer, or its lengths
		s.timerChanged()
	}
	switch e.Kind {
	case EvFocus, EvSettings, EvTasks, EvNotes, EvTime: // records a phone has
		s.dataChanged()
	}
	s.subMu.Lock()
	subs := append([]func(Event){}, s.subs...)
	s.subMu.Unlock()
	for _, fn := range subs {
		fn(e)
	}
}

// resolve builds the current policy. It is called by the enforcer every
// poll and by the service loop every second, so it only reads memory.
func (s *Service) resolve(now time.Time) policy.Policy {
	s.mu.RLock()
	st := s.settings
	in := policy.Input{Now: now, Schedules: s.schedules, Lists: s.lists, Overrides: s.overrides, Manual: s.manual}
	s.mu.RUnlock()
	fs := s.timer.State()
	ends := fs.EndsAt
	if fs.Paused { // when it would end if resumed now
		ends = now.Add(fs.Remaining(now))
	}
	in.Focus = policy.FocusInput{Phase: fs.Phase, Running: fs.Running(), Active: fs.Active(), EndsAt: ends,
		ListID: st.FocusBlockListID, Action: st.FocusAction, BlockDuringBreaks: st.BlockDuringBreaks,
		Between: blocksBetween(fs, st), WaitUntil: fs.Wait.Until()}
	return policy.Resolve(in)
}

// Policy returns the current blocking state.
func (s *Service) Policy() policy.Policy { return s.resolve(s.now()) }

func (s *Service) loop(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var lastBeat, lastRemind, lastOverrides time.Time
	var lastDay string
	for {
		s.guardClock()
		now := s.now()
		// When a day ends, record what wasn't done and let the UI start
		// the new day (daily tasks unticked again).
		if d := dayOf(now); d != lastDay {
			// The desktop closes days (task history, daily tasks unticked);
			// the phone gets the result by sync, so nothing is counted twice.
			if !s.companion {
				if err := s.closeDays(now); err != nil {
					slog.Warn("record task history", "err", err)
				}
			}
			if lastDay != "" {
				s.emit(Event{Kind: EvTasks})
			}
			lastDay = d
		}
		s.timer.Tick() // nothing while following Voxel Study's timer
		if !s.companion {
			// Shared with Voxel Study on the desktop (shared.go); the phone has no Voxel Study.
			s.shareTimer(now)
			s.watchAway(now)
			s.syncSchedules(now)
			s.handOver(now)
			s.syncHandOver(now)
			s.syncWeb(now)
		}
		if now.Sub(lastBeat) >= time.Minute {
			lastBeat = now
			s.heartbeat(now)
			s.saveClock()
		}
		if now.Sub(lastRemind) >= 30*time.Second {
			lastRemind = now
			s.remind(now)
		}
		if now.Sub(lastOverrides) >= 30*time.Second {
			lastOverrides = now
			s.refreshOverrides(now)
		}
		s.applyDue(now)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) refreshOverrides(now time.Time) {
	ov, err := s.st.ActiveOverrides(now)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.overrides = ov
	if s.manual != nil && !s.manual.Until.After(now) {
		s.manual = nil
		s.logged("forgetting an ended Focus now", s.st.DeleteKV(kvManual))
	}
	s.mu.Unlock()
}

// schedRun is the running time entry of an active schedule.
type schedRun struct {
	entry int64
	end   time.Time // when the block ends
	seen  time.Time // last time the block was seen active
}

// endAt is when the entry ends if it is closed at now: at the block's end,
// or when the app last saw it if that was long ago (the computer slept, so
// waking up at 18:00 doesn't make a 10–11 block last 8 hours).
func (r *schedRun) endAt(now time.Time) time.Time {
	end := now
	if r.end.Before(end) {
		end = r.end
	}
	if now.Sub(r.seen) > sleepGap && r.seen.Before(end) {
		end = r.seen
	}
	return end
}

// sleepGap: a loop pass this late means the computer slept (the loop runs
// every second).
const sleepGap = 2 * time.Minute

// syncSchedules starts and ends schedule time entries, auto-starts focus
// for scheduled tasks and announces policy changes.
func (s *Service) syncSchedules(now time.Time) {
	pol := s.resolve(now)
	current := map[int64]policy.Source{}
	for _, src := range pol.Scheduled {
		current[src.ID] = src
	}
	s.mu.Lock()
	var started []model.Schedule
	var ended []int64
	// End entries first: one whose block ended while the computer slept
	// may be followed by the next block of the same schedule.
	for id, r := range s.schedEntry {
		if src, ok := current[id]; !ok || now.Sub(r.seen) > sleepGap || !src.Until.Equal(r.end) {
			s.logged("closing a scheduled block's time", s.st.FinishTimeEntry(r.entry, r.endAt(now), -1))
			delete(s.schedEntry, id)
			ended = append(ended, id)
		}
	}
	for id, src := range current {
		if r, ok := s.schedEntry[id]; ok {
			r.seen = now
			continue
		}
		sc, ok := s.scheduleByID(id)
		if !ok {
			continue
		}
		e, err := s.st.StartTimeEntry(model.TimeEntry{TaskID: sc.TaskID, Source: model.EntrySchedule, SourceID: id, Start: now})
		if err != nil {
			s.log.Error("start schedule entry", "err", err)
			continue
		}
		s.schedEntry[id] = &schedRun{entry: e.ID, end: src.Until, seen: now}
		started = append(started, sc)
	}
	s.mu.Unlock()

	for _, sc := range started {
		w, _ := schedule.ActiveWindow(sc, now)
		fresh := now.Sub(w.Start) < 2*time.Minute // don't re-announce after a restart mid-block
		if fresh {
			body := fmt.Sprintf("Until %s.", w.End.Format("15:04"))
			if sc.BlockListID != 0 {
				body = fmt.Sprintf("Blocking is on until %s.", w.End.Format("15:04"))
			}
			s.notifier.Notify(sc.Title+" started", body)
		}
		if sc.AutoStartFocus && fresh && !s.timer.State().Active() {
			id := sc.TaskID
			if id == 0 {
				id = -1 // keep the task typed on the Focus page
			}
			m := focus.ModeFrom(s.Settings().ScheduleTimer)
			kind := ReqStartFocusPomo
			if m == focus.ModeFlow {
				kind = ReqStartFocusFlow
			}
			s.lead(func() { s.timer.StartFocusIn(m, id) }, kind, max(id, 0))
		}
	}
	if len(ended) > 0 {
		s.emit(Event{Kind: EvTime})
	}

	active := ""
	for _, src := range pol.Active {
		active += src.Key() + ";"
	}
	s.mu.Lock()
	changed := pol.Fingerprint != s.lastFP || active != s.lastActive
	s.lastFP, s.lastActive = pol.Fingerprint, active
	s.mu.Unlock()
	if changed || len(started) > 0 {
		s.enf.Wake()
		s.emit(Event{Kind: EvPolicy})
	}
}

func (s *Service) scheduleByID(id int64) (model.Schedule, bool) {
	for _, sc := range s.schedules {
		if sc.ID == id {
			return sc, true
		}
	}
	return model.Schedule{}, false
}

func (s *Service) heartbeat(now time.Time) {
	s.mu.RLock()
	ids := make([]int64, 0, len(s.schedEntry)+1)
	for _, r := range s.schedEntry {
		ids = append(ids, r.entry)
	}
	if s.stopwatch != nil {
		ids = append(ids, s.stopwatch.ID)
	}
	s.mu.RUnlock()
	if len(ids) > 0 {
		if err := s.st.HeartbeatTimeEntries(ids, now); err != nil {
			s.log.Error("heartbeat", "err", err)
		}
	}
	// The store split a manual timer that ran on through a sleep: the time
	// before it was saved and the entry starts again now. Mirror that, so
	// the timer shows the time worked, not the time asleep.
	s.mu.Lock()
	if sw := s.stopwatch; sw != nil {
		if now.Sub(s.swBeat) > store.SleepGap {
			if s.swBeat.After(sw.Start) {
				sw.Seconds += int(s.swBeat.Sub(sw.Start).Seconds())
			}
			sw.Start = now
		}
		s.swBeat = now
	}
	s.mu.Unlock()
}

func (s *Service) remind(now time.Time) {
	due, err := s.st.DueForReminder(now)
	if err != nil {
		return
	}
	for _, t := range due {
		s.notifier.Notify("Task due", t.Title)
		s.logged("marking a task reminded", s.st.MarkReminded(t.ID, now))
	}
}

func (s *Service) onFocus(st focus.State, tr *focus.Transition) {
	// Focus started (by hand, by a schedule, after a break) with no task:
	// it works on the top task of the Home page list (Settings:
	// FocusTakesTopTask). Time only goes to the task chosen while the timer
	// runs.
	if tr != nil && !tr.Followed && tr.To == model.PhaseFocus && st.TaskID == 0 && s.Settings().FocusTakesTopTask {
		if id := s.TopTask(); id != 0 {
			s.timer.SetTask(id)
			now := s.timer.State()
			if now.SessionID == 0 { // its row may not be written yet: st has its ID
				now.SessionID = st.SessionID
			}
			st = now
		}
	}
	if tr != nil {
		// A pause was for the phase that just ended, not the next one.
		s.endSessionOverrides(model.SourceFocus)
		// The UI plays the sound cues (see Beep).
		if tr.Completed && !tr.Followed { // Voxel Study tells its own
			switch {
			case tr.From == model.PhaseFocus:
				s.notifyFocusDone(st, st.Phase.IsBreak())
			case tr.From.IsBreak():
				s.notifyBreakOver(st)
			}
		}
		if s.enf != nil {
			s.enf.Wake()
		}
	}
	s.emit(Event{Kind: EvFocus, Focus: st, Transition: tr})
}

func (s *Service) onBlock(ev enforcer.Event) {
	inserted, err := s.st.RecordBlockEvent(ev.BlockEvent)
	if err != nil {
		s.log.Error("record block event", "err", err)
	}
	if !inserted {
		return
	}
	now := s.now()
	s.mu.Lock()
	quiet := now.Sub(s.cooldown[ev.Exe]) < time.Minute // relaunch loops would spam
	if !quiet {
		s.cooldown[ev.Exe] = now
	}
	s.mu.Unlock()
	if !quiet {
		var body string
		switch {
		case ev.Action == model.ActionTerminate && ev.OK:
			body = fmt.Sprintf("Closed %s (%s).", ev.Exe, ev.Title)
		case ev.Action == model.ActionTerminate:
			body = fmt.Sprintf("Couldn't close %s (it may need admin rights), so it was minimized instead.", ev.Exe)
		case ev.Action == model.ActionMinimize:
			body = fmt.Sprintf("Minimized %s (%s).", ev.Exe, ev.Title)
		default:
			body = fmt.Sprintf("%s is on your block list (%s).", ev.Exe, ev.Title)
		}
		s.notifier.Notify("Blocked", body)
	}
	e := ev
	s.emit(Event{Kind: EvBlock, Block: &e})
}

// focusStore adapts the store to focus.Store.
type focusStore struct {
	*store.Store
	s *Service
}

// SaveFocusState saves the timer to the shared timer (shared.go), and to the
// setting No-Game used before, so an older No-Game finds it too.
func (f focusStore) SaveFocusState(st focus.State) error {
	rev, err := f.SaveSharedTimer(st, store.AppNoGame, f.s.now())
	if err != nil {
		return err
	}
	f.s.timerRev.Store(rev)
	return f.SetJSON(kvFocusState, st)
}

// ---------------------------------------------------------------- settings

// Settings returns the current settings.
func (s *Service) Settings() model.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// SaveSettings validates, stores and applies settings. A change that
// loosens the protection or blocking needs an unlock and waits (a pending
// change, see protection.go); the rest applies now, and a *Queued error
// says what waits:
//   - the password changed or removed: StrictCoolOffMin;
//   - a looser restriction (a lower ProtectionLevel, a shorter countdown,
//     the password no longer asked for, a looser setting of it): at once,
//     with the unlock, and not at all while a strict block is protected;
//   - a looser timer (a lower TimerLevel, a shorter countdown, shorter
//     focus or longer breaks, Pomodoro's or Flow's): at once, with the
//     timer's unlock (see timerLoosened);
//   - looser limits (pauses allowed, longer, more of them): from the next
//     day (LimitsNextDay), at least CoolOffMin;
//   - not starting with Windows, no watchdog, a slower check: CoolOffMin,
//     and not at all while a strict block is protected;
//   - weaker focus blocking while it blocks: CoolOffMin, and not at all
//     while strict.
//
// Setting a password for the first time turns on asking for it. Password
// only and Strict need a password (ErrNeedPassword); going to one drops a
// removal of the password waiting.
func (s *Service) SaveSettings(st model.Settings, token string) error {
	s.setMu.Lock()
	defer s.setMu.Unlock()
	old := s.Settings()
	if old.Password == "" && st.Password != "" {
		st.RequirePassword = true
	}
	st.Sanitize()
	st.NeverSites = normalizeSites(st.NeverSites)
	if err := needPassword(old, st); err != nil {
		return err
	}
	now := s.now()
	// The waits are the ones in force when the change is asked for: a save
	// shortening them doesn't shorten its own changes'.
	cool := time.Duration(old.CoolOffMin) * time.Minute
	limitsDue := cool
	if old.LimitsNextDay {
		limitsDue = max(cool, tomorrow(now).Sub(now))
	}
	type change struct {
		key, label string
		wait       time.Duration
		action     Action
	}
	var loose []change
	add := func(key, label string, wait time.Duration, a Action) {
		loose = append(loose, change{key, label, wait, a})
	}
	protect := time.Duration(old.StrictCoolOffMin) * time.Minute
	strictNow := s.strictProtected()
	if restrictionLoosened(old, st) {
		if strictNow {
			return s.strictErr(anyStrict)
		}
		add("protection_level", "Loosen the restriction", 0, ActProtection) // at once, with the unlock
	}
	if timerLoosened(old, st) {
		add("timer_level", "Loosen the timer", 0, ActLoosenTimer) // at once, with the timer's unlock
	}
	switch {
	case old.Password != "" && st.Password == "":
		add("password", "Remove the password", protect, ActProtection)
	case old.Password != "" && st.Password != old.Password:
		add("password", "Change the password", protect, ActProtection)
	}
	if !old.AllowOverrides && st.AllowOverrides {
		add("allow_overrides", "Allow pausing blocking", limitsDue, ActProtection)
	}
	if st.MaxOverrideMin > old.MaxOverrideMin {
		add("max_override_min", fmt.Sprintf("Pauses of up to %d minutes", st.MaxOverrideMin), limitsDue, ActProtection)
	}
	if old.DailyOverrideBudget > 0 && (st.DailyOverrideBudget == 0 || st.DailyOverrideBudget > old.DailyOverrideBudget) {
		label := "No limit on pauses a day"
		if st.DailyOverrideBudget > 0 {
			label = fmt.Sprintf("%d pauses a day", st.DailyOverrideBudget)
		}
		add("daily_override_budget", label, limitsDue, ActProtection)
	}
	system := []struct {
		key, label string
		looser     bool
	}{
		{"autostart", "Don't start with Windows", old.Autostart && !st.Autostart},
		{"watchdog", "Turn off the watchdog", old.Watchdog && !st.Watchdog},
		{"poll_seconds", fmt.Sprintf("Check apps every %d seconds", st.PollSeconds), st.PollSeconds > old.PollSeconds},
	}
	for _, f := range system {
		if f.looser {
			if strictNow {
				return s.strictErr(anyStrict)
			}
			add(f.key, f.label, cool, ActProtection)
		}
	}
	// The timer's blocking is weakened by a list without all of the old
	// one's rules (or none), a weaker action, or no more blocking in breaks
	// or between sessions. While it blocks, that waits; between sessions it
	// is made at once, with the unlock all the same.
	{
		n, blocking, wait := len(loose), s.focusBlocking(), time.Duration(0)
		if blocking {
			wait = cool
		}
		if !s.listCovers(st.FocusBlockListID, old.FocusBlockListID) {
			add("focus_block_list_id", "Focus sessions: a list that blocks less", wait, ActChange)
		}
		if st.FocusAction.Strength() < old.FocusAction.Strength() {
			add("focus_action", "Focus sessions: a weaker action", wait, ActChange)
		}
		if old.BlockDuringBreaks && !st.BlockDuringBreaks {
			add("block_during_breaks", "Don't block during breaks", wait, ActChange)
		}
		if old.BlockBetweenSessions && !st.BlockBetweenSessions {
			add("block_between_sessions", "Don't block between sessions", wait, ActChange)
		}
		if blocking && len(loose) > n && s.Policy().Strict() {
			return s.strictErr(anyStrict)
		}
	}
	// Changes that don't loosen anything apply now, as do loosening ones
	// with no wait; the others are kept as they are until they're due.
	// One unlock covers them all: for the protection itself if any is.
	// A looser timer alone asks the timer's unlock; with blocking loosened
	// too, the stronger of the two restrictions'.
	need, a, timer, blocking := false, ActChange, false, false
	for _, c := range loose {
		if c.action == "" {
			continue
		}
		need = true
		switch c.action {
		case ActLoosenTimer:
			timer = true
		case ActProtection:
			a, blocking = ActProtection, true
		default:
			blocking = true
		}
	}
	if timer && unlockFor(old, blocking, timer).timer {
		a = ActLoosenTimer
	}
	if need {
		if err := s.proof(token, a); err != nil {
			return err
		}
	}
	nowSt, waiting := st, loose[:0:0]
	oldMap, newMap := settingsMap(old), settingsMap(st)
	for _, c := range loose {
		if c.wait <= 0 {
			continue
		}
		var err error
		if nowSt, err = withSetting(nowSt, c.key, oldMap[c.key]); err != nil {
			return err
		}
		waiting = append(waiting, c)
	}
	// What is set now replaces anything waiting for the same setting.
	for key := range newMap {
		if string(newMap[key]) != string(oldMap[key]) {
			s.dropPending(model.PendingSetting, 0, key)
		}
	}
	// Password only and Strict ask for the password: a change waiting to
	// take it away goes (a new password waiting stays).
	if needsPassword(st.ProtectionLevel) && !needsPassword(old.ProtectionLevel) {
		for _, p := range s.PendingChanges() {
			if p.Kind == model.PendingSetting && (p.Key == "password" && p.Payload == `""` || p.Key == "require_password") {
				_, err := s.st.DeletePending(p.ID)
				s.logged("dropping a change no longer needed", err)
				s.reloadPending()
			}
		}
	}
	if err := s.applySettings(nowSt); err != nil {
		return err
	}
	var first *Queued
	for _, c := range waiting {
		err := s.later(model.PendingChange{Kind: model.PendingSetting, Key: c.key, Label: c.label,
			Payload: string(newMap[c.key])}, c.wait)
		var q *Queued
		switch {
		case errors.As(err, &q):
			if first == nil || q.Due.Before(first.Due) {
				more := 0
				if first != nil {
					more = first.More + 1
				}
				q.More = more
				first = q
			} else {
				first.More++
			}
		case err != nil:
			return err
		}
	}
	if first != nil {
		return first
	}
	return nil
}

// applySettings stores and applies settings, with no checks.
func (s *Service) applySettings(st model.Settings) error {
	old := s.Settings()
	if err := s.st.SaveSettings(st); err != nil {
		return err
	}
	if old.Autostart != st.Autostart || st.Autostart {
		if err := system.SetAutostart(st.Autostart); err != nil {
			s.log.Error("autostart", "err", err)
		}
	}
	s.mu.Lock()
	s.settings = st
	s.mu.Unlock()
	s.timer.SetConfig(focus.ConfigFrom(st))
	s.publishTimerSettings(st)
	s.trk.Configure(st.TrackActivity, time.Duration(st.IdleMin)*time.Minute)
	s.configureSites(st)
	s.enf.SetInterval(time.Duration(st.PollSeconds) * time.Second)
	s.enf.Wake()
	s.emit(Event{Kind: EvSettings})
	return nil
}

// focusBlocking reports whether the timer's phase blocks, or would if
// blocking weren't paused (a pause doesn't make it weaker to change).
func (s *Service) focusBlocking() bool {
	pol := s.Policy()
	for _, src := range append(append([]policy.Source(nil), pol.Active...), pol.Overridden...) {
		if src.Kind == model.SourceFocus {
			return true
		}
	}
	return false
}

// CanQuit decides whether the app may exit now: not while a strict block
// is protected (on, paused or about to start), and otherwise with an
// unlock.
func (s *Service) CanQuit(token string) error {
	if s.strictProtected() {
		return s.strictErr(anyStrict)
	}
	return s.proof(token, ActQuit)
}

// ImportPython imports a No-Game-Python config file, with an unlock. Its
// password is taken only when none is set: changing one waits (see
// SaveSettings).
func (s *Service) ImportPython(path, token string) (importer.Result, error) {
	if err := s.proof(token, ActRestore); err != nil {
		return importer.Result{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return importer.Result{}, err
	}
	defer f.Close()
	res, err := importer.Import(f, s.st)
	if err == nil && res.Password != "" && s.Settings().Password == "" {
		// Allowed by the check above (a schedule just imported may be
		// blocking now, so it isn't asked again); reload applies it.
		st := s.Settings()
		st.Password, st.RequirePassword = res.Password, res.RequirePassword
		if err = s.st.SaveSettings(st); err == nil {
			res.PasswordImported = true
		}
	}
	if rerr := s.reload(); err == nil {
		err = rerr
	}
	s.enf.Wake()
	s.emit(Event{Kind: EvSchedules})
	s.emit(Event{Kind: EvLists})
	s.emit(Event{Kind: EvSettings})
	return res, err
}
