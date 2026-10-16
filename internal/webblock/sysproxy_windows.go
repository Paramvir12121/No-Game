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

func (p winProxy) Install(pacURL string) (Upstream, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return Upstream{}, err
	}
	defer k.Close()
	if cur, _, err := k.GetStringValue("AutoConfigURL"); err == nil && cur != "" && !ours(cur) {
		return Upstream{}, ErrConflict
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
	notify()
	return up, nil
}

func (winProxy) Uninstall() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	cur, _, err := k.GetStringValue("AutoConfigURL")
	if err != nil || !ours(cur) {
		return nil // nothing of ours to remove
	}
	if err := k.DeleteValue("AutoConfigURL"); err != nil {
		return err
	}
	notify()
	return nil
}

// notify tells running programs that the proxy settings changed.
func notify() {
	internetSetOptionW.Call(0, optionSettingsChanged, 0, 0)
	internetSetOptionW.Call(0, optionRefresh, 0, 0)
}
