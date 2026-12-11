package app

import (
	"time"

	"nogame/internal/stats"
	"nogame/internal/store"
)

// No-Game's Stats, published for Voxel Study (docs/shared-database.md there): its own report,
// computed by its own code, so Voxel Study shows the very numbers No-Game shows. Published in
// shared_settings as "stats" each minute while Voxel Study is open (desktop only).

// statsEvery is how often the published stats are brought up to date.
const statsEvery = time.Minute

// PublishedStats is what Voxel Study reads: a report for each of its ranges (the last 7 days,
// 30 days and year, today included), the streak, and when it was worked out.
type PublishedStats struct {
	At     int64                     `json:"at"`
	Ranges map[string]PublishedRange `json:"ranges"`
	Streak struct {
		Current int `json:"current"`
		Longest int `json:"longest"`
	} `json:"streak"`
}

// PublishedRange is a Report, cut down to what Voxel Study shows.
type PublishedRange struct {
	From                string          `json:"from"` // the first day, YYYY-MM-DD
	Days                []PublishedDay  `json:"days"`
	FocusSec            int             `json:"focus_sec"`
	ProductiveSec       int             `json:"productive_sec"`
	NeutralSec          int             `json:"neutral_sec"`
	DistractingSec      int             `json:"distracting_sec"`
	AvgProductivePerDay int             `json:"avg_productive_per_day"`
	Pomodoros           int             `json:"pomodoros"`
	FocusPhases         int             `json:"focus_phases"`
	CompletionRate      float64         `json:"completion_rate"`
	TasksDone           int             `json:"tasks_done"`
	TasksMissed         int             `json:"tasks_missed"`
	Blocks              int             `json:"blocks"`
	AvgFocusPerDay      int             `json:"avg_focus_per_day"`
	TopApps             []PublishedItem `json:"top_apps"`
	TopSites            []PublishedItem `json:"top_sites"`
	BlocksByApp         []PublishedItem `json:"blocks_by_app"`
	BlocksBySource      []PublishedItem `json:"blocks_by_source"`
	Interruptions       []PublishedItem `json:"interruptions"`
	Returns             struct {
		Returned int `json:"returned"`
		AvgSec   int `json:"avg_sec"`
		LongSec  int `json:"long_sec"`
	} `json:"returns"`
	Phone *OtherUsage `json:"phone,omitempty"` // the phone's use, if Stats shows it
}

// PublishedDay is one day of a range.
type PublishedDay struct {
	Day          string `json:"day"`
	FocusSec     int    `json:"focus_sec"`
	ScheduledSec int    `json:"scheduled_sec"`
	Pomodoros    int    `json:"pomodoros"`
	TasksDone    int    `json:"tasks_done"`
	TasksMissed  int    `json:"tasks_missed"`
	Blocks       int    `json:"blocks"`
	Productive   int    `json:"productive"`
	Neutral      int    `json:"neutral"`
	Distracting  int    `json:"distracting"`
}

// PublishedItem is a name and a number (seconds, or a count).
type PublishedItem struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

// publishStats works out the stats for Voxel Study's three ranges and publishes them.
func (s *Service) publishStats(now time.Time) error {
	out := PublishedStats{At: now.Unix(), Ranges: map[string]PublishedRange{}}
	names := map[string]string{} // an app's name to show, by its file name
	if apps, err := s.st.Apps(); err == nil {
		for _, a := range apps {
			if a.DisplayName != "" {
				names[a.ExeName] = a.DisplayName
			}
		}
	}
	items := func(in []stats.Named, rename bool) []PublishedItem {
		list := make([]PublishedItem, 0, len(in))
		for _, n := range in {
			name := n.Name
			if rename && names[name] != "" {
				name = names[name]
			}
			list = append(list, PublishedItem{Name: name, Value: n.Value})
		}
		return list
	}
	today := stats.StartOfDay(now)
	phone := s.ShowPhoneInStats()
	for key, days := range map[string]int{"week": 7, "month": 30, "year": 365} {
		from, to := stats.AddDays(today, -(days-1)), stats.AddDays(today, 1)
		r, err := s.Report(from, to)
		if err != nil {
			return err
		}
		pr := PublishedRange{
			From: from.Format(stats.DayLayout), FocusSec: r.TotalFocusSec, ProductiveSec: r.TotalProductiveSec,
			AvgProductivePerDay: r.AvgProductivePerDay, Pomodoros: r.TotalPomodoros, FocusPhases: r.FocusPhases,
			CompletionRate: r.CompletionRate, TasksDone: r.TotalTasksDone, TasksMissed: r.TotalMissed, Blocks: r.TotalBlocks,
			AvgFocusPerDay: r.AvgFocusPerDay,
			TopApps:        items(r.TopApps, true), TopSites: items(r.TopSites, false), BlocksByApp: items(r.BlocksByApp, true),
			BlocksBySource: items(r.BlocksBySource, false), Interruptions: items(r.Interruptions, false),
		}
		for i, d := range r.Days {
			u := r.Usage[i]
			pr.NeutralSec += u.Neutral
			pr.DistractingSec += u.Distracting
			pr.Days = append(pr.Days, PublishedDay{Day: d.Format(stats.DayLayout), FocusSec: r.FocusSec[i], ScheduledSec: r.ScheduledSec[i],
				Pomodoros: r.Pomodoros[i], TasksDone: r.TasksDone[i], TasksMissed: r.TasksMissed[i], Blocks: r.Blocks[i],
				Productive: u.Productive, Neutral: u.Neutral, Distracting: u.Distracting})
		}
		if ret, err := s.ReturnReport(from, to); err == nil {
			pr.Returns.Returned, pr.Returns.AvgSec, pr.Returns.LongSec = ret.Returned, ret.AvgSec, ret.LongSec
		}
		if phone {
			if u, err := s.OtherDeviceUsage("android", now, days); err == nil && u.TotalSec > 0 {
				if len(u.Apps) > 10 {
					u.Apps = u.Apps[:10]
				}
				pr.Phone = &u
			}
		}
		out.Ranges[key] = pr
	}
	st := s.Settings()
	if cur, longest, err := stats.Streak(s.st, now, st.StreakMinMin*60, s.liveEntries()); err == nil {
		out.Streak.Current, out.Streak.Longest = cur, longest
	}
	return s.st.SetSharedSetting("stats", out, store.AppNoGame, now)
}
