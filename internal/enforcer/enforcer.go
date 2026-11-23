// Package enforcer runs the blocking loop: snapshot → diff → match → act.
//
// Cost model: when nothing is blocked it does not scan at all and sleeps
// until the policy can next change. While a block is active it takes one
// process snapshot per interval (≈1 ms on Windows) and only examines PIDs it
// has not seen under the current policy.
package enforcer

import (
	"context"
	"log/slog"
	"sort"
	"sync/atomic"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
)

// MaxIdleWait caps how long the loop sleeps when nothing is blocked, as a
// safety net against a missed wake-up.
const MaxIdleWait = time.Minute

// Event is reported for every new enforcement action.
type Event struct {
	model.BlockEvent
	Title string // source title, for notifications
	Err   error
}

// Enforcer applies a Policy to running processes.
type Enforcer struct {
	ctl     platform.Controller
	resolve func(time.Time) policy.Policy
	now     func() time.Time
	onEvent func(Event)
	// interval is atomic: Settings changes it from another goroutine
	// while the loop reads it.
	interval atomic.Int64 // time.Duration
	selfPID  uint32
	log      *slog.Logger
	wake     chan struct{}

	known   map[uint32]string // pid → exe examined under lastFP
	lastFP  string
	tracked map[uint32]tracked // minimize targets that stay alive
	killed  map[uint32]bool    // PIDs terminated during this poll
}

type tracked struct {
	exe     string
	created time.Time
}

// Options configures an Enforcer.
type Options struct {
	Controller platform.Controller
	Resolve    func(time.Time) policy.Policy
	Now        func() time.Time
	OnEvent    func(Event)
	Interval   time.Duration
	SelfPID    uint32
	Logger     *slog.Logger
}

// New creates an Enforcer.
func New(o Options) *Enforcer {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Interval <= 0 {
		o.Interval = time.Second
	}
	if o.OnEvent == nil {
		o.OnEvent = func(Event) {}
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	e := &Enforcer{ctl: o.Controller, resolve: o.Resolve, now: o.Now, onEvent: o.OnEvent,
		selfPID: o.SelfPID, log: o.Logger, wake: make(chan struct{}, 1),
		known: map[uint32]string{}, tracked: map[uint32]tracked{}}
	e.interval.Store(int64(o.Interval))
	return e
}

// SetInterval changes the poll interval used while a block is active. It
// is safe to call while Run is running; call Wake to apply it at once.
func (e *Enforcer) SetInterval(d time.Duration) {
	if d > 0 {
		e.interval.Store(int64(d))
	}
}

// Wake makes the loop re-evaluate the policy immediately (call it after any
// change to schedules, lists, focus state or overrides).
func (e *Enforcer) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Run loops until ctx is cancelled.
func (e *Enforcer) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
		case <-timer.C:
		}
		wait := e.Tick()
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
	}
}

// Tick runs one evaluation and returns how long to wait before the next.
func (e *Enforcer) Tick() time.Duration {
	now := e.now()
	pol := e.resolve(now)
	if pol.Empty() {
		e.reset()
		wait := MaxIdleWait
		if !pol.Next.IsZero() {
			if d := pol.Next.Sub(now); d < wait {
				wait = d
			}
		}
		if wait < 50*time.Millisecond {
			wait = 50 * time.Millisecond
		}
		return wait
	}
	e.enforce(now, pol)
	wait := time.Duration(e.interval.Load())
	if !pol.Next.IsZero() {
		if d := pol.Next.Sub(now); d > 0 && d < wait {
			wait = d
		}
	}
	return wait
}

func (e *Enforcer) reset() {
	if len(e.known) > 0 || len(e.tracked) > 0 || e.lastFP != "" {
		e.known = map[uint32]string{}
		e.tracked = map[uint32]tracked{}
		e.lastFP = ""
	}
}

func (e *Enforcer) enforce(now time.Time, pol policy.Policy) {
	procs, err := e.ctl.Snapshot()
	if err != nil {
		e.log.Warn("snapshot failed", "err", err)
		return
	}
	if pol.Fingerprint != e.lastFP {
		// Rules changed: everything running must be examined again.
		e.known = map[uint32]string{}
		e.tracked = map[uint32]tracked{}
		e.lastFP = pol.Fingerprint
	}
	children := map[uint32][]platform.Proc{}
	alive := make(map[uint32]string, len(procs))
	for _, p := range procs {
		alive[p.PID] = p.Exe
		if p.PPID != p.PID {
			children[p.PPID] = append(children[p.PPID], p)
		}
	}
	e.killed = map[uint32]bool{}
	retry := map[uint32]bool{}
	for _, p := range procs {
		if p.PID == 0 || p.PID == e.selfPID || e.killed[p.PID] {
			continue
		}
		if prev, ok := e.known[p.PID]; ok && prev == p.Exe {
			continue // already examined under this policy
		}
		if e.examine(now, pol, p, children) {
			retry[p.PID] = true
		}
	}
	// Remember what we saw; dead PIDs drop out so a reused PID is
	// re-examined. That includes the ones just killed: a game started again
	// at once can get the same PID back before the next snapshot. (The
	// snapshot has no start times to tell processes apart, and reading
	// them for every process on every poll would cost far more.)
	e.known = make(map[uint32]string, len(alive))
	for pid, exe := range alive {
		if !e.killed[pid] && !retry[pid] {
			e.known[pid] = exe
		}
	}
	// Keep minimized apps minimized when the user restores them.
	for pid, t := range e.tracked {
		if exe, ok := alive[pid]; !ok || exe != t.exe {
			delete(e.tracked, pid)
			continue
		}
		if n, err := e.ctl.Minimize(pid); err == nil && n > 0 {
			e.log.Info("re-minimized", "exe", t.exe, "pid", pid, "windows", n)
		}
	}
}

// examine matches one process and acts on it. It returns true when it
// could not decide because the path could not be read, so the process is
// looked at again on the next poll.
func (e *Enforcer) examine(now time.Time, pol policy.Policy, p platform.Proc, children map[uint32][]platform.Proc) (retry bool) {
	// The path is read up front when a rule needs it, or when the name is
	// a system process's: only the path tells the real one from a game
	// renamed svchost.exe.
	path, fetched := "", false
	var pathErr error
	if pol.NeedsPath() || platform.IsProtected(p.Exe) {
		path, pathErr = e.ctl.ImagePath(p.PID)
		fetched = true
	}
	d, ok := pol.MatchProc(p, path)
	if !ok {
		// Reading the path can fail right as a process starts; letting it
		// off for good would let a folder rule miss it.
		return pathErr != nil
	}
	if !fetched {
		// Matched by name: never act on a program in the Windows folder
		// (a pattern like "*host*.exe" also matches dllhost.exe). If the
		// path can't be read, the name was checked already.
		if path, _ = e.ctl.ImagePath(p.PID); path != "" && platform.ProtectedProcess(p.Exe, path) {
			return false
		}
	}
	created, err := e.ctl.CreateTime(p.PID)
	if err != nil {
		created = time.Unix(0, 0) // still act; dedupe falls back to PID only
	}
	ev := Event{BlockEvent: model.BlockEvent{At: now, Exe: p.Exe, PID: p.PID, ProcCreatedAt: created,
		Action: d.Action, Source: d.Source.Kind, SourceID: d.Source.ID}, Title: d.Source.Title}

	switch d.Action {
	case model.ActionTerminate:
		err := e.killTree(p, created, children)
		ev.OK, ev.Err = err == nil, err
		if err != nil {
			// Typically access denied (elevated or anti-cheat protected
			// process). Fall back to keeping it minimized.
			e.log.Warn("terminate failed, falling back to minimize", "exe", p.Exe, "pid", p.PID, "err", err)
			e.onEvent(ev)
			e.ctl.Minimize(p.PID)
			e.tracked[p.PID] = tracked{exe: p.Exe, created: created}
			return false
		}
		e.log.Info("terminated", "exe", p.Exe, "pid", p.PID, "source", d.Source.Title)
	case model.ActionMinimize:
		_, err := e.ctl.Minimize(p.PID)
		ev.OK, ev.Err = err == nil, err
		e.tracked[p.PID] = tracked{exe: p.Exe, created: created}
	case model.ActionNotify:
		ev.OK = true
	}
	e.onEvent(ev)
	return false
}

// killTree terminates p and its descendants, children first. A child only
// counts if it started after its parent: Windows reuses PIDs, so a PPID can
// point at an unrelated newer process. A child is protected as a matched
// process is (platform.ProtectedProcess): by where its program is, so
// Windows' own programs a game started are left alone, and by its name
// only when its path can't be read.
func (e *Enforcer) killTree(root platform.Proc, rootCreated time.Time, children map[uint32][]platform.Proc) error {
	type node struct {
		p     platform.Proc
		depth int
	}
	var order []node
	seen := map[uint32]bool{root.PID: true}
	var walk func(pid uint32, created time.Time, depth int)
	walk = func(pid uint32, created time.Time, depth int) {
		for _, c := range children[pid] {
			if seen[c.PID] || c.PID == e.selfPID {
				continue
			}
			if path, _ := e.ctl.ImagePath(c.PID); platform.ProtectedProcess(c.Exe, path) {
				continue
			}
			cc, err := e.ctl.CreateTime(c.PID)
			if err != nil || cc.Before(created) {
				continue
			}
			seen[c.PID] = true
			order = append(order, node{c, depth})
			walk(c.PID, cc, depth+1)
		}
	}
	walk(root.PID, rootCreated, 1)
	sort.SliceStable(order, func(i, j int) bool { return order[i].depth > order[j].depth })
	for _, n := range order {
		if err := e.ctl.Terminate(n.p.PID); err != nil {
			e.log.Debug("child terminate failed", "exe", n.p.Exe, "pid", n.p.PID, "err", err)
			continue
		}
		e.killed[n.p.PID] = true
	}
	if err := e.ctl.Terminate(root.PID); err != nil {
		return err
	}
	e.killed[root.PID] = true
	return nil
}
