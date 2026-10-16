package app

import (
	"sort"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
	"nogame/internal/stats"
)

// Website tracking and the per-app and per-site history of activity tracking.

func (s *Service) configureSites(st model.Settings) {
	s.trk.ConfigureSites(st.TrackSites, st.SkipPrivate, st.CountPrivate, st.NeverSites)
}

// normalizeSites turns what was typed into site names, without duplicates;
// anything that isn't a site is dropped.
func normalizeSites(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range in {
		if d, err := policy.NormalizeDomain(x); err == nil && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// UsageItem is an app or a website with its total recorded time.
type UsageItem struct {
	Name    string
	Seconds int
}

// RecordedUsage lists every app and website with recorded time, the most
// time first, so their history can be deleted one by one.
func (s *Service) RecordedUsage() (apps, sites []UsageItem, err error) {
	a, w, err := s.st.UsageTotals()
	if err != nil {
		return nil, nil, err
	}
	list := func(m map[string]int) []UsageItem {
		out := make([]UsageItem, 0, len(m))
		for k, v := range m {
			out = append(out, UsageItem{k, v})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Seconds != out[j].Seconds {
				return out[i].Seconds > out[j].Seconds
			}
			return out[i].Name < out[j].Name
		})
		return out
	}
	return list(a), list(w), nil
}

// The tracker holds up to a minute of time not yet written; it is dropped
// first so its next flush doesn't bring deleted history back.

// DeleteAllAppHistory removes the recorded time of every app.
func (s *Service) DeleteAllAppHistory() error {
	s.trk.ForgetApp("")
	return s.st.DeleteAllAppUsage()
}

// DeleteAllSiteHistory removes the recorded time of every website.
func (s *Service) DeleteAllSiteHistory() error {
	s.trk.ForgetSite("")
	return s.st.DeleteAllSiteUsage()
}

// DeleteAppHistory removes the recorded time of one app.
func (s *Service) DeleteAppHistory(exe string) error {
	s.trk.ForgetApp(exe)
	return s.st.DeleteAppUsage(exe)
}

// DeleteSiteHistory removes the recorded time of one website (subdomains
// included).
func (s *Service) DeleteSiteHistory(site string) error {
	s.trk.ForgetSite(site)
	return s.st.DeleteSiteUsage(site)
}

// MostVisitedSites lists the websites with the most time over the last
// days days, busiest first.
func (s *Service) MostVisitedSites(days int) ([]string, error) {
	today := stats.StartOfDay(s.now())
	usage, err := s.st.SiteUsageBetween(stats.AddDays(today, 1-days).Format(stats.DayLayout), today.Format(stats.DayLayout))
	if err != nil {
		return nil, err
	}
	secs := map[string]int{}
	for _, u := range usage {
		secs[u.Site] += u.Seconds
	}
	out := make([]string, 0, len(secs))
	for site := range secs {
		out = append(out, site)
	}
	sort.Slice(out, func(i, j int) bool {
		if secs[out[i]] != secs[out[j]] {
			return secs[out[i]] > secs[out[j]]
		}
		return out[i] < out[j]
	})
	return out, nil
}

// BrowserReport describes the window in the foreground as the website
// tracker sees it, if this computer can read browsers (Windows).
func (s *Service) BrowserReport() (string, bool) {
	r, ok := s.ctl.(platform.BrowserReporter)
	if !ok {
		return "", false
	}
	return r.BrowserReport(), true
}

// CanReadBrowsers reports whether this computer can read browsers' address
// bars (Windows).
func (s *Service) CanReadBrowsers() bool {
	_, ok := s.ctl.(platform.BrowserReporter)
	return ok
}

// CurrentSite is the website the tracker saw last in the foreground.
func (s *Service) CurrentSite() string { return s.trk.CurrentSite() }
