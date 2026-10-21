package system

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The watchdog restarts the app if it is killed (e.g. from Task Manager)
// instead of quit from its own menu. It is friction, not security: an
// administrator can always stop both processes.
//
// Process layout:
//
//	NoGame.exe (main) ──spawns──▶ NoGame.exe --spawn-watchdog <pid>  (exits at once)
//	                                   └──spawns──▶ NoGame.exe --watchdog <pid>
//
// The middle process exits immediately so the watchdog has no living
// parent and "End process tree" on the main app does not take it down.
// The main app re-spawns the watchdog if it dies; the watchdog relaunches
// the main app if it dies without writing the clean-exit marker.

// Flags understood by main.
const (
	FlagWatchdog      = "--watchdog"
	FlagSpawnWatchdog = "--spawn-watchdog"
	FlagMinimized     = "--minimized"
)

const (
	cleanExitFile = "clean-exit"
	restartsFile  = "watchdog-restarts.json"
	maxRestarts   = 3
	restartWindow = 2 * time.Minute
)

// The clean-exit marker names the process that quit ("clean-exit-1234").
// A single marker was removed by the next instance as it started, so after
// quitting and starting again within the watchdog's half second, the old
// watchdog found no marker and relaunched the app (showing its window).

// MarkCleanExit records that this process is quitting on purpose.
func MarkCleanExit() { markCleanExit(os.Getpid()) }

// MarkCleanExitAll records that whatever instance is running is about to
// be stopped on purpose (by the installer, from another process).
func MarkCleanExitAll() { markCleanExit(0) }

func cleanExitPath(dir string, pid int) string {
	if pid == 0 {
		return filepath.Join(dir, cleanExitFile)
	}
	return filepath.Join(dir, cleanExitFile+"-"+strconv.Itoa(pid))
}

func markCleanExit(pid int) {
	if dir, err := DataDir(); err == nil {
		os.WriteFile(cleanExitPath(dir, pid), []byte(time.Now().Format(time.RFC3339)), 0o644)
	}
}

// ClearCleanExit is called at startup. It leaves recent markers of other
// processes for their watchdogs, and removes old ones.
func ClearCleanExit() { clearCleanExit(os.Getpid(), time.Now()) }

func clearCleanExit(self int, now time.Time) {
	dir, err := DataDir()
	if err != nil {
		return
	}
	os.Remove(cleanExitPath(dir, 0))
	os.Remove(cleanExitPath(dir, self))
	old, _ := filepath.Glob(filepath.Join(dir, cleanExitFile+"-*"))
	for _, f := range old {
		if fi, err := os.Stat(f); err == nil && now.Sub(fi.ModTime()) > time.Minute {
			os.Remove(f)
		}
	}
}

func cleanExitMarked(pid int) bool {
	dir, err := DataDir()
	if err != nil {
		return true
	}
	for _, p := range []int{pid, 0} {
		if _, err := os.Stat(cleanExitPath(dir, p)); err == nil {
			return true
		}
	}
	return false
}

// RunWatchdog is the body of `--watchdog <pid>`: wait for the main app to
// exit and relaunch it unless it quit cleanly or keeps crashing.
func RunWatchdog(pid int) {
	WaitPID(pid)
	time.Sleep(500 * time.Millisecond) // let the marker be written
	if cleanExitMarked(pid) {
		if dir, err := DataDir(); err == nil {
			os.Remove(cleanExitPath(dir, pid))
		}
		return
	}
	if !allowRestart(time.Now()) {
		slog.Warn("watchdog: too many restarts, giving up")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, FlagMinimized)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		slog.Error("watchdog: relaunch failed", "err", err)
		return
	}
	slog.Info("watchdog: relaunched app", "pid", cmd.Process.Pid)
	cmd.Process.Release()
}

// allowRestart rate-limits relaunches so a crash on startup cannot loop forever.
func allowRestart(now time.Time) bool {
	dir, err := DataDir()
	if err != nil {
		return false
	}
	path := filepath.Join(dir, restartsFile)
	var times []time.Time
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &times)
	}
	// Only restarts in the window count. One "in the future" can't have
	// happened: written into the file by hand, it would count for ever and
	// stop every restart. A minute's leeway allows for the clock being set
	// back a little.
	recent := times[:0]
	for _, t := range times {
		if age := now.Sub(t); age < restartWindow && age > -time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= maxRestarts {
		return false
	}
	recent = append(recent, now)
	b, _ := json.Marshal(recent)
	os.WriteFile(path, b, 0o644)
	return true
}

// RunSpawner is the body of `--spawn-watchdog <pid>`: start the watchdog,
// print its PID and exit so the watchdog is orphaned.
func RunSpawner(pid int) {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	cmd := exec.Command(exe, FlagWatchdog, strconv.Itoa(pid))
	hideWindow(cmd)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		os.Exit(1)
	}
	fmt.Println(cmd.Process.Pid)
	cmd.Process.Release()
}

// Guard keeps a watchdog running for the main app.
type Guard struct {
	mu       sync.Mutex
	stopping bool
	pid      int
	stop     chan struct{}

	spawn   func() (int, error) // starts a watchdog; tests replace it
	wait    func(pid int)       // waits for it to exit
	backoff time.Duration       // first pause before replacing a watchdog that died at once
}

// StartGuard spawns the watchdog and re-spawns it whenever it dies.
func StartGuard() *Guard {
	g := newGuard(spawnWatchdog, func(pid int) { WaitPID(pid) }, 2*time.Second)
	go g.loop()
	return g
}

func newGuard(spawn func() (int, error), wait func(int), backoff time.Duration) *Guard {
	return &Guard{stop: make(chan struct{}), spawn: spawn, wait: wait, backoff: backoff}
}

// Watchdogs that die sooner than shortLife after starting are replaced
// after a pause that doubles each time, up to maxBackoff.
const (
	shortLife  = time.Minute
	maxBackoff = 5 * time.Minute
)

func (g *Guard) loop() {
	defer logPanic("watchdog guard") // without its guard the app still blocks
	failures := 0
	var delay time.Duration
	for {
		pid, err := g.spawn()
		if err != nil {
			failures++
			slog.Error("spawn watchdog", "err", err)
			if failures > 5 {
				return
			}
			select {
			case <-g.stop:
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		failures = 0
		g.mu.Lock()
		g.pid = pid
		g.mu.Unlock()
		started := time.Now()
		done := make(chan struct{})
		go func() { g.wait(pid); close(done) }()
		select {
		case <-g.stop:
			return
		case <-done:
		}
		// A watchdog that dies at once (an antivirus, a broken install)
		// would otherwise be replaced in a tight loop.
		if time.Since(started) < shortLife {
			delay = min(max(2*delay, g.backoff), maxBackoff)
		} else {
			delay = 0
		}
		slog.Warn("watchdog exited; restarting it", "pid", pid, "after", delay)
		select {
		case <-g.stop:
			return
		case <-time.After(delay):
		}
	}
}

// Stop stops supervising. The watchdog itself exits on its own once the
// main app exits with the clean-exit marker set.
func (g *Guard) Stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.stopping {
		g.stopping = true
		close(g.stop)
	}
}

func spawnWatchdog() (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(exe, FlagSpawnWatchdog, strconv.Itoa(os.Getpid()))
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	cmd.Wait()
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		return 0, fmt.Errorf("spawner returned %q", line)
	}
	return pid, nil
}
