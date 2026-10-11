// Package system holds OS integration that is not about processes: start at
// login, single-instance locking and the restart watchdog.
package system

import (
	"os"
	"path/filepath"
)

// AppName is used for the registry value, mutex and data folder.
const AppName = "NoGame"

// DataDir is %APPDATA%\NoGame (or the OS equivalent).
func DataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, AppName), nil
}

// LogDir is %LOCALAPPDATA%\NoGame\logs on Windows, the cache dir elsewhere.
func LogDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, AppName, "logs"), nil
}
