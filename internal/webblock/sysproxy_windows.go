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

func (p winProxy) Install(pacURL string) (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	if cur, _, err := k.GetStringValue("AutoConfigURL"); err == nil && cur != "" && !ours(cur) {
		return "", ErrConflict
	}
	upstream := ""
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err == nil && on == 1 {
		if srv, _, err := k.GetStringValue("ProxyServer"); err == nil {
			upstream = manualProxy(srv)
		}
	}
	if err := k.SetStringValue("AutoConfigURL", pacURL); err != nil {
		return "", err
	}
	notify()
	return upstream, nil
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

// manualProxy picks the proxy for web traffic from a ProxyServer value:
// "host:port" or "http=host:port;https=host:port".
func manualProxy(v string) string {
	if !strings.Contains(v, "=") {
		return strings.TrimSpace(v)
	}
	byScheme := map[string]string{}
	for _, part := range strings.Split(v, ";") {
		if k, val, ok := strings.Cut(part, "="); ok {
			byScheme[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(val)
		}
	}
	if s := byScheme["https"]; s != "" {
		return s
	}
	return byScheme["http"]
}

// notify tells running programs that the proxy settings changed.
func notify() {
	internetSetOptionW.Call(0, optionSettingsChanged, 0, 0)
	internetSetOptionW.Call(0, optionRefresh, 0, 0)
}
