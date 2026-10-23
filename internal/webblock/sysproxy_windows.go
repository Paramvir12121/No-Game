//go:build windows

package webblock

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The per-user proxy settings that Chrome, Edge, Firefox (with its default
// "use system proxy settings") and most Windows programs follow. Changing
// them needs no admin rights.
const internetSettings = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

var (
	wininet            = windows.NewLazySystemDLL("wininet.dll")
	internetSetOptionW = wininet.NewProc("InternetSetOptionW")
)

const (
	optionSettingsChanged = 39 // INTERNET_OPTION_SETTINGS_CHANGED
	optionRefresh         = 37 // INTERNET_OPTION_REFRESH
)

// NewSystemProxy returns the Windows proxy setter.
func NewSystemProxy() SystemProxy { return winProxy{} }

type winProxy struct{}

var _ Reclaimer = winProxy{}

func ours(url string) bool { return strings.Contains(url, "/nogame.pac") }

func (winProxy) Current() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("AutoConfigURL")
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return v, err
}

// No-Game's own key (the uninstaller removes it) records that its script
// has been in the setting, for Reclaimer.
const (
	appKey         = `Software\NoGame`
	installedValue = "WebBlockInstalled"
	// replacedValue is the script ours was put over (a company's or a
	// VPN's, set since ours was there first): it is put back when blocking
	// ends.
	replacedValue = "WebBlockReplaced"
	// restoredValue is the script put back when blocking last ended (the
	// one replacedValue held), for Restored: finding it in the setting at
	// the next start isn't tampering. Dropped once ours is there again, or
	// another script is.
	restoredValue = "WebBlockRestored"
)

func (winProxy) InstalledBefore() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, appKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(installedValue)
	return err == nil && v != 0
}

func rememberInstalled() {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue(installedValue); err != nil || v == 0 {
		k.SetDWordValue(installedValue, 1)
	}
}

func (p winProxy) Install(pacURL string) (Upstream, error) { return p.install(pacURL, false) }

func (p winProxy) Reclaim(pacURL string) (Upstream, error) { return p.install(pacURL, true) }

// install points the setting at pacURL; over another script only if
// reclaim is set.
func (winProxy) install(pacURL string, reclaim bool) (Upstream, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return Upstream{}, err
	}
	defer k.Close()
	switch cur, _, err := k.GetStringValue("AutoConfigURL"); {
	case err == nil && cur != "" && !ours(cur):
		if !reclaim {
			return Upstream{}, ErrConflict
		}
		rememberReplaced(cur)
	case err != nil || cur == "":
		forgetReplaced() // nothing replaced: one remembered from before is out of date
	}
	// A manual proxy stays on under the script: Windows only uses it for
	// what the script says, so the script carries it on, with its bypass
	// list (intranet sites, <local>).
	var up Upstream
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err == nil && on == 1 {
		up.Server, _, _ = k.GetStringValue("ProxyServer")
		up.Bypass, _, _ = k.GetStringValue("ProxyOverride")
	}
	if err := k.SetStringValue("AutoConfigURL", pacURL); err != nil {
		return Upstream{}, err
	}
	forgetRestored() // ours is there now
	rememberInstalled()
	notify()
	return up, nil
}

func (p winProxy) Uninstall() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	cur, _, err := k.GetStringValue("AutoConfigURL")
	if err != nil || !ours(cur) {
		forgetReplaced() // another script is there now: the one ours replaced is out of date
		if err != nil || cur != p.Restored() {
			forgetRestored() // and so is the one put back, unless it is still there
		}
		return nil // nothing of ours to remove
	}
	// The script ours replaced comes back; with none, the setting goes.
	prev := takeReplaced()
	if prev != "" {
		err = k.SetStringValue("AutoConfigURL", prev)
	} else {
		err = k.DeleteValue("AutoConfigURL")
	}
	if err != nil {
		return err
	}
	if prev != "" {
		rememberRestored(prev)
	}
	notify()
	return nil
}

// rememberReplaced keeps the script ours is put over (the first one, if
// ours replaces several in turn: a later one may be a trick).
func rememberReplaced(url string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if v, _, err := k.GetStringValue(replacedValue); err != nil || v == "" {
		k.SetStringValue(replacedValue, url)
	}
}

// takeReplaced returns the script ours replaced, and forgets it.
func takeReplaced() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, appKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(replacedValue)
	if err != nil {
		return ""
	}
	k.DeleteValue(replacedValue)
	return v
}

// forgetReplaced drops the script ours replaced.
func forgetReplaced() {
	k, err := registry.OpenKey(registry.CURRENT_USER, appKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	k.DeleteValue(replacedValue)
}

// Restored returns the script Uninstall last put back, "" if none.
func (winProxy) Restored() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, appKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(restoredValue)
	if err != nil {
		return ""
	}
	return v
}

// rememberRestored keeps the script Uninstall put back.
func rememberRestored(url string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	k.SetStringValue(restoredValue, url)
}

// forgetRestored drops the script Uninstall put back.
func forgetRestored() {
	k, err := registry.OpenKey(registry.CURRENT_USER, appKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	k.DeleteValue(restoredValue)
}

// notify tells running programs that the proxy settings changed.
func notify() {
	internetSetOptionW.Call(0, optionSettingsChanged, 0, 0)
	internetSetOptionW.Call(0, optionRefresh, 0, 0)
}
