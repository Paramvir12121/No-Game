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

// MarkCleanExit records that the app is quitting on purpose.
func MarkCleanExit() {
	if dir, err := DataDir(); err == nil {
		os.WriteFile(filepath.Join(dir, cleanExitFile), []byte(time.Now().Format(time.RFC3339)), 0o644)
	}
}

// ClearCleanExit is called at startup.
func ClearCleanExit() {
	if dir, err := DataDir(); err == nil {
		os.Remove(filepath.Join(dir, cleanExitFile))
	}
}

func cleanExitMarked() bool {
	dir, err := DataDir()
	if err != nil {
		return true
	}
	_, err = os.Stat(filepath.Join(dir, cleanExitFile))
	return err == nil
}

// RunWatchdog is the body of `--watchdog <pid>`: wait for the main app to
// exit and relaunch it unless it quit cleanly or keeps crashing.
func RunWatchdog(pid int) {
	WaitPID(pid)
	time.Sleep(500 * time.Millisecond) // let the marker be written
	if cleanExitMarked() {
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
	recent := times[:0]
	for _, t := range times {
		if now.Sub(t) < restartWindow {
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
}

// StartGuard spawns the watchdog and re-spawns it whenever it dies.
func StartGuard() *Guard {
	g := &Guard{stop: make(chan struct{})}
	go g.loop()
	return g
}

func (g *Guard) loop() {
	failures := 0
	for {
		pid, err := spawnWatchdog()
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
		done := make(chan struct{})
		go func() { WaitPID(pid); close(done) }()
		select {
		case <-g.stop:
			return
		case <-done:
			slog.Warn("watchdog exited; restarting it", "pid", pid)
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
