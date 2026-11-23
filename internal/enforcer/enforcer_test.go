package enforcer

import (
	"context"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
)

var t0 = time.Date(2026, 10, 6, 10, 30, 0, 0, time.UTC)

type harness struct {
	fake   *platform.Fake
	e      *Enforcer
	events []Event
	in     policy.Input
}

func newHarness(action model.Action) *harness {
	h := &harness{fake: platform.NewFake()}
	h.in = policy.Input{
		Now:   t0,
		Lists: map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{{Value: "steam.exe"}, {Value: "game.exe"}}}},
		Schedules: []model.Schedule{{ID: 7, Title: "Study", Enabled: true, DaysMask: model.AllDays,
			StartMin: 10 * 60, EndMin: 12 * 60, BlockListID: 1, Action: action}},
	}
	h.e = New(Options{
		Controller: h.fake,
		Resolve:    func(now time.Time) policy.Policy { h.in.Now = now; return policy.Resolve(h.in) },
		Now:        func() time.Time { return h.in.Now },
		OnEvent:    func(ev Event) { h.events = append(h.events, ev) },
		SelfPID:    999,
	})
	return h
}

func TestTerminatesTreeAndSkipsUnrelated(t *testing.T) {
	h := newHarness(model.ActionTerminate)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, PPID: 1, Exe: "steam.exe"}, Created: t0.Add(-time.Hour)})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 11, PPID: 10, Exe: "steamwebhelper.exe"}, Created: t0.Add(-50 * time.Minute)})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 12, PPID: 11, Exe: "steamwebhelper.exe"}, Created: t0.Add(-49 * time.Minute)})
	// PPID 10 but older than steam.exe: its real parent died and PID 10 was reused.
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 13, PPID: 10, Exe: "notes.exe"}, Created: t0.Add(-2 * time.Hour)})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 20, PPID: 1, Exe: "code.exe"}})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 21, PPID: 10, Exe: "explorer.exe"}, Created: t0})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 999, PPID: 1, Exe: "steam.exe"}}) // ourselves (silly, but safe)

	if wait := h.e.Tick(); wait != time.Second {
		t.Fatalf("active policy should poll at 1s, got %v", wait)
	}
	for _, pid := range []uint32{10, 11, 12} {
		if h.fake.Alive(pid) {
			t.Errorf("pid %d should be killed", pid)
		}
	}
	for _, pid := range []uint32{13, 20, 21, 999} {
		if !h.fake.Alive(pid) {
			t.Errorf("pid %d must survive", pid)
		}
	}
	if len(h.fake.Killed) != 3 || h.fake.Killed[0] != 12 {
		t.Errorf("children should die first, got %v", h.fake.Killed)
	}
	if len(h.events) != 1 || !h.events[0].OK || h.events[0].SourceID != 7 || h.events[0].Title != "Study" {
		t.Fatalf("events %+v", h.events)
	}
}

func TestOnlyNewPIDsExamined(t *testing.T) {
	h := newHarness(model.ActionNotify)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, Exe: "steam.exe"}})
	h.e.Tick()
	h.e.Tick()
	h.e.Tick()
	if len(h.events) != 1 {
		t.Fatalf("notify should fire once per process, got %d", len(h.events))
	}
	// PID reuse by a different exe is a new process.
	h.fake.Terminate(10)
	h.e.Tick()
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, Exe: "game.exe"}, Created: t0})
	h.e.Tick()
	if len(h.events) != 2 || h.events[1].Exe != "game.exe" {
		t.Fatalf("reused PID should be examined: %+v", h.events)
	}
}

func TestMinimizeKeepsMinimized(t *testing.T) {
	h := newHarness(model.ActionMinimize)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, Exe: "steam.exe"}, Windows: 2})
	h.e.Tick()
	h.fake.Restore(10, 1) // user brings it back
	h.e.Tick()
	if len(h.fake.Minimized) != 2 {
		t.Fatalf("expected re-minimize, got %v", h.fake.Minimized)
	}
	if len(h.events) != 1 {
		t.Fatalf("one event per process, got %d", len(h.events))
	}
}

func TestAccessDeniedFallsBackToMinimize(t *testing.T) {
	h := newHarness(model.ActionTerminate)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, Exe: "game.exe"}, Windows: 1, Protected: true})
	h.e.Tick()
	if len(h.events) != 1 || h.events[0].OK {
		t.Fatalf("failed terminate must be reported as not OK: %+v", h.events)
	}
	if len(h.fake.Minimized) != 1 {
		t.Fatal("should fall back to minimize")
	}
}

func TestIdleWhenNothingBlocked(t *testing.T) {
	h := newHarness(model.ActionTerminate)
	h.in.Now = time.Date(2026, 10, 6, 9, 59, 30, 0, time.UTC) // 30 s before the window
	wait := h.e.Tick()
	if h.fake.Snapshots != 0 {
		t.Fatal("must not scan when no policy is active")
	}
	if wait != 30*time.Second {
		t.Fatalf("should sleep until the window starts, got %v", wait)
	}
	h.in.Now = time.Date(2026, 10, 6, 3, 0, 0, 0, time.UTC)
	if wait := h.e.Tick(); wait != MaxIdleWait {
		t.Fatalf("wait capped at %v, got %v", MaxIdleWait, wait)
	}
}

func TestPolicyChangeReexamines(t *testing.T) {
	h := newHarness(model.ActionNotify)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, Exe: "steam.exe"}})
	h.e.Tick()
	h.in.Schedules[0].Action = model.ActionTerminate
	h.e.Tick()
	if h.fake.Alive(10) {
		t.Fatal("process seen under the old policy must be re-examined after a change")
	}
}

// SetInterval is called from Settings (the UI goroutine) while Run polls on
// its own goroutine; run with -race.
func TestSetIntervalWhileRunning(t *testing.T) {
	fake := platform.NewFake()
	in := policy.Input{Now: t0, Lists: map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{{Value: "steam.exe"}}}},
		Manual: &policy.ManualInput{ListID: 1, Action: model.ActionTerminate, Until: t0.Add(time.Hour)}}
	pol := policy.Resolve(in)
	e := New(Options{Controller: fake, Resolve: func(time.Time) policy.Policy { return pol }, Now: func() time.Time { return t0 },
		Interval: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	for i := 0; i < 50; i++ {
		e.SetInterval(time.Duration(1+i%3) * time.Millisecond)
		e.Wake()
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
}

// Programs in the Windows folder are never acted on, whatever rule matches
// them; a protected name only protects the real program, not a game
// renamed to it.
func TestProtectionByPath(t *testing.T) {
	// Name rules only: paths are not otherwise needed.
	for _, folder := range []bool{false, true} {
		h := newHarness(model.ActionTerminate)
		l := h.in.Lists[1]
		l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleGlob, Value: "*host*.exe"}) // meant for battlenethost.exe
		if folder {
			l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleGlob, Value: `D:\Games\*`})
		}
		h.in.Lists[1] = l
		for _, p := range []platform.FakeProc{
			{Proc: platform.Proc{PID: 60, Exe: "dllhost.exe"}, Path: `C:\Windows\System32\dllhost.exe`},
			{Proc: platform.Proc{PID: 61, Exe: "textinputhost.exe"}, Path: `C:\Windows\SystemApps\MicrosoftWindows.Client.CBS_cw5n1h2txyewy\TextInputHost.exe`},
			{Proc: platform.Proc{PID: 62, Exe: "svchost.exe"}, Path: `C:\Windows\System32\svchost.exe`},
			{Proc: platform.Proc{PID: 63, Exe: "csrss.exe"}}, // path unreadable: the name decides
			{Proc: platform.Proc{PID: 70, Exe: "battlenethost.exe"}, Path: `C:\Program Files\Battle.net\battlenethost.exe`},
			{Proc: platform.Proc{PID: 71, Exe: "svchost.exe"}, Path: `D:\Games\svchost.exe`}, // a renamed game
			{Proc: platform.Proc{PID: 72, Exe: "nogame.exe"}, Path: `D:\Games\nogame.exe`},
		} {
			h.fake.Add(p)
		}
		h.e.Tick()
		for _, pid := range []uint32{60, 61, 62, 63} {
			if !h.fake.Alive(pid) {
				t.Errorf("folder rule %v: system process %d must survive", folder, pid)
			}
		}
		blocked := []uint32{70}
		if folder {
			blocked = append(blocked, 71, 72)
		}
		for _, pid := range blocked {
			if h.fake.Alive(pid) {
				t.Errorf("folder rule %v: pid %d should be blocked", folder, pid)
			}
		}
	}
}

// A game renamed to get past a rule for its name is still closed: its file
// details keep the name. A Windows program whose details say the same is
// left alone.
func TestRenamedGameIsBlocked(t *testing.T) {
	h := newHarness(model.ActionTerminate)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 80, Exe: "renamed.exe", Original: "game.exe"}, Path: `D:\Games\renamed.exe`})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 81, Exe: "x.exe", Original: "game.exe"}, Path: `C:\Windows\System32\x.exe`})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 82, Exe: "notes.exe", Original: "notes.exe"}, Path: `D:\Apps\notes.exe`})
	h.e.Tick()
	if h.fake.Alive(80) {
		t.Error("the renamed game should be closed")
	}
	if !h.fake.Alive(81) || !h.fake.Alive(82) {
		t.Error("a Windows program and an unlisted one must survive")
	}
	if len(h.events) != 1 || h.events[0].Exe != "renamed.exe" {
		t.Errorf("events %+v", h.events)
	}
}

// A blocked game killed and started again before the next poll can get the
// same PID back; it must be blocked again.
func TestRelaunchUnderReusedPIDIsBlocked(t *testing.T) {
	h := newHarness(model.ActionTerminate)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 40, Exe: "steam.exe"}, Created: t0})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 41, PPID: 40, Exe: "game.exe"}, Created: t0.Add(time.Second)})
	h.e.Tick()
	if h.fake.Alive(40) || h.fake.Alive(41) {
		t.Fatal("setup: should be killed")
	}
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 40, Exe: "steam.exe"}, Created: t0.Add(5 * time.Second)})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 41, Exe: "game.exe"}, Created: t0.Add(6 * time.Second)})
	h.in.Now = h.in.Now.Add(time.Second)
	h.e.Tick()
	if h.fake.Alive(40) || h.fake.Alive(41) {
		t.Fatal("relaunched games under reused PIDs must be blocked again")
	}
}

// flakyPaths fails ImagePath the first n times, as Windows can right when
// a process starts.
type flakyPaths struct {
	*platform.Fake
	n int
}

func (f *flakyPaths) ImagePath(pid uint32) (string, error) {
	if f.n > 0 {
		f.n--
		return "", platform.ErrAccessDenied
	}
	return f.Fake.ImagePath(pid)
}

func TestFailedPathLookupIsRetried(t *testing.T) {
	h := newHarness(model.ActionTerminate)
	l := h.in.Lists[1]
	l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleGlob, Value: `D:\Games\*`})
	h.in.Lists[1] = l
	ctl := &flakyPaths{Fake: h.fake, n: 1}
	h.e.ctl = ctl
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 50, Exe: "witcher3.exe"}, Path: `D:\Games\witcher3.exe`})
	h.e.Tick()
	if !h.fake.Alive(50) || ctl.n != 0 {
		t.Fatal("setup: the first lookup should fail")
	}
	h.e.Tick()
	if h.fake.Alive(50) {
		t.Fatal("the path should be read again on the next poll")
	}
}

// A child is protected by where its program is, as a matched process is:
// Windows' own program started by a game stays, whatever its name; a
// game's helper named like a Windows program, in the game's folder, goes.
func TestTreeChildrenProtectedByPath(t *testing.T) {
	defer platform.SetWindowsFolder(`C:\Windows`)()
	h := newHarness(model.ActionTerminate)
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 10, PPID: 1, Exe: "steam.exe"}, Path: `D:\Games\Steam\steam.exe`, Created: t0.Add(-time.Hour)})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 11, PPID: 10, Exe: "cmd.exe"}, Path: `C:\Windows\System32\cmd.exe`, Created: t0.Add(-50 * time.Minute)})
	h.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 12, PPID: 10, Exe: "svchost.exe"}, Path: `D:\Games\Steam\svchost.exe`, Created: t0.Add(-50 * time.Minute)})
	h.e.Tick()
	if h.fake.Alive(10) || h.fake.Alive(12) {
		t.Fatal("the game and its helper named like a Windows program should be closed")
	}
	if !h.fake.Alive(11) {
		t.Fatal("Windows' own program, started by the game, must stay")
	}
}
