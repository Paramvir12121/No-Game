package system

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// configDir is the roaming AppData folder, asked of Windows: not from the
// APPDATA variable, which anyone can point at an empty folder to make
// No-Game look never used (the uninstall check would then let it go).
// Test binaries go by the variable: tests point it at a folder of their
// own, and must never reach the real data.
func configDir() (string, error) {
	if testing.Testing() {
		return os.UserConfigDir()
	}
	return windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
}

// cacheDir is the local AppData folder, asked of Windows (by test binaries,
// of the LOCALAPPDATA variable, as above).
func cacheDir() (string, error) {
	if testing.Testing() {
		return os.UserCacheDir()
	}
	return windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
}
