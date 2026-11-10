//go:build windows

package platform

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// InstalledApps lists the programs installed: the Start Menu's shortcuts
// (everyone's and this user's), then the programs Windows knows by name
// (App Paths in the registry).
func InstalledApps() ([]InstalledApp, error) {
	var found []InstalledApp
	for _, root := range []string{
		filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs`),
		filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`),
	} {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".lnk") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil || len(b) > 1<<20 {
				return nil
			}
			sc, err := parseShortcut(b)
			if err != nil {
				return nil
			}
			target := shortcutTarget(sc, filepath.Dir(path), os.Getenv)
			if target == "" {
				return nil
			}
			found = append(found, InstalledApp{Name: strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())),
				Exe: launchedExe(target, sc.Arguments), Path: target})
			return nil
		})
	}
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		found = append(found, appPaths(root)...)
	}
	return collectApps(found, true), nil
}

// appPaths lists the programs under root's App Paths key.
func appPaths(root registry.Key) []InstalledApp {
	k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`, registry.READ)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var out []InstalledApp
	for _, n := range names {
		exe := strings.ToLower(n)
		if !strings.HasSuffix(exe, ".exe") {
			continue
		}
		path := ""
		if sk, err := registry.OpenKey(k, n, registry.QUERY_VALUE); err == nil {
			if v, _, err := sk.GetStringValue(""); err == nil {
				path = strings.Trim(expandPercent(v, os.Getenv), `"`)
			}
			sk.Close()
		}
		out = append(out, InstalledApp{Name: appNameFromExe(exe), Exe: exe, Path: path})
	}
	return out
}
