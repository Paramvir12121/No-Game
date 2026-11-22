package focus

import (
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"nogame/internal/model"
)

// op is a write as the store saw it.
type op struct {
	kind string // start, finish, beat, entry or save
	id   int64
	st   State
	e    model.TimeEntry
}

// syncStore is a memStore safe for concurrent use that logs its writes.
// hold makes the next write of a kind wait until released; jitter makes
// every write take a little while, to shuffle goroutines.
type syncStore struct {
	mu     sync.Mutex
	m      *memStore
	ops    []op
	held   chan struct{} // told when a write is held
	kind   string        // the kind to hold next
	gate   chan struct{}
	jitter bool
}

func newSync() *syncStore { return &syncStore{m: newMem(), held: make(chan struct{}, 1)} }

func (s *syncStore) hold(kind string) (release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kind, s.gate = kind, make(chan struct{})
	return func() { close(s.gate) }
}

func (s *syncStore) wait(kind string) {
	s.mu.Lock()
	jitter := s.jitter
	var gate chan struct{}
	if s.kind == kind {
		s.kind, gate = "", s.gate
	}
	s.mu.Unlock()
	if gate != nil {
		s.held <- struct{}{}
		<-gate
	}
	if jitter {
		time.Sleep(time.Duration(rand.IntN(30)) * time.Microsecond)
	}
}

func (s *syncStore) StartFocusSession(f model.FocusSession) (model.FocusSession, error) {
	s.wait("start")
	s.mu.Lock()
	defer s.mu.Unlock()
	f, _ = s.m.StartFocusSession(f)
	s.ops = append(s.ops, op{kind: "start", id: f.ID})
	return f, nil
}
func (s *syncStore) FinishFocusSession(f model.FocusSession) error {
	s.wait("finish")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops = append(s.ops, op{kind: "finish", id: f.ID})
	return s.m.FinishFocusSession(f)
}
func (s *syncStore) HeartbeatFocusSession(id int64, at time.Time, task int64) error {
	s.wait("beat")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops = append(s.ops, op{kind: "beat", id: id})
	return s.m.HeartbeatFocusSession(id, at, task)
}
func (s *syncStore) StartTimeEntry(e model.TimeEntry) (model.TimeEntry, error) {
	s.wait("entry")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops = append(s.ops, op{kind: "entry", id: e.SourceID, e: e})
	return s.m.StartTimeEntry(e)
}
func (s *syncStore) SaveFocusState(st State) error {
	s.wait("save")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops = append(s.ops, op{kind: "save", id: st.SessionID, st: st})
	return s.m.SaveFocusState(st)
}

func (s *syncStore) RecordBreakReturn(r model.BreakReturn) error {
	s.wait("return")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops = append(s.ops, op{kind: "return"})
	return s.m.RecordBreakReturn(r)
}

func (s *syncStore) log() []op {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]op(nil), s.ops...)
}

// syncClock moves on by step each time it is read.
type syncClock struct {
	mu   sync.Mutex
	t    time.Time
	step time.Duration
}

func (c *syncClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(c.step)
	return c.t
}

func (c *syncClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newSyncTimer(c Config, step time.Duration) (*Timer, *syncStore, *syncClock) {
	s := newSync()
	cl := &syncClock{t: time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC), step: step}
	return New(c, s, cl.now, nil), s, cl
}

// within fails the test if fn takes longer than a second.
func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("%s blocked", what)
	}
}

func waitHeld(t *testing.T, s *syncStore) {
	t.Helper()
	select {
	case <-s.held:
	case <-time.After(5 * time.Second):
		t.Fatal("the write was never made")
	}
}

// waitQueued waits until n writes are queued.
func waitQueued(t *testing.T, tm *Timer, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		tm.mu.Lock()
		got := len(tm.queue)
		tm.mu.Unlock()
		if got == n {
			return
		}
	}
	t.Fatalf("%d writes never queued", n)
}

// Reading the state never waits on the database: the enforcer and the UI
// read it all the time.
func TestStateDoesNotWaitOnWrites(t *testing.T) {
	tm, s, _ := newSyncTimer(cfg, time.Second)
	tm.Start(1)
	release := s.hold("save")
	paused := make(chan struct{})
	go func() { tm.Pause(); close(paused) }()
	waitHeld(t, s)

	var st State
	within(t, "State", func() { st = tm.State() })
	if !st.Paused || st.SessionID != 1 {
		t.Fatalf("state %+v", st)
	}
	within(t, "SetConfig", func() { tm.SetConfig(cfg) })
	select {
	case <-paused:
		t.Fatal("Pause returned before its writes were made")
	default:
	}
	release()
	<-paused
	if s.m.saved != tm.State() {
		t.Fatalf("saved %+v, state %+v", s.m.saved, tm.State())
	}
}

// The ID of a session row written by another caller's flush reaches the
// writes queued after it and the state.
func TestSessionIDReachesLaterWrites(t *testing.T) {
	tm, s, cl := newSyncTimer(cfg, 0)
	s.m.nextID = 40
	release := s.hold("start")
	var wg sync.WaitGroup
	wg.Go(func() { tm.Start(5) })
	waitHeld(t, s)
	within(t, "State", func() {
		if st := tm.State(); !st.Running() || st.SessionID != 0 {
			t.Errorf("before the row is written: %+v", st)
		}
	})
	cl.add(2 * time.Minute)
	wg.Go(tm.Tick) // a heartbeat
	waitQueued(t, tm, 1)
	cl.add(time.Minute)
	wg.Go(tm.Pause) // a time entry and the state
	waitQueued(t, tm, 3)
	release()
	wg.Wait()

	if st := tm.State(); st.SessionID != 41 || !st.Paused {
		t.Fatalf("state %+v", st)
	}
	tm.Resume()
	cl.add(time.Minute)
	tm.Stop("")
	var kinds []string
	for _, o := range s.log() {
		kinds = append(kinds, o.kind)
		switch {
		case o.kind == "save" && o.st.Active() && o.id != 41:
			t.Fatalf("saved %+v", o.st)
		case o.kind != "save" && o.id != 41:
			t.Fatalf("%s for session %d", o.kind, o.id)
		}
	}
	want := []string{"start", "save", "beat", "entry", "save", "beat", "save", "finish", "entry", "save"} // Resume beats
	if len(kinds) != len(want) {
		t.Fatalf("writes %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("writes %v, want %v", kinds, want)
		}
	}
	if es := s.m.entries; len(es) != 2 || es[0].Seconds != 180 || es[1].Seconds != 60 {
		t.Fatalf("entries %+v", es)
	}
}

// Under calls from many goroutines the writes keep the order of the changes
// that made them, and the state saved last is the one in memory.
func TestConcurrentWritesStayInOrder(t *testing.T) {
	c := Config{Focus: 2 * time.Minute, Short: time.Minute, Long: 90 * time.Second, LongEvery: 2, AutoStartBreaks: true, AutoStartFocus: true}
	tm, s, _ := newSyncTimer(c, 5*time.Second)
	s.jitter = true
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(g), 1))
			for range 300 {
				switch r.IntN(10) {
				case 0:
					tm.Start(int64(g))
				case 1:
					tm.Pause()
				case 2:
					tm.Resume()
				case 3:
					tm.Stop("")
				default:
					tm.Tick()
				}
				_ = tm.State()
			}
		})
	}
	wg.Wait()

	if got := tm.State(); s.m.saved != got {
		t.Fatalf("saved %+v\nstate %+v", s.m.saved, got)
	}
	started, finished := map[int64]bool{}, map[int64]bool{}
	var closing int64 // a phase's last stretch is written just after it is finished
	var last time.Time
	var n [5]int
	for i, o := range s.log() {
		switch o.kind {
		case "start":
			n[0]++
			started[o.id] = true
			continue
		case "save":
			n[4]++
			if !o.st.Active() {
				continue
			}
		case "return":
			continue // a wait after a break ended: of no session
		case "entry":
			n[3]++
			if o.e.Start.Before(last) {
				t.Fatalf("write %d: entry %+v starts before the last one ended", i, o.e)
			}
			last = o.e.End
		case "beat":
			n[2]++
		case "finish":
			n[1]++
		}
		if o.kind == "entry" && o.id == closing {
			continue
		}
		closing = 0
		if !started[o.id] || finished[o.id] {
			t.Fatalf("write %d: %s for session %d (started %v, finished %v)", i, o.kind, o.id, started[o.id], finished[o.id])
		}
		if o.kind == "finish" {
			finished[o.id], closing = true, o.id
		}
	}
	if n[0] < 10 || n[1] < 10 || n[2] == 0 || n[3] < 10 {
		t.Fatalf("too little happened to tell (start, finish, beat, entry, save): %v", n)
	}
}
