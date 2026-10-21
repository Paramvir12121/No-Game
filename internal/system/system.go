// Package system holds OS integration that is not about processes: start at
// login, single-instance locking and the restart watchdog.
package system

import (
	"log/slog"
	"path/filepath"
	"runtime/debug"
)

// AppName is used for the registry value, mutex and data folder.
const AppName = "NoGame"

// DataDir is %APPDATA%\NoGame (or the OS equivalent).
func DataDir() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, AppName), nil
}

// ConfigDir is the user's configuration folder (%APPDATA% on Windows, asked
// of Windows itself, see configDir).
func ConfigDir() (string, error) { return configDir() }

// LogDir is %LOCALAPPDATA%\NoGame\logs on Windows, the cache dir elsewhere.
func LogDir() (string, error) {
	dir, err := cacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, AppName, "logs"), nil
}

// logPanic, deferred at the top of a helper goroutine, logs a panic there
// instead of letting it end the app, which keeps blocking without it.
func logPanic(what string) {
	if r := recover(); r != nil {
		slog.Error("panic in "+what, "panic", r, "stack", string(debug.Stack()))
	}
}
