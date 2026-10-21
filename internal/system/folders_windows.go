package system

import "golang.org/x/sys/windows"

// configDir is the roaming AppData folder, asked of Windows: not from the
// APPDATA variable, which anyone can point at an empty folder to make
// No-Game look never used (the uninstall check would then let it go).
func configDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
}

// cacheDir is the local AppData folder, asked of Windows.
func cacheDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
}
