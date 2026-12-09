package app

import (
	"slices"
	"time"

	"nogame/internal/stats"
	"nogame/internal/store"
)

// The phone apps' categories: productive, distracting or neutral, the
// same on the phone and the desktop (either can choose; sync keeps the
// later choice). An app the phone hasn't guessed or anyone chosen for is
// neutral.

// Phone app categories, as stored.
const (
	PhoneProductive  = "productive"
	PhoneDistracting = "distracting"
	PhoneNeutral     = "neutral"
)

// PhoneApp is a phone app's recorded time, all of it, and its category.
type PhoneApp struct {
	App      string
	Label    string
	Sec      int
	Category string
}

// PhoneApps is the phones' apps by the time recorded, most used first.
func (s *Service) PhoneApps(now time.Time) ([]PhoneApp, error) {
	rows, err := s.st.DeviceAppUsageBetween(store.DeviceAndroid, "", stats.StartOfDay(now).Format(stats.DayLayout))
	if err != nil {
		return nil, err
	}
	cats, err := s.phoneCategories()
	if err != nil {
		return nil, err
	}
	by := map[string]*PhoneApp{}
	var out []*PhoneApp
	for _, r := range rows {
		a := by[r.App]
		if a == nil {
			a = &PhoneApp{App: r.App, Label: appLabel(r.App), Category: PhoneNeutral}
			if c, ok := cats[r.App]; ok {
				a.Category = c
			}
			by[r.App] = a
			out = append(out, a)
		}
		if r.Label != "" {
			a.Label = r.Label
		}
		a.Sec += r.Seconds
	}
	apps := make([]PhoneApp, 0, len(out))
	for _, a := range out {
		apps = append(apps, *a)
	}
	slices.SortFunc(apps, func(a, b PhoneApp) int {
		if a.Sec != b.Sec {
			return b.Sec - a.Sec
		}
		if a.Label < b.Label {
			return -1
		}
		return 1
	})
	return apps, nil
}

func (s *Service) phoneCategories() (map[string]string, error) {
	cs, err := s.st.PhoneAppCategories()
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(cs))
	for _, c := range cs {
		m[c.App] = c.Category
	}
	return m, nil
}

// SetPhoneAppCategory chooses a phone app's category; the phone takes it
// when it next syncs.
func (s *Service) SetPhoneAppCategory(app, category string) error {
	if err := s.st.ChoosePhoneAppCategory(app, category); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTime})
	return nil
}
