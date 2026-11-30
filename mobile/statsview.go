package mobile

import (
	"time"

	"nogame/internal/stats"
)

// The Stats tab's numbers (docs/android/DESIGN.md, section 4): focus
// today, this week and all along, and a day at a time over the last weeks
// for the grids: focus, and the phone's own use.

// GridWeeks is how many weeks the Stats grids show.
const GridWeeks = 16

// StatsDay is one day on the grids.
type StatsDay struct {
	Day       string `json:"day"` // YYYY-MM-DD
	FocusSec  int    `json:"focus_sec"`
	Pomodoros int    `json:"pomodoros"`
	TasksDone int    `json:"tasks_done"`
	PhoneSec  int    `json:"phone_sec"` // this phone's screen time
	Pickups   int    `json:"pickups"`   // this phone's, during focus
}

// StatsView is what the Stats tab shows.
type StatsView struct {
	TodayFocusSec  int    `json:"today_focus_sec"`
	GoalSec        int    `json:"goal_sec"`
	WeekFocusSec   int    `json:"week_focus_sec"` // the last 7 days, today one
	TotalFocusSec  int    `json:"total_focus_sec"`
	TotalPomodoros int    `json:"total_pomodoros"`
	TotalTasksDone int    `json:"total_tasks_done"`
	Streak         int    `json:"streak"`
	BestDay        string `json:"best_day,omitempty"` // over all time
	BestDaySec     int    `json:"best_day_sec"`
	// Days are the grids' days, oldest first: GridWeeks whole weeks,
	// Monday to Sunday, the last one this week (its days after today
	// are left out).
	Days []StatsDay `json:"days"`
	// Hours is focus by weekday (0 Monday … 6 Sunday) and hour, in
	// seconds, over the grids' weeks.
	Hours [7][24]int `json:"hours"`
}

// StatsJSON is the Stats tab's numbers, as a StatsView in JSON.
func (c *Core) StatsJSON() (string, error) {
	v, err := c.stats(time.Now())
	if err != nil {
		return "", err
	}
	return mustJSON(v), nil
}

func (c *Core) stats(now time.Time) (StatsView, error) {
	today := stats.StartOfDay(now)
	tomorrow := stats.AddDays(today, 1)
	// Back to the Monday GridWeeks-1 weeks before this week's.
	monday := stats.AddDays(today, -((int(today.Weekday())+6)%7 + 7*(GridWeeks-1)))
	r, err := c.svc.Report(monday, tomorrow)
	if err != nil {
		return StatsView{}, err
	}
	t, err := c.svc.Today()
	if err != nil {
		return StatsView{}, err
	}
	v := StatsView{GoalSec: t.GoalSec, Streak: t.Streak, Days: []StatsDay{}}
	usage, err := c.st.AppUsageBetween(monday.Format(stats.DayLayout), today.Format(stats.DayLayout))
	if err != nil {
		return StatsView{}, err
	}
	phone := map[string]int{}
	for _, u := range usage {
		phone[u.Day] += u.Seconds
	}
	pickups, err := c.ownPickupsByDay(monday, tomorrow)
	if err != nil {
		return StatsView{}, err
	}
	for i, d := range r.Days {
		day := d.Format(stats.DayLayout)
		v.Days = append(v.Days, StatsDay{Day: day, FocusSec: r.FocusSec[i], Pomodoros: r.Pomodoros[i], TasksDone: r.TasksDone[i],
			PhoneSec: phone[day], Pickups: pickups[day]})
		if i >= len(r.Days)-7 {
			v.WeekFocusSec += r.FocusSec[i]
		}
	}
	if n := len(r.FocusSec); n > 0 {
		v.TodayFocusSec = r.FocusSec[n-1]
	}
	for wd := range 7 { // the report's weekdays start on Sunday
		v.Hours[(wd+6)%7] = r.HourWeekday[wd]
	}

	// All along: from the first use (or the grids' start, if earlier).
	first := stats.StartOfDay(c.svc.FirstUse())
	if first.IsZero() || first.After(monday) {
		first = monday
	}
	all, err := c.svc.Report(first, tomorrow)
	if err != nil {
		return StatsView{}, err
	}
	v.TotalFocusSec, v.TotalPomodoros, v.TotalTasksDone = all.TotalFocusSec, all.TotalPomodoros, all.TotalTasksDone
	if all.BestDaySec > 0 {
		v.BestDay, v.BestDaySec = all.BestDay.Format(stats.DayLayout), all.BestDaySec
	}
	return v, nil
}

// ownPickupsByDay counts this phone's pickups by day in [from, to).
func (c *Core) ownPickupsByDay(from, to time.Time) (map[string]int, error) {
	rows, err := c.st.DB().Query(`SELECT date(at, 'unixepoch', 'localtime'), count(*) FROM pickups
		WHERE at >= ? AND at < ? AND device_id = (SELECT id FROM devices WHERE self = 1) GROUP BY 1`, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var day string
		var n int
		if err := rows.Scan(&day, &n); err != nil {
			return nil, err
		}
		out[day] = n
	}
	return out, rows.Err()
}
