package platform

import (
	"encoding/binary"
	"slices"
	"testing"
	"unicode/utf16"
)

// lnk builds a shortcut's bytes: the header with flags, an item list,
// LinkInfo, the string data given (in order NAME, RELATIVE_PATH,
// WORKING_DIR, ARGUMENTS, ICON_LOCATION; "" for none) and extra blocks.
func lnk(flags uint32, idList, info []byte, strs [5]string, extra ...[]byte) []byte {
	le := binary.LittleEndian
	b := make([]byte, 76)
	le.PutUint32(b, 0x4C)
	copy(b[4:], shortcutCLSID)
	for i, f := range []uint32{lnkHasName, lnkHasRelativePath, lnkHasWorkingDir, lnkHasArguments, lnkHasIconLocation} {
		if strs[i] != "" {
			flags |= f
		}
	}
	if idList != nil {
		flags |= lnkHasIDList
	}
	if info != nil {
		flags |= lnkHasLinkInfo
	}
	le.PutUint32(b[20:], flags)
	if idList != nil {
		b = le.AppendUint16(b, uint16(len(idList)))
		b = append(b, idList...)
	}
	b = append(b, info...)
	for _, s := range strs {
		if s == "" {
			continue
		}
		if flags&lnkIsUnicode != 0 {
			u := utf16.Encode([]rune(s))
			b = le.AppendUint16(b, uint16(len(u)))
			for _, c := range u {
				b = le.AppendUint16(b, c)
			}
		} else {
			b = le.AppendUint16(b, uint16(len(s)))
			b = append(b, s...)
		}
	}
	for _, e := range extra {
		b = append(b, e...)
	}
	return le.AppendUint32(b, 0) // the terminal block
}

// linkInfo builds a LinkInfo with a local base path (and suffix), in ANSI,
// or in Unicode too.
func linkInfo(base, suffix string, unicode bool) []byte {
	le := binary.LittleEndian
	head := 0x1C
	if unicode {
		head = 0x24
	}
	b := make([]byte, head)
	le.PutUint32(b[4:], uint32(head))
	le.PutUint32(b[8:], 1) // VolumeIDAndLocalBasePath
	vol := len(b)
	le.PutUint32(b[0x0C:], uint32(vol))
	b = append(b, make([]byte, 0x10)...) // a VolumeID (unread)
	le.PutUint32(b[0x10:], uint32(len(b)))
	b = append(append(b, base...), 0)
	le.PutUint32(b[0x18:], uint32(len(b)))
	b = append(append(b, suffix...), 0)
	if unicode {
		w := func(s string) {
			for _, c := range utf16.Encode([]rune(s)) {
				b = le.AppendUint16(b, c)
			}
			b = le.AppendUint16(b, 0)
		}
		le.PutUint32(b[0x1C:], uint32(len(b)))
		w(base)
		le.PutUint32(b[0x20:], uint32(len(b)))
		w(suffix)
	}
	le.PutUint32(b, uint32(len(b)))
	return b
}

// envBlock builds an EnvironmentVariableDataBlock for target.
func envBlock(target string) []byte {
	le := binary.LittleEndian
	b := make([]byte, 8+260+520)
	le.PutUint32(b, uint32(len(b)))
	le.PutUint32(b[4:], lnkEnvBlock)
	copy(b[8:], target)
	for i, c := range utf16.Encode([]rune(target)) {
		le.PutUint16(b[8+260+2*i:], c)
	}
	return b
}

// A shortcut's program: from LinkInfo (ANSI, or Unicode where it has it,
// with the common path suffix), else from the environment-variable block,
// else from the relative path; nothing from one that names none. Cut short
// anywhere, it is refused, never read past its end.
func TestShortcutTarget(t *testing.T) {
	env := func(k string) string {
		return map[string]string{"ProgramFiles": `C:\Program Files`, "LOCALAPPDATA": `C:\Users\sam\AppData\Local`}[k]
	}
	dir := `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Steam`
	cases := []struct {
		name string
		b    []byte
		want string
	}{
		{"LinkInfo, ANSI", lnk(0, []byte{1, 2, 3, 4}, linkInfo(`C:\Program Files (x86)\Steam\steam.exe`, "", false),
			[5]string{"", "", `C:\Program Files (x86)\Steam`, "", ""}), `C:\Program Files (x86)\Steam\steam.exe`},
		{"LinkInfo, Unicode with a suffix", lnk(lnkIsUnicode, nil, linkInfo(`D:\Spiele\`, `Ünïcode\game.exe`, true),
			[5]string{"Spiel", "", "", "-fullscreen", ""}), `D:\Spiele\Ünïcode\game.exe`},
		{"environment block", lnk(lnkIsUnicode, []byte{9, 9}, nil, [5]string{"", "", "", `--processStart "Discord.exe"`, `%ProgramFiles%\App\app.exe,0`},
			envBlock(`%LOCALAPPDATA%\Discord\Update.exe`)), `C:\Users\sam\AppData\Local\Discord\Update.exe`},
		{"relative path", lnk(lnkIsUnicode, nil, nil, [5]string{"", `..\..\..\..\..\..\..\Games\Minecraft\launcher.exe`, "", "", ""}),
			`C:\Games\Minecraft\launcher.exe`},
		{"an item list only", lnk(0, []byte{20, 0, 31, 80}, nil, [5]string{}), ""},
	}
	for _, c := range cases {
		sc, err := parseShortcut(c.b)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := shortcutTarget(sc, dir, env); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if c.name == "environment block" && launchedExe(shortcutTarget(sc, dir, env), sc.Arguments) != "discord.exe" {
			t.Errorf("Squirrel: the program it starts, not Update.exe: %q", sc.Arguments)
		}
		for n := range len(c.b) - 4 { // the terminal block cut: still fine
			if n < 76 {
				if _, err := parseShortcut(c.b[:n]); err == nil {
					t.Errorf("%s: %d bytes read as a shortcut", c.name, n)
				}
				continue
			}
			parseShortcut(c.b[:n]) // must not panic
		}
	}
	if _, err := parseShortcut([]byte("[InternetShortcut]\r\nURL=steam://rungameid/570\r\n" + string(make([]byte, 80)))); err == nil {
		t.Fatal("a .url file is no shortcut")
	}
	if got := expandPercent(`%NOPE%\x\%ProgramFiles%\y.exe %`, env); got != `%NOPE%\x\C:\Program Files\y.exe %` {
		t.Fatalf("expand: %q", got)
	}
}

// The list: one app per program, the Start Menu's name first; not the
// uninstallers and read-me files, nor Windows' own programs or this app;
// on Windows only .exe files; sorted by name.
func TestCollectApps(t *testing.T) {
	found := []InstalledApp{
		{Name: "Steam", Path: `C:\Program Files (x86)\Steam\steam.exe`},
		{Name: "Uninstall Steam", Path: `C:\Program Files (x86)\Steam\uninstall.exe`},
		{Name: "Discord", Exe: "discord.exe", Path: `C:\Users\sam\AppData\Local\Discord\Update.exe`},
		{Name: "Command Prompt", Path: `C:\Windows\System32\cmd.exe`},
		{Name: "File Explorer", Path: `C:\Windows\explorer.exe`},
		{Name: "No-Game", Path: `C:\Program Files\No-Game\NoGame.exe`},
		{Name: "Game Manual", Path: `C:\Games\manual.pdf`},
		{Name: "Game folder", Path: `C:\Games\Big Game`},
		{Name: "Read Me", Path: `C:\Games\readme.exe`},
		{Name: "Steam", Exe: "steam.exe"}, // App Paths: already there
		{Name: "Spotify", Exe: "spotify.exe"},
		{Name: "  ", Exe: "blank.exe"},
	}
	var got []string
	for _, a := range collectApps(found, true) {
		got = append(got, a.Name+"="+a.Exe)
	}
	want := []string{"Command Prompt=cmd.exe", "Discord=discord.exe", "Spotify=spotify.exe", "Steam=steam.exe"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	// Elsewhere programs have no extension.
	other := collectApps([]InstalledApp{{Name: "Firefox", Exe: "firefox"}, {Name: "Doc", Exe: "notes.txt"}}, false)
	if len(other) != 1 || other[0].Exe != "firefox" {
		t.Fatalf("elsewhere: %v", other)
	}
	if appNameFromExe("spotify.exe") != "Spotify" {
		t.Fatal("name from the file")
	}
}

func TestParseDesktopEntry(t *testing.T) {
	name, exe, ok := parseDesktopEntry("[Desktop Entry]\nType=Application\nName=Firefox Web Browser\nExec=/usr/lib/firefox/firefox %u\n" +
		"[Desktop Action new-window]\nName=New Window\nExec=other\n")
	if !ok || name != "Firefox Web Browser" || exe != "firefox" {
		t.Fatalf("%q %q %v", name, exe, ok)
	}
	if _, _, ok := parseDesktopEntry("[Desktop Entry]\nType=Application\nName=Hidden\nExec=x\nNoDisplay=true\n"); ok {
		t.Fatal("hidden")
	}
	if _, _, ok := parseDesktopEntry("[Desktop Entry]\nType=Link\nName=Site\nURL=https://example.com\n"); ok {
		t.Fatal("not an application")
	}
}
