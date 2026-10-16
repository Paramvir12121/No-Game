package platform

import (
	"strconv"
	"strings"
)

// BrowserTab is what the browser window in the foreground shows.
type BrowserTab struct {
	Address string // the address bar's text ("" if it couldn't be read)
	Private bool   // a private, incognito or InPrivate window
	Known   bool   // the window could be read at all
}

// BrowserReader reads the address bar of a browser's foreground window.
// Only some controllers implement it (Windows, and Fake for tests).
type BrowserReader interface {
	ForegroundTab(pid uint32, exe string) BrowserTab
}

// browsers are the browsers whose address bar can be read.
var browsers = map[string]bool{
	"chrome.exe": true, "msedge.exe": true, "brave.exe": true, "opera.exe": true, "vivaldi.exe": true,
	"chromium.exe": true, "arc.exe": true, "firefox.exe": true, "librewolf.exe": true, "waterfox.exe": true,
	"zen.exe": true, "floorp.exe": true,
}

// IsBrowser reports whether exe is a browser whose sites can be tracked.
func IsBrowser(exe string) bool { return browsers[strings.ToLower(exe)] }

// IsFirefoxLike reports whether exe is Firefox or built on it.
func IsFirefoxLike(exe string) bool {
	switch strings.ToLower(exe) {
	case "firefox.exe", "librewolf.exe", "waterfox.exe", "zen.exe", "floorp.exe":
		return true
	}
	return false
}

// privateWords are what browsers call a private window, in their own UI,
// in common languages (lower case). A browser shows one of them on a
// private window: Chrome's "Incognito" badge, Edge's "InPrivate", Firefox's
// "Private Browsing". They are only looked for in text the browser itself
// writes (the end of Firefox's window title), never in a page's title.
var privateWords = []string{
	"incognito", "inprivate", "private browsing", "private window", "private",
	"inkognito", "privat", "privé", "privée", "privado", "privada", "privato", "privata",
	"incógnito", "anônima", "anónima", "anonimo", "anonym", "prywatn", "gizli", "özel",
	"инкогнито", "приватн", "інкогніто", "гупт", "गुप्त", "シークレット", "プライベート",
	"无痕", "隐身", "隱身", "無痕", "시크릿", "비공개", "riêng tư", "ẩn danh", "pribadi", "penyamaran",
	"खाजगी", "निजी", "خصوصی", "خاص", "פרטי", "ιδιωτικ", "privátní", "inkognitó", "yksityi",
}

// LooksPrivate reports whether a browser's own UI text (a window title
// suffix) says the window is private.
func LooksPrivate(s string) bool {
	s = strings.ToLower(s)
	for _, w := range privateWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// BrowserReporter describes the window in the foreground as the address
// bar reader sees it (Windows only), for checking a browser.
type BrowserReporter interface {
	BrowserReport() string
}

// incognitoLabels are the whole labels (or first words) browsers put on a
// private window's toolbar that no one would name a profile or an
// extension: Chrome's "Incognito" in its languages, Edge's "InPrivate".
var incognitoLabels = map[string]bool{
	"incognito": true, "inkognito": true, "incógnito": true, "inprivate": true, "private browsing": true,
	"navigation privée": true, "navigazione in incognito": true, "navegación privada": true,
	"navegação anônima": true, "modo incógnito": true, "gizli": true, "инкогнито": true, "інкогніто": true,
	"गुप्त": true, "シークレット": true, "无痕": true, "隐身": true, "隱身": true, "無痕": true, "시크릿": true,
	"ẩn danh": true,
}

// privateLabels are plain words ("Private") that other Chromium browsers
// (Brave, Opera) put on their profile button in a private window. A
// profile can be named that too, so they count only on a profile button,
// and never in Chrome, whose private window always says "Incognito".
var privateLabels = map[string]bool{
	"private": true, "privat": true, "privé": true, "privée": true, "privado": true, "privada": true,
	"privato": true, "privata": true, "prywatne": true, "prywatny": true, "anónimo": true, "anônima": true,
	"プライベート": true, "riêng tư": true,
}

// IsPrivateBadge reports whether a toolbar button of exe's window marks a
// private window: a button labelled "Incognito", "Incognito (2)" or
// "InPrivate", or Brave's profile button labelled "Private". The label must
// be the browser's own word, not merely contain it: a profile named "Jane
// (Privat)" or an extension such as "Privacy Badger" is not one.
func IsPrivateBadge(exe, name, class string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if i := strings.LastIndexByte(n, '('); i > 0 && strings.HasSuffix(n, ")") {
		if _, err := strconv.Atoi(n[i+1 : len(n)-1]); err == nil {
			n = strings.TrimSpace(n[:i]) // "Incognito (2)": the number of windows
		}
	}
	if n == "" {
		return false
	}
	if incognitoLabels[n] {
		return true
	}
	if words := strings.FieldsFunc(n, func(r rune) bool { return r == ' ' || r == ',' || r == ':' }); len(words) > 1 && incognitoLabels[words[0]] {
		return true // "InPrivate browsing", "Incognito, 2 windows"
	}
	c := strings.ToLower(class)
	profile := strings.Contains(c, "avatar") || strings.Contains(c, "profile")
	switch strings.ToLower(exe) {
	case "chrome.exe", "chromium.exe":
		return false
	}
	return profile && privateLabels[n]
}

// firefoxBrands are the names Firefox and its forks end their window title
// with.
var firefoxBrands = []string{"firefox", "librewolf", "waterfox", "zen", "floorp"}

// titlePrivate reads the window title. Only the part the browser adds is
// read, never the page's own title: Firefox ends the title with its name
// and, in a private window, "Private Browsing" ("Cats — Mozilla Firefox
// Private Browsing"); Edge puts "[InPrivate]" before its name ("Cats -
// [InPrivate] - Microsoft Edge").
func titlePrivate(title string) bool {
	title = strings.Map(func(r rune) rune {
		if r == '\u200b' || r == '\u200e' || r == '\u200f' {
			return -1 // Edge puts a zero-width space in "Microsoft Edge"
		}
		return r
	}, title)
	// Firefox: the part after the last " — " (the whole title on a new
	// window), naming the browser.
	suffix := title
	for _, sep := range []string{" — ", " – ", " - "} {
		if i := strings.LastIndex(title, sep); i >= 0 && len(title)-i-len(sep) < len(suffix) {
			suffix = title[i+len(sep):]
		}
	}
	low := strings.ToLower(suffix)
	for _, brand := range firefoxBrands {
		if strings.Contains(low, brand) {
			return LooksPrivate(strings.ReplaceAll(low, brand, ""))
		}
	}
	// Edge: "… - [InPrivate] - Microsoft Edge".
	parts := strings.Split(title, " - ")
	return len(parts) >= 2 && strings.EqualFold(strings.TrimSpace(parts[len(parts)-2]), "[InPrivate]") &&
		strings.Contains(strings.ToLower(parts[len(parts)-1]), "edge")
}
