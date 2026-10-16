// Command nogame is the No-Game desktop app: app blocking, Pomodoro timer,
// tasks, scheduled focus blocks, time tracking and stats.
package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/platform"
	"nogame/internal/store"
	"nogame/internal/system"
	"nogame/internal/ui"
	"nogame/internal/webblock"
)

// version is set at build time: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	minimized := false
	for i, a := range os.Args[1:] {
		switch a {
		case system.FlagWatchdog, system.FlagSpawnWatchdog:
			pid := 0
			if i+2 < len(os.Args) {
				pid, _ = strconv.Atoi(os.Args[i+2])
			}
			if pid <= 0 {
				os.Exit(2)
			}
			setupLogging("watchdog.log")
			if a == system.FlagWatchdog {
				system.RunWatchdog(pid)
			} else {
				system.RunSpawner(pid)
			}
			return
		case system.FlagMinimized:
			minimized = true
		case "--version":
			fmt.Println(version)
			return
		case "--uninstall-check":
			os.Exit(uninstallCheck())
		}
	}
	if err := run(minimized); err != nil {
		slog.Error("fatal", "err", err)
		fmt.Fprintln(os.Stderr, "No-Game:", err)
		os.Exit(1)
	}
}

func run(minimized bool) error {
	setupLogging("nogame.log")
	slog.Info("starting", "version", version, "os", runtime.GOOS)

	inst, ok, err := system.Acquire()
	if err != nil {
		return fmt.Errorf("single instance: %w", err)
	}
	if !ok {
		slog.Info("already running; asking it to show its window")
		return system.SignalShow()
	}
	defer inst.Release()
	system.ClearCleanExit()

	dbPath, err := store.DefaultPath()
	if err != nil {
		return err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open database %s: %w", dbPath, err)
	}
	defer st.Close()

	a := fyneapp.NewWithID("io.github.paramvir12121.nogame")
	svc, err := app.New(app.Options{Store: st, Controller: platform.New(), Notifier: ui.Notifier{App: a},
		SystemProxy: webblock.NewSystemProxy()})
	if err != nil {
		return err
	}
	settings := svc.Settings()
	if system.AutostartSupported() {
		if err := system.SetAutostart(settings.Autostart); err != nil {
			slog.Warn("autostart", "err", err)
		}
	}
	svc.Start()
	defer svc.Shutdown()

	var guard *system.Guard
	if settings.Watchdog && runtime.GOOS == "windows" {
		guard = system.StartGuard()
	}
	u := ui.New(a, svc, assets.Icon, version, func() {
		system.MarkCleanExit()
		if guard != nil {
			guard.Stop()
		}
	})
	inst.OnShowRequest(func() { fyne.Do(u.Show) })
	u.CheckUpdatesQuietly()
	u.Run(minimized)
	slog.Info("exiting")
	return nil
}

// uninstallCheck is run by the installer/uninstaller before it stops the
// app. It refuses (exit 1) while a strict block is active; otherwise it
// marks a clean exit so the watchdog does not relaunch the app (exit 0).
func uninstallCheck() int {
	setupLogging("nogame.log")
	path, err := store.DefaultPath()
	if err != nil {
		return 0
	}
	if _, err := os.Stat(path); err != nil {
		return 0 // never run: nothing to protect
	}
	st, err := store.Open(path)
	if err != nil {
		slog.Error("uninstall check", "err", err)
		return 0
	}
	defer st.Close()
	strict, err := app.StrictActive(st, time.Now())
	if err != nil {
		slog.Error("uninstall check", "err", err)
		return 0
	}
	if strict {
		slog.Info("uninstall refused: strict block active")
		return 1
	}
	system.MarkCleanExitAll() // the running instance, not this process, is about to be stopped
	return 0
}

// setupLogging writes to the log dir, rotating at 5 MB.
func setupLogging(name string) {
	dir, err := system.LogDir()
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, name)
	if fi, err := os.Stat(path); err == nil && fi.Size() > 5<<20 {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	// The app is built as a GUI program: it has no console, so a panic's
	// message and stack would go nowhere and a crash (which the watchdog
	// then hides by relaunching) would leave no trace. The runtime writes
	// them to the log as well.
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		fmt.Fprintln(f, "crash output:", err)
	}
	var w io.Writer = f
	if os.Getenv("NOGAME_DEBUG") != "" {
		w = io.MultiWriter(f, os.Stderr)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})))
}
