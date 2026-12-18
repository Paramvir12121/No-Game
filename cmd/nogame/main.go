// Command nogame is the No-Game desktop app: app blocking, Pomodoro timer,
// tasks, scheduled focus blocks, time tracking and stats.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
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
	restartAfter := 0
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
		case system.FlagRestartAfter:
			if i+2 < len(os.Args) {
				restartAfter, _ = strconv.Atoi(os.Args[i+2])
			}
		case "--version":
			fmt.Println(version)
			return
		case "--uninstall-check":
			os.Exit(uninstallCheck())
		case "--check-shared":
			os.Exit(checkShared())
		}
	}
	defer recoverStartup()
	if err := run(minimized, restartAfter); err != nil {
		fatal(err)
	}
}

// recoverStartup, deferred in main, shows a panic before the window shows
// in the message box: it would otherwise just end the app silently. Once
// the app runs, it lets a crash go to the log as before (and the watchdog
// restarts the app).
func recoverStartup() {
	if started.Load() {
		return
	}
	if r := recover(); r != nil {
		slog.Error("panic while starting", "panic", r, "stack", string(debug.Stack()))
		fatal(fmt.Errorf("something unexpected went wrong (%v)", r))
	}
}

// started is set once the app has started, just before the window shows.
var started atomic.Bool

// showError shows a message box; tests replace it.
var showError = system.ShowError

// askYesNo asks a question in a message box; tests replace it.
var askYesNo = system.AskYesNo

// openStore opens the database. One that can't be read at all (damaged,
// or written over) is set aside, if the user says so, and No-Game starts
// with empty data: the file is kept, to be recovered or replaced.
func openStore(dbPath string) (*store.Store, error) {
	st, err := store.Open(dbPath)
	if err == nil {
		return st, nil
	}
	dir := filepath.Dir(dbPath)
	manual := fmt.Errorf("couldn't open the database %s (%w). To start with empty data, move nogame.db "+
		"(and nogame.db-wal and nogame.db-shm, if there) out of %s; then restore a backup, if you have one, "+
		"in Settings → Data", dbPath, err, dir)
	if !store.Unreadable(err) {
		return nil, manual
	}
	slog.Error("the database can't be read", "path", dbPath, "err", err)
	if !askYesNo("No-Game's data can't be read",
		"No-Game's database, "+dbPath+", isn't a database it can read: it is damaged, or something was written over it.\n\n"+
			"Start with empty data? The file is kept in "+dir+", renamed nogame.db.damaged-…, so it can still be "+
			"recovered. You can then restore a backup, if you have one, in Settings → Data.\n\n"+
			"No closes No-Game and leaves everything as it is.") {
		return nil, manual
	}
	aside, aerr := store.SetAside(dbPath, time.Now())
	if aerr != nil {
		return nil, fmt.Errorf("couldn't set the damaged database aside (%w). Move nogame.db out of %s yourself", aerr, dir)
	}
	slog.Warn("the damaged database was set aside; starting with empty data", "kept as", aside)
	st, err = store.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("couldn't make a new database %s (%w)", dbPath, err)
	}
	return st, nil
}

// exit is os.Exit; tests replace it.
var exit = os.Exit

// fatal says why the app couldn't start and exits. The app is built
// without a console: logging alone would leave it simply not appearing.
func fatal(err error) {
	slog.Error("fatal", "err", err)
	showError("No-Game couldn't start", startupMessage(err, logPath))
	exit(1)
}

// startupMessage is the text of the message box for err.
func startupMessage(err error, log string) string {
	msg := err.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	if log == "" {
		return msg + "\n\nNo log file could be written."
	}
	return msg + "\n\nThe log file may say more:\n" + log
}

func run(minimized bool, restartAfter int) error {
	setupLogging("nogame.log")
	slog.Info("starting", "version", version, "os", runtime.GOOS)
	if restartAfter > 0 {
		// Restarted by the instance before (to finish restoring a
		// backup): it holds the single-instance lock until it exits.
		if !system.WaitForExit(restartAfter, time.Minute) {
			slog.Warn("restart: the previous instance is still running", "pid", restartAfter)
		}
	}

	inst, ok, err := system.Acquire()
	if err != nil {
		return fmt.Errorf("couldn't check whether No-Game is already running (%w)", err)
	}
	if !ok {
		// Started quietly (by Voxel Study, to block while it focuses): No-Game is running already, so leave it be.
		if minimized {
			slog.Info("already running; started minimized, so its window stays as it is")
			return nil
		}
		slog.Info("already running; asking it to show its window")
		if err := system.SignalShow(); err != nil {
			return fmt.Errorf("No-Game is already running, but its window couldn't be shown (%w). "+
				"Open it from its tray icon, or end it in Task Manager and start it again", err)
		}
		return nil
	}
	defer inst.Release()
	system.ClearCleanExit()

	dbPath, err := store.DefaultPath()
	if err != nil {
		return fmt.Errorf("couldn't find the folder for No-Game's data (%w)", err)
	}
	if err := checkWritable(filepath.Dir(dbPath)); err != nil {
		return err
	}
	// A backup chosen in Settings → Data is swapped in before the
	// database opens.
	// On the clock as the app counts it: a staged restore was stamped with
	// it, and a strict block is judged by it.
	restored, err := app.FinishRestore(filepath.Dir(dbPath), app.GuardedNow(dbPath))
	var skipped *app.RestoreSkipped
	switch {
	case errors.As(err, &skipped):
		showError("No-Game didn't restore the backup", startupMessage(err, logPath)) // and starts as it was
	case err != nil:
		return err
	case restored:
		slog.Info("backup restored")
	}
	st, err := openStore(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	a := fyneapp.NewWithID("io.github.paramvir12121.nogame")
	svc, err := app.New(app.Options{Store: st, Controller: platform.New(), Notifier: ui.Notifier{App: a},
		SystemProxy: webblock.NewSystemProxy(),
		OpenURL: func(s string) error {
			u, err := url.Parse(s)
			if err != nil {
				return err
			}
			fyne.Do(func() {
				if err := a.OpenURL(u); err != nil {
					slog.Warn("open url", "err", err)
				}
			})
			return nil
		},
		PageFonts: map[string][]byte{
			assets.SansRegular.Name(): assets.SansRegular.Content(), assets.SansSemiBold.Name(): assets.SansSemiBold.Content(),
			assets.MonoBold.Name(): assets.MonoBold.Content(), assets.MonoSemiBold.Name(): assets.MonoSemiBold.Content(),
		}})
	if err != nil {
		return fmt.Errorf("couldn't load your data (%w)", err)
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
	if runtime.GOOS == "windows" {
		u.SetRelaunch(system.Relaunch) // elsewhere restarting asks to start the app again
	}
	inst.OnShowRequest(func() { fyne.Do(u.Show) })
	u.CheckUpdatesQuietly()
	started.Store(true)
	u.Run(minimized)
	slog.Info("exiting")
	return nil
}

// checkWritable makes sure the data folder exists and can be written to:
// the database would fail later with a less helpful message.
func checkWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("couldn't create the data folder %s (%w)", dir, err)
	}
	f, err := os.CreateTemp(dir, "write-check-*")
	if err != nil {
		return fmt.Errorf("the data folder %s can't be written to (%w)", dir, err)
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}

// Exit codes of --uninstall-check.
const (
	checkAllowed    = 0
	checkStrict     = 1 // a strict block is active
	checkUnreadable = 3 // the database couldn't be read (2 is a crash)
)

// uninstallCheck is run by the installer/uninstaller before it stops the
// app. It refuses (exit 1) while a strict block is active; otherwise it
// marks a clean exit so the watchdog does not relaunch the app (exit 0).
// When the database can't be read it refuses too (exit 3): it can't tell
// whether a strict block is on, and breaking the database on purpose
// mustn't be a way round one.
func uninstallCheck() int {
	setupLogging("nogame.log")
	refuse := func(err error) int {
		slog.Error("uninstall refused: can't read the database", "err", err)
		fmt.Fprintln(os.Stderr, "No-Game can't read its database to check for a strict block:", err)
		return checkUnreadable
	}
	path, err := store.DefaultPath()
	if err != nil {
		return refuse(err)
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return checkAllowed // never run: nothing to protect
	} else if err != nil {
		return refuse(err)
	}
	st, err := store.Open(path)
	if err != nil {
		return refuse(err)
	}
	defer st.Close()
	// The clock as the app counts it: setting Windows' clock past a strict
	// block doesn't end it for the app, nor for this check.
	strict, err := app.StrictActive(st, app.GuardedNow(path))
	if err != nil {
		return refuse(err)
	}
	if strict {
		slog.Info("uninstall refused: strict block active")
		return checkStrict
	}
	system.MarkCleanExitAll() // the running instance, not this process, is about to be stopped
	return checkAllowed
}

// checkShared tries the shared database's migrations on a copy of the
// database, and says whether every row came through unchanged
// (store.CheckShared). The database itself is only read.
func checkShared() int {
	setupLogging("nogame.log")
	path, err := store.DefaultPath()
	if err == nil {
		var report string
		report, err = store.CheckShared(path, os.TempDir())
		if err == nil {
			slog.Info("check-shared passed", "report", report)
			system.ShowInfo("No-Game: the check passed",
				"Every table came through the change unchanged, on a copy of your data. Your database was only read.\n\n"+report)
			return 0
		}
		slog.Error("check-shared failed", "err", err, "report", report)
		err = fmt.Errorf("%w\n\n%s", err, report)
	}
	showError("No-Game: the check found a problem", "Your database was only read, not changed.\n\n"+err.Error())
	return 1
}

// logPath is the log file setupLogging opened, "" if none.
var logPath string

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
	logPath = path
	if fi, err := os.Stat(path); err == nil && fi.Size() > 5<<20 {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		logPath = ""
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
