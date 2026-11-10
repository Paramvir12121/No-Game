package platform

import (
	"bufio"
	"cmp"
	"slices"
	"strings"
)

// InstalledApp is a program installed on the computer, as its Start Menu
// shortcut (or the system's list of programs) names it.
type InstalledApp struct {
	Name string // "Steam"
	Exe  string // the lower-case file name blocking matches: "steam.exe"
	Path string // the program's full path, if known
}

// AppLister lists the installed programs. A Controller that is one (Fake)
// is asked instead of the system (InstalledApps).
type AppLister interface {
	InstalledApps() ([]InstalledApp, error)
}

// junkNames mark shortcuts that aren't the program itself: uninstallers,
// help, read-me files, web links.
var junkNames = []string{"uninstall", "uninst", "unins0", "readme", "read me", "help", "documentation", "manual",
	"release notes", "website", "license", "licence", "support", "changelog", "what's new", "repair", "setup"}

// isJunk reports whether a shortcut named name, starting exe, is one to
// leave out.
func isJunk(name, exe string) bool {
	n := strings.ToLower(name + " " + exe)
	for _, j := range junkNames {
		if strings.Contains(n, j) {
			return true
		}
	}
	return false
}

// collectApps makes the list of apps from what was found: by program, the
// first name found kept (Start Menu shortcuts come first, before the
// system's list); programs that can't be blocked (Windows' own, this app)
// and what isn't a program left out; sorted by name. On Windows a program
// is name.exe; elsewhere a name with no extension.
func collectApps(found []InstalledApp, windows bool) []InstalledApp {
	seen := map[string]bool{}
	var out []InstalledApp
	for _, a := range found {
		if a.Exe == "" && a.Path != "" {
			a.Exe = ExeBase(a.Path)
		}
		a.Name = strings.TrimSpace(a.Name)
		program := strings.HasSuffix(a.Exe, ".exe") // not a .bat, .msc, a folder, a document…
		if !windows {
			program = a.Exe != "" && !strings.Contains(a.Exe, ".")
		}
		if a.Name == "" || !program || seen[a.Exe] || IsProtected(a.Exe) || isJunk(a.Name, a.Exe) {
			continue
		}
		seen[a.Exe] = true
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b InstalledApp) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Exe, b.Exe))
	})
	return out
}

// launchedExe is the program a shortcut to target with args starts, as
// blocking names it: the target's file, but for an app installed with
// Squirrel (Discord, Slack…), whose shortcut runs Update.exe --processStart
// Discord.exe, the program named there.
func launchedExe(target, args string) string {
	exe := ExeBase(target)
	if exe != "update.exe" {
		return exe
	}
	f := strings.Fields(args)
	for i, a := range f {
		if strings.EqualFold(a, "--processStart") && i+1 < len(f) {
			if p := strings.ToLower(strings.Trim(f[i+1], `"`)); strings.HasSuffix(p, ".exe") {
				return p
			}
		}
	}
	return exe
}

// appNameFromExe is a name for a program known only by its file:
// "spotify.exe" → "Spotify".
func appNameFromExe(exe string) string {
	n := strings.TrimSuffix(exe, ".exe")
	if n == "" {
		return ""
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

// parseDesktopEntry reads a freedesktop .desktop file (Linux): the app's
// name and the program its Exec line starts; ok false for one hidden or
// not an application.
func parseDesktopEntry(content string) (name, exe string, ok bool) {
	in := false
	app := true
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
			continue
		}
		k, v, found := strings.Cut(line, "=")
		if !in || !found {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Name":
			name = strings.TrimSpace(v)
		case "Exec":
			if f := strings.Fields(v); len(f) > 0 {
				exe = strings.ToLower(f[0][strings.LastIndexByte(f[0], '/')+1:])
			}
		case "Type":
			app = strings.TrimSpace(v) == "Application"
		case "NoDisplay", "Hidden":
			if strings.TrimSpace(v) == "true" {
				app = false
			}
		}
	}
	return name, exe, app && name != "" && exe != ""
}
