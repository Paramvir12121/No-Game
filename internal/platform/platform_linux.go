//go:build linux

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Linux reads /proc. It exists so the engine can be developed and tested
// end to end on Linux; the product targets Windows. Window operations are
// not supported.
type Linux struct{}

// New returns the controller for this OS.
func New() Controller { return Linux{} }

func osFolders() folders { return folders{} }

// Snapshot reads /proc/<pid>/stat for every process.
func (Linux) Snapshot() ([]Proc, error) {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make([]Proc, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.ParseUint(e.Name(), 10, 32)
		if err != nil {
			continue
		}
		comm, ppid, _, err := readStat(uint32(pid))
		if err != nil {
			continue
		}
		out = append(out, Proc{PID: uint32(pid), PPID: ppid, Exe: strings.ToLower(comm)})
	}
	return out, nil
}

// readStat parses /proc/<pid>/stat: "pid (comm) state ppid ... starttime(22) ...".
func readStat(pid uint32) (comm string, ppid uint32, start uint64, err error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", 0, 0, err
	}
	s := string(b)
	l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if l < 0 || r < l {
		return "", 0, 0, fmt.Errorf("bad stat")
	}
	comm = s[l+1 : r]
	f := strings.Fields(s[r+1:])
	if len(f) < 20 {
		return "", 0, 0, fmt.Errorf("bad stat")
	}
	p, _ := strconv.ParseUint(f[1], 10, 32)
	start, _ = strconv.ParseUint(f[19], 10, 64)
	// comm is truncated to 15 chars; prefer the exe base name when readable.
	if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
		comm = filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
	}
	return comm, uint32(p), start, nil
}

// ImagePath reads /proc/<pid>/exe.
func (Linux) ImagePath(pid uint32) (string, error) {
	p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	return strings.TrimSuffix(p, " (deleted)"), err
}

// CreateTime uses the start time in clock ticks since boot.
func (Linux) CreateTime(pid uint32) (time.Time, error) {
	_, _, start, err := readStat(pid)
	if err != nil {
		return time.Time{}, err
	}
	up, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Time{}, err
	}
	secs, _ := strconv.ParseFloat(strings.Fields(string(up))[0], 64)
	boot := time.Now().Add(-time.Duration(secs * float64(time.Second)))
	const clkTck = 100 // USER_HZ on all mainstream Linux builds
	return boot.Add(time.Duration(start) * time.Second / clkTck).Truncate(time.Second), nil
}

// Terminate sends SIGKILL.
func (Linux) Terminate(pid uint32) error { return syscall.Kill(int(pid), syscall.SIGKILL) }

// Minimize is not supported.
func (Linux) Minimize(uint32) (int, error) { return 0, ErrUnsupported }

// ForegroundPID is not supported.
func (Linux) ForegroundPID() uint32 { return 0 }

// IdleTime is not supported.
func (Linux) IdleTime() time.Duration { return 0 }

// GamepadInput is not supported.
func (Linux) GamepadInput() bool { return false }

// FullScreen is not supported.
func (Linux) FullScreen() bool { return false }

func (Linux) OnBattery() bool { return false }

func (Linux) ReduceMotion() bool { return false }

// ScreenRoom isn't known on Linux.
func (Linux) ScreenRoom() (int, int, bool) { return 0, 0, false }

// Beep writes the terminal bell.
func (Linux) Beep() { os.Stdout.WriteString("\a") }
