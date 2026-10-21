package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"nogame/internal/system"
)

// TestMain points the data and log folders at a folder of the tests' own,
// so that nothing here ever reads or cleans up the real data (a service
// made without a data folder uses the default one).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nogame-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, v := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		os.Setenv(v, dir)
	}
	if data, err := system.DataDir(); err != nil || !inside(dir, data) {
		fmt.Fprintf(os.Stderr, "the tests' data folder would be %s, outside %s: stopped (%v)\n", data, dir, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}
