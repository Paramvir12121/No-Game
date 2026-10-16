package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashOutputGoesToLog$")
	cmd.Env = append(os.Environ(), "NOGAME_CRASH_TEST=1", "XDG_CACHE_HOME="+dir, "LOCALAPPDATA="+dir, "HOME="+dir)
	cmd.Run() // it crashes
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("HOME", dir)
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
