package platform

import (
	"errors"
	"slices"
	"sort"
	"sync"
	"time"
)

// FakeProc is a process in a Fake.
type FakeProc struct {
	Proc
	Path      string
	Created   time.Time
	Windows   int  // visible windows (for Minimize)
	Protected bool // Terminate fails with access denied
}

// Fake is an in-memory Controller for tests.
type Fake struct {
	mu         sync.Mutex
	procs      map[uint32]*FakeProc
	Killed     []uint32
	Minimized  []uint32
	Foreground uint32
	Idle       time.Duration
	Pad        bool       // what GamepadInput returns: a controller in use
	Full       bool       // what FullScreen returns
	Battery    bool       // what OnBattery returns
	Still      bool       // what ReduceMotion returns
	Screen     [2]int     // what ScreenRoom returns (0×0: unknown)
	FullChecks int        // FullScreen calls
	Tab        BrowserTab // what ForegroundTab returns
	Snapshots  int
	Apps       []InstalledApp // what InstalledApps returns
	// Hang, when set, makes Minimize wait for it to close, like a call into
	// a program that is "Not responding".
	Hang chan struct{}
	hung int
}

// Hung reports how many Minimize calls are waiting on Hang.
func (f *Fake) Hung() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hung
}

// ErrAccessDenied mimics ERROR_ACCESS_DENIED.
var ErrAccessDenied = errors.New("access denied")

// NewFake returns an empty fake.
func NewFake() *Fake { return &Fake{procs: map[uint32]*FakeProc{}} }

// Add adds or replaces a process.
func (f *Fake) Add(p FakeProc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p.Created.IsZero() {
		p.Created = time.Unix(int64(p.PID), 0)
	}
	f.procs[p.PID] = &p
}

// Alive reports whether pid is still running.
func (f *Fake) Alive(pid uint32) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.procs[pid]
	return ok
}

func (f *Fake) Snapshot() ([]Proc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Snapshots++
	out := make([]Proc, 0, len(f.procs))
	for _, p := range f.procs {
		out = append(out, p.Proc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out, nil
}

func (f *Fake) get(pid uint32) (*FakeProc, error) {
	p, ok := f.procs[pid]
	if !ok {
		return nil, errors.New("no such process")
	}
	return p, nil
}

func (f *Fake) ImagePath(pid uint32) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.get(pid)
	if err != nil {
		return "", err
	}
	return p.Path, nil
}

func (f *Fake) CreateTime(pid uint32) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.get(pid)
	if err != nil {
		return time.Time{}, err
	}
	return p.Created, nil
}

func (f *Fake) Terminate(pid uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.get(pid)
	if err != nil {
		return err
	}
	if p.Protected {
		return ErrAccessDenied
	}
	delete(f.procs, pid)
	f.Killed = append(f.Killed, pid)
	return nil
}

func (f *Fake) Minimize(pid uint32) (int, error) {
	f.mu.Lock()
	hang := f.Hang
	if hang != nil {
		f.hung++
	}
	f.mu.Unlock()
	if hang != nil {
		<-hang
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.get(pid)
	if err != nil {
		return 0, err
	}
	n := p.Windows
	p.Windows = 0
	if n > 0 {
		f.Minimized = append(f.Minimized, pid)
	}
	return n, nil
}

// Restore makes pid's windows visible again (the user un-minimized it).
func (f *Fake) Restore(pid uint32, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.procs[pid]; ok {
		p.Windows = n
	}
}

func (f *Fake) ForegroundPID() uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Foreground
}

func (f *Fake) IdleTime() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Idle
}

func (f *Fake) GamepadInput() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Pad
}

func (f *Fake) FullScreen() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.FullChecks++
	return f.Full
}

func (f *Fake) OnBattery() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Battery
}

func (f *Fake) ScreenRoom() (int, int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Screen[0], f.Screen[1], f.Screen[0] > 0 && f.Screen[1] > 0
}

func (f *Fake) ReduceMotion() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Still
}

// SetPower sets what OnBattery and ReduceMotion return.
func (f *Fake) SetPower(battery, still bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Battery, f.Still = battery, still
}

// SetActivity sets what GamepadInput and FullScreen return.
func (f *Fake) SetActivity(pad, full bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Pad, f.Full = pad, full
}

func (f *Fake) Beep() {}

// InstalledApps returns Apps.
func (f *Fake) InstalledApps() ([]InstalledApp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Apps), nil
}

// ForegroundTab returns Tab.
func (f *Fake) ForegroundTab(uint32, string) BrowserTab {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Tab
}

// SetTab sets what ForegroundTab returns.
func (f *Fake) SetTab(t BrowserTab) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Tab = t
}
