package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"nogame/internal/store"
	"nogame/internal/system"
)

// A panic ends up in the log: the GUI build has no console for it.
func TestCrashOutputGoesToLog(t *testing.T) {
	if os.Getenv("NOGAME_CRASH_TEST") != "" {
		setupLogging("crash.log")
		go func() { panic("boom in a goroutine") }()
		select {}
	}
	dir := t.TempDir()
	homeIn(t, dir) // the child too: it inherits the variables
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashOutputGoesToLog$")
	cmd.Env = append(os.Environ(), "NOGAME_CRASH_TEST=1")
	cmd.Run() // it crashes
	logDir, err := system.LogDir()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(logDir, "crash.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "panic: boom in a goroutine") || !strings.Contains(string(b), "goroutine ") {
		t.Fatalf("log:\n%s", b)
	}
}

// fakeBox records message boxes and exits instead of showing and exiting.
type fakeBox struct {
	titles, texts []string
	code          int
}

func catchFatal(t *testing.T) *fakeBox {
	t.Helper()
	b := &fakeBox{code: -1}
	oldShow, oldExit := showError, exit
	showError = func(title, text string) { b.titles = append(b.titles, title); b.texts = append(b.texts, text) }
	exit = func(code int) { b.code = code }
	t.Cleanup(func() { showError, exit = oldShow, oldExit })
	return b
}

// homeIn points the data and log folders at dir. It stops the test if
// they still lead elsewhere: these tests write over the database.
func homeIn(t *testing.T, dir string) {
	t.Helper()
	for _, v := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(v, dir)
	}
	data, err := system.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	logs, err := system.LogDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{data, db, logs} {
		if rel, err := filepath.Rel(dir, p); err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("the test's data would be %s, outside its folder %s: stopped so as not to touch real data", p, dir)
		}
	}
}

func TestFatalShowsAMessageBox(t *testing.T) {
	b := catchFatal(t)
	logPath = filepath.Join("logs", "nogame.log")
	fatal(errors.New("couldn't open the database x.db (disk I/O error)"))
	if b.code != 1 || len(b.titles) != 1 || b.titles[0] != "No-Game couldn't start" {
		t.Fatalf("box: %+v", b)
	}
	if want := "Couldn't open the database x.db (disk I/O error).\n\nThe log file may say more:\n" + logPath; b.texts[0] != want {
		t.Fatalf("text:\n%s\nwant:\n%s", b.texts[0], want)
	}
	if !strings.Contains(startupMessage(errors.New("x"), ""), "No log file") {
		t.Fatal("without a log file it should say so")
	}
}

func TestPanicWhileStartingShowsAMessageBox(t *testing.T) {
	b := catchFatal(t)
	func() {
		defer recoverStartup()
		panic("boom")
	}()
	if b.code != 1 || len(b.texts) != 1 || !strings.Contains(b.texts[0], "boom") {
		t.Fatalf("box: %+v", b)
	}
	started.Store(true)
	defer started.Store(false)
	defer func() {
		if r := recover(); r != "later" {
			t.Fatalf("a panic once running should go on: %v", r)
		}
	}()
	defer recoverStartup()
	panic("later")
}

func TestDataFolderMustBeWritable(t *testing.T) {
	dir := t.TempDir()
	if err := checkWritable(filepath.Join(dir, "NoGame")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file")
	os.WriteFile(file, nil, 0o644)
	if err := checkWritable(filepath.Join(file, "NoGame")); err == nil || !strings.Contains(err.Error(), "data folder") {
		t.Fatalf("a data folder that can't be made: %v", err)
	}
}

// A restore that can't be finished stops the start with its reason, before
// the window would show. It runs in a child process: run's log file stays
// open, and Windows can't delete the test's folder with it open.
func TestRunReportsAFailedRestore(t *testing.T) {
	if os.Getenv("NOGAME_RUN_TEST") != "" {
		fmt.Println("RESULT:", run(false, 0))
		os.Exit(0)
	}
	dir := t.TempDir()
	homeIn(t, dir)
	data, err := system.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	// A swap cut short that can't be undone: the backup's database in
	// place can't go back to the restore folder, a file in the way.
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, "restore-swap.json"), []byte(`{"placed":["nogame.db"]}`), 0o644)
	os.WriteFile(filepath.Join(data, "nogame.db"), nil, 0o644)
	os.WriteFile(filepath.Join(data, "restore"), []byte("in the way"), 0o644)
	cmd := exec.Command(os.Args[0], "-test.run=^TestRunReportsAFailedRestore$")
	cmd.Env = append(os.Environ(), "NOGAME_RUN_TEST=1")
	out, _ := cmd.Output()
	if strings.Contains(string(out), "RESULT: <nil>") && runtime.GOOS == "windows" {
		t.Skip("No-Game is running on this PC: the test instance only asked it to show its window")
	}
	if !strings.Contains(string(out), "RESULT: restoring a backup was interrupted") {
		t.Fatalf("run: %s", out)
	}
}

// --uninstall-check lets the uninstaller go on when the app never ran, and
// refuses when the database is there but can't be read: it can't tell
// whether a strict block is on. It runs in a child process, as above.
func TestUninstallCheckFailsClosed(t *testing.T) {
	if os.Getenv("NOGAME_UNINSTALL_CHECK_TEST") != "" {
		os.Exit(uninstallCheck())
	}
	dir := t.TempDir()
	homeIn(t, dir)
	check := func() int {
		cmd := exec.Command(os.Args[0], "-test.run=^TestUninstallCheckFailsClosed$")
		cmd.Env = append(os.Environ(), "NOGAME_UNINSTALL_CHECK_TEST=1")
		err := cmd.Run()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0
	}
	if code := check(); code != checkAllowed {
		t.Fatalf("no database (never run): exit %d", code)
	}
	path, err := store.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if code := check(); code != checkAllowed {
		t.Fatalf("no strict block: exit %d", code)
	}
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		os.Remove(f)
	}
	if err := os.WriteFile(path, []byte("not a database: written over it on purpose"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := check(); code != checkUnreadable {
		t.Fatalf("unreadable database: exit %d, want %d", code, checkUnreadable)
	}
}

// A database written over can't be read: No-Game asks, and on Yes keeps
// the file aside and starts with empty data; on No it changes nothing.
func TestOpenStoreSetsADamagedDatabaseAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nogame.db")
	junk := []byte("not a database: written over it on purpose")
	os.WriteFile(path, junk, 0o644)
	asked := 0
	answer := false
	old := askYesNo
	askYesNo = func(title, text string) bool { asked++; return answer }
	t.Cleanup(func() { askYesNo = old })

	if _, err := openStore(path); err == nil || !strings.Contains(err.Error(), "To start with empty data") || asked != 1 {
		t.Fatalf("No: %v (asked %d)", err, asked)
	}
	if b, _ := os.ReadFile(path); string(b) != string(junk) {
		t.Fatal("No changes nothing")
	}
	answer = true
	st, err := openStore(path)
	if err != nil {
		t.Fatalf("Yes: %v", err)
	}
	st.Close()
	kept, _ := filepath.Glob(path + ".damaged-*")
	if len(kept) != 1 {
		t.Fatalf("kept: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != string(junk) {
		t.Fatal("the damaged file is kept as it was")
	}
	// A good database opens without asking.
	if st, err := openStore(path); err != nil || asked != 2 {
		t.Fatalf("good database: %v (asked %d)", err, asked)
	} else {
		st.Close()
	}
}
