package app

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"nogame/internal/stats"
	"nogame/internal/store"
)

// The other device's screen time, as sync brought it: the phone's on the
// desktop (Stats, Phone), the desktop's on the phone (Stats, Computer).

// UsageDay is one day's screen time.
type UsageDay struct {
	Day string `json:"day"` // YYYY-MM-DD
	Sec int    `json:"sec"`
}

// UsageApp is one app's screen time.
type UsageApp struct {
	App   string `json:"app"`
	Label string `json:"label"`
	Sec   int    `json:"sec"`
}

// OtherUsage is another device's screen time over some days.
type OtherUsage struct {
	TotalSec int        `json:"total_sec"`
	Days     []UsageDay `json:"days"` // each day, oldest first
	Apps     []UsageApp `json:"apps"` // most used first
	// Pickups: the phones' unlocks during focus (on the desktop; 0 on
	// the phone, which counts its own).
	Pickups int `json:"pickups"`
	// LastDay is the latest day any use came for ("": none yet).
	LastDay string `json:"last_day,omitempty"`
}

// OtherDeviceUsage is the other devices' screen time over the last days
// days to now (today one): the phones' (kind store.DeviceAndroid), or
// any device's ("").
func (s *Service) OtherDeviceUsage(kind string, now time.Time, days int) (OtherUsage, error) {
	if days < 1 {
		return OtherUsage{}, errors.New("days must be 1 or more")
	}
	today := stats.StartOfDay(now)
	first := stats.AddDays(today, -(days - 1))
	rows, err := s.st.DeviceAppUsageBetween(kind, first.Format(stats.DayLayout), today.Format(stats.DayLayout))
	if err != nil {
		return OtherUsage{}, err
	}
	u := OtherUsage{Days: []UsageDay{}, Apps: []UsageApp{}}
	perDay := map[string]int{}
	perApp := map[string]*UsageApp{}
	for _, r := range rows {
		perDay[r.Day] += r.Seconds
		u.TotalSec += r.Seconds
		a := perApp[r.App]
		if a == nil {
			a = &UsageApp{App: r.App, Label: appLabel(r.App)}
			perApp[r.App] = a
		}
		if r.Label != "" {
			a.Label = r.Label
		}
		a.Sec += r.Seconds
		u.LastDay = max(u.LastDay, r.Day)
	}
	for d := first; !d.After(today); d = stats.AddDays(d, 1) {
		day := d.Format(stats.DayLayout)
		u.Days = append(u.Days, UsageDay{Day: day, Sec: perDay[day]})
	}
	for _, a := range perApp {
		u.Apps = append(u.Apps, *a)
	}
	slices.SortFunc(u.Apps, func(a, b UsageApp) int {
		if a.Sec != b.Sec {
			return b.Sec - a.Sec
		}
		if a.Label < b.Label {
			return -1
		}
		return 1
	})
	if kind == store.DeviceAndroid {
		byDay, err := s.st.PickupsBetween(first, stats.AddDays(today, 1))
		if err != nil {
			return OtherUsage{}, err
		}
		for _, n := range byDay {
			u.Pickups += n
		}
	}
	return u, nil
}

// appLabel names an app that came without a name: a Windows program by
// its file ("chrome.exe": "Chrome"); a phone's package as it is.
func appLabel(app string) string {
	name, ok := strings.CutSuffix(strings.ToLower(app), ".exe")
	if !ok || name == "" {
		return app
	}
	r := []rune(name)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// DeletePhoneUsage forgets the screen time the phones sent.
func (s *Service) DeletePhoneUsage() error {
	if err := s.st.DeleteDeviceAppUsage(store.DeviceAndroid); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTime})
	return nil
}

// PrefStatsPhone is the preference for showing the phone's screen time
// in Stats (true unless turned off).
const PrefStatsPhone = "stats.phone"

// ShowPhoneInStats reports whether Stats shows the phone's screen time.
func (s *Service) ShowPhoneInStats() bool {
	show := true
	s.LoadPref(PrefStatsPhone, &show)
	return show
}
