package platform

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
)

// Windows shortcuts (.lnk, the Shell Link format, [MS-SHLLINK]): what the
// installed-apps list needs from one is the program it starts. That is
// read from the link's LinkInfo (the local path), else from its
// environment-variable block (a path such as %ProgramFiles%\App\app.exe),
// else from its relative path. A shortcut that names its target only by
// a shell item list (a Store app, a control panel) gives none.

var errNotShortcut = errors.New("not a Windows shortcut")

// Shell Link header flags.
const (
	lnkHasIDList       = 1 << 0
	lnkHasLinkInfo     = 1 << 1
	lnkHasName         = 1 << 2
	lnkHasRelativePath = 1 << 3
	lnkHasWorkingDir   = 1 << 4
	lnkHasArguments    = 1 << 5
	lnkHasIconLocation = 1 << 6
	lnkIsUnicode       = 1 << 7
)

const lnkEnvBlock = 0xA0000001 // EnvironmentVariableDataBlock

// shortcutCLSID is the header's LinkCLSID, 00021401-0000-0000-C000-000000000046.
var shortcutCLSID = []byte{0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}

// shortcut is what a .lnk file says of its target.
type shortcut struct {
	Target       string // the local path, if the link has one
	EnvTarget    string // the target with environment variables (%ProgramFiles%…), if any
	RelativePath string // relative to the .lnk file, if any
	Arguments    string // the command line after the program
}

// parseShortcut reads a .lnk file's contents.
func parseShortcut(b []byte) (shortcut, error) {
	var sc shortcut
	if len(b) < 76 || binary.LittleEndian.Uint32(b) != 0x4C || string(b[4:20]) != string(shortcutCLSID) {
		return sc, errNotShortcut
	}
	flags := binary.LittleEndian.Uint32(b[20:])
	at := 76
	u16 := func(i int) (int, bool) {
		if i < 0 || i+2 > len(b) {
			return 0, false
		}
		return int(binary.LittleEndian.Uint16(b[i:])), true
	}
	u32 := func(i int) (int, bool) {
		if i < 0 || i+4 > len(b) {
			return 0, false
		}
		return int(binary.LittleEndian.Uint32(b[i:])), true
	}
	if flags&lnkHasIDList != 0 {
		n, ok := u16(at)
		if !ok {
			return sc, errNotShortcut
		}
		at += 2 + n
	}
	if flags&lnkHasLinkInfo != 0 {
		size, ok := u32(at)
		if !ok || size < 0x1C || at+size > len(b) {
			return sc, errNotShortcut
		}
		info := b[at : at+size]
		at += size
		sc.Target = linkInfoPath(info)
	}
	// StringData: NAME, RELATIVE_PATH, WORKING_DIR, ARGUMENTS, ICON_LOCATION,
	// each there only if its flag is.
	for _, f := range []uint32{lnkHasName, lnkHasRelativePath, lnkHasWorkingDir, lnkHasArguments, lnkHasIconLocation} {
		if flags&f == 0 {
			continue
		}
		n, ok := u16(at)
		if !ok {
			return sc, errNotShortcut
		}
		at += 2
		size := n
		if flags&lnkIsUnicode != 0 {
			size = 2 * n
		}
		if at+size > len(b) {
			return sc, errNotShortcut
		}
		s := b[at : at+size]
		at += size
		str := ansiString(s)
		if flags&lnkIsUnicode != 0 {
			str = utf16String(s)
		}
		switch f {
		case lnkHasRelativePath:
			sc.RelativePath = str
		case lnkHasArguments:
			sc.Arguments = str
		}
	}
	// ExtraData: blocks to a terminal one smaller than 4 bytes.
	for {
		size, ok := u32(at)
		if !ok || size < 4 || at+size > len(b) {
			break
		}
		if sig, _ := u32(at + 4); uint32(sig) == lnkEnvBlock && size >= 8+260+520 {
			blk := b[at+8 : at+size]
			if t := utf16String(blk[260 : 260+520]); t != "" {
				sc.EnvTarget = t
			} else {
				sc.EnvTarget = ansiString(blk[:260])
			}
		}
		at += size
	}
	return sc, nil
}

// linkInfoPath is the local path a LinkInfo structure gives: its base path
// and common path suffix, in Unicode if it has them so.
func linkInfoPath(info []byte) string {
	le := binary.LittleEndian
	headerSize := int(le.Uint32(info[4:]))
	flags := le.Uint32(info[8:])
	if flags&1 == 0 { // no VolumeID and LocalBasePath: a network path
		return ""
	}
	at := func(off int) []byte {
		if off <= 0 || off >= len(info) {
			return nil
		}
		return info[off:]
	}
	if headerSize >= 0x24 && len(info) >= 0x24 {
		base := utf16String(at(int(le.Uint32(info[0x1C:]))))
		suffix := utf16String(at(int(le.Uint32(info[0x20:]))))
		if base != "" {
			return joinSuffix(base, suffix)
		}
	}
	base := ansiString(at(int(le.Uint32(info[0x10:]))))
	suffix := ansiString(at(int(le.Uint32(info[0x18:]))))
	return joinSuffix(base, suffix)
}

func joinSuffix(base, suffix string) string {
	if suffix == "" || strings.HasSuffix(base, `\`) {
		return base + suffix
	}
	return base + `\` + suffix
}

// ansiString is a NUL-terminated string in the system's code page, read as
// Latin-1 (program paths are mostly ASCII).
func ansiString(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		if c == 0 {
			break
		}
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

// utf16String is a NUL-terminated UTF-16LE string.
func utf16String(b []byte) string {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// shortcutTarget is the program path a shortcut starts, its environment
// variables expanded with env, and relative paths taken from dir (the
// shortcut's folder); "" if it names none.
func shortcutTarget(sc shortcut, dir string, env func(string) string) string {
	switch {
	case sc.Target != "":
		return sc.Target
	case sc.EnvTarget != "":
		return expandPercent(sc.EnvTarget, env)
	case sc.RelativePath != "":
		return winJoin(dir, sc.RelativePath)
	}
	return ""
}

// expandPercent expands Windows-style %VAR% references with env; one with
// no value is left as it is.
func expandPercent(s string, env func(string) string) string {
	var sb strings.Builder
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i+1:], '%')
		if j < 0 {
			break
		}
		name := s[i+1 : i+1+j]
		sb.WriteString(s[:i])
		if v := env(name); v != "" {
			sb.WriteString(v)
		} else {
			sb.WriteString(s[i : i+2+j])
		}
		s = s[i+2+j:]
	}
	sb.WriteString(s)
	return sb.String()
}

// winJoin joins a Windows folder and a path relative to it (..\ and .\
// taken out).
func winJoin(dir, rel string) string {
	parts := strings.Split(strings.ReplaceAll(dir, "/", `\`), `\`)
	for _, p := range strings.Split(strings.ReplaceAll(rel, "/", `\`), `\`) {
		switch p {
		case "", ".":
		case "..":
			if len(parts) > 1 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, `\`)
}
