//go:build !windows

package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// InstalledApps lists the applications the desktop's menus show (their
// .desktop files): No-Game is for Windows, this is for trying it here.
func InstalledApps() ([]InstalledApp, error) {
	dirs := []string{"/usr/share/applications", "/usr/local/share/applications"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local/share/applications"))
	}
	var found []InstalledApp
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.desktop"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			if name, exe, ok := parseDesktopEntry(string(b)); ok {
				found = append(found, InstalledApp{Name: name, Exe: strings.ToLower(exe)})
			}
		}
	}
	return collectApps(found, false), nil
}
