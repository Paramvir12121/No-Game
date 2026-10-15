package platform

import "strings"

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
// "Private Browsing".
var privateWords = []string{
	"incognito", "inprivate", "private browsing", "private window", "private",
	"inkognito", "privat", "privé", "privée", "privado", "privada", "privato", "privata",
	"incógnito", "anônima", "anónima", "anonimo", "anonym", "prywatn", "gizli", "özel",
	"инкогнито", "приватн", "інкогніто", "гупт", "गुप्त", "シークレット", "プライベート",
	"无痕", "隐身", "隱身", "無痕", "시크릿", "비공개", "riêng tư", "ẩn danh", "pribadi", "penyamaran",
	"खाजगी", "निजी", "خصوصی", "خاص", "פרטי", "ιδιωτικ", "privátní", "inkognitó", "yksityi",
}

// LooksPrivate reports whether a browser's own UI text (a toolbar button's
// name, a window title suffix) says the window is private.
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

// badgeWords are the labels browsers put on a private window's toolbar,
// in common languages: the whole label or its first word.
var badgeWords = map[string]bool{
	"incognito": true, "inprivate": true, "private": true, "private browsing": true, "privat": true,
	"privé": true, "privée": true, "navigation privée": true, "privado": true, "privada": true,
	"privato": true, "privata": true, "incógnito": true, "inkognito": true, "anónimo": true, "anônima": true,
	"prywatne": true, "prywatny": true, "gizli": true, "инкогнито": true, "інкогніто": true,
	"गुप्त": true, "シークレット": true, "プライベート": true, "无痕": true, "隐身": true, "隱身": true,
	"無痕": true, "시크릿": true, "riêng": true, "ẩn": true,
}

// IsPrivateBadge reports whether a toolbar button marks a private window:
// a profile button labelled as private, or a button whose label is a
// private-window word ("Incognito", "Incognito (2)", "InPrivate"). An
// extension's button such as "Privacy Badger" is not one.
func IsPrivateBadge(name, class string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	c := strings.ToLower(class)
	if strings.Contains(c, "avatar") || strings.Contains(c, "profile") {
		return LooksPrivate(n)
	}
	if badgeWords[n] {
		return true
	}
	words := strings.FieldsFunc(n, func(r rune) bool { return r == ' ' || r == '(' || r == ',' || r == ':' })
	return len(words) > 0 && badgeWords[words[0]]
}

// titlePrivate reads the window title: Firefox ends it with "Private
// Browsing" and Edge puts "[InPrivate]" in it. Only the parts the browser
// adds are read, not the page's own title.
func titlePrivate(title string) bool {
	if strings.Contains(strings.ToLower(title), "inprivate") {
		return true
	}
	parts := strings.FieldsFunc(title, func(r rune) bool { return r == '—' || r == '–' })
	if len(parts) < 2 {
		parts = strings.Split(title, " - ")
	}
	return len(parts) >= 2 && LooksPrivate(parts[len(parts)-1])
}
