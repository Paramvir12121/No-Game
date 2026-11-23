package stats

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

func newStore(t *testing.T) *store.Store {
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestDistributeAcrossMidnight(t *testing.T) {
	start := time.Date(2026, 10, 6, 23, 30, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	days := map[string]int{}
	Distribute(start, end, 3600, func(h time.Time, s int) { days[h.Format(DayLayout)] += s })
	if days["2026-10-06"] != 1800 || days["2026-10-07"] != 1800 {
		t.Fatalf("got %v", days)
	}
	// Paused entry: 25 min worked over 40 min wall time keeps the total.
	total := 0
	Distribute(start, start.Add(40*time.Minute), 1500, func(_ time.Time, s int) { total += s })
	if total != 1500 {
		t.Fatalf("total %d", total)
	}
}

func TestComputeReport(t *testing.T) {
	s := newStore(t)
	// Local time, as in the app: reports group by the computer's local
	// hours and days (the database stores instants).
	loc := time.Local
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, loc)
	task, _ := s.SaveTask(model.Task{Title: "Vocab", EstimatePomos: 4})
	// Done and missed tasks come from the task history.
	s.AddTaskLog(model.TaskLogEntry{TaskID: task.ID, Title: "Done", Day: "2026-10-06", Status: model.LogDone, At: day.Add(10 * time.Hour)})
	s.AddTaskLog(model.TaskLogEntry{Title: "Stretch", Daily: true, Day: "2026-10-06", Status: model.LogMissed, At: day.Add(23 * time.Hour)})
	s.AddTaskLog(model.TaskLogEntry{Title: "Other day", Day: "2026-10-07", Status: model.LogDone, At: day.Add(30 * time.Hour)})

	f, _ := s.StartFocusSession(model.FocusSession{TaskID: task.ID, Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: day.Add(9 * time.Hour)})
	f.EndedAt, f.ActualSec, f.Completed = day.Add(9*time.Hour+25*time.Minute), 1500, true
	s.FinishFocusSession(f)
	s.StartTimeEntry(model.TimeEntry{TaskID: task.ID, Source: model.EntryPomodoro, SourceID: f.ID, Start: day.Add(9 * time.Hour), End: day.Add(9*time.Hour + 25*time.Minute), Seconds: 1500})

	g, _ := s.StartFocusSession(model.FocusSession{Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: day.Add(14 * time.Hour)})
	g.EndedAt, g.ActualSec, g.InterruptReason = day.Add(14*time.Hour+10*time.Minute), 600, "phone"
	s.FinishFocusSession(g)
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryPomodoro, Start: day.Add(14 * time.Hour), End: day.Add(14*time.Hour + 10*time.Minute), Seconds: 600})

	s.StartTimeEntry(model.TimeEntry{Source: model.EntrySchedule, SourceID: 1, Start: day.Add(8 * time.Hour), End: day.Add(12 * time.Hour), Seconds: 4 * 3600})
	s.RecordBlockEvent(model.BlockEvent{At: day.Add(9 * time.Hour), Exe: "steam.exe", PID: 1, ProcCreatedAt: day, Action: model.ActionTerminate, Source: model.SourceSchedule, SourceID: 1, OK: true})
	s.SetAppCategory("code.exe", model.CategoryProductive)
	s.AddAppUsage("2026-10-06", map[string]int{"code.exe": 3000, "steam.exe": 60})

	// Live running manual entry: 5 minutes so far.
	now := day.Add(20 * time.Hour)
	extra := []model.TimeEntry{{Source: model.EntryManual, Start: now.Add(-5 * time.Minute)}}
	r, err := Compute(s, day, AddDays(day, 1), now, extra)
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalFocusSec != 1500+600+300 || r.ScheduledSec[0] != 4*3600 {
		t.Fatalf("focus %d scheduled %v", r.TotalFocusSec, r.ScheduledSec)
	}
	if r.TotalPomodoros != 1 || r.FocusPhases != 2 || r.CompletionRate != 0.5 {
		t.Fatalf("pomodoros %d phases %d rate %v", r.TotalPomodoros, r.FocusPhases, r.CompletionRate)
	}
	if r.TotalTasksDone != 1 || r.TotalMissed != 1 || r.TotalBlocks != 1 || r.BlocksByApp[0].Name != "steam.exe" {
		t.Fatalf("tasks %d missed %d blocks %d", r.TotalTasksDone, r.TotalMissed, r.TotalBlocks)
	}
	if len(r.Interruptions) != 1 || r.Interruptions[0].Name != "phone" {
		t.Fatalf("interruptions %+v", r.Interruptions)
	}
	if len(r.ByTask) != 1 || r.ByTask[0].Pomodoros != 1 || r.ByTask[0].EstimatePomos != 4 {
		t.Fatalf("by task %+v", r.ByTask)
	}
	if r.HourWeekday[time.Tuesday][9] != 1500 {
		t.Fatalf("heatmap 9h = %d", r.HourWeekday[time.Tuesday][9])
	}
	if r.Usage[0].Productive != 3000 || r.Usage[0].Neutral != 60 {
		t.Fatalf("usage %+v", r.Usage[0])
	}
	if r.BlocksBySource[0].Name != "Deleted schedule" {
		t.Fatalf("by source %+v", r.BlocksBySource)
	}

	var buf bytes.Buffer
	if err := ExportTimeEntriesCSV(&buf, s, day, AddDays(day, 1), now); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(buf.String(), "\n"); lines != 4 || !strings.Contains(buf.String(), "pomodoro,Vocab") {
		t.Fatalf("csv:\n%s", buf.String())
	}
	buf.Reset()
	ExportFocusSessionsCSV(&buf, s, day, AddDays(day, 1))
	if !strings.Contains(buf.String(), "phone") {
		t.Fatalf("csv:\n%s", buf.String())
	}
}

func TestEmptyRangeAndStreak(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 10, 6, 15, 0, 0, 0, time.Local)
	r, err := Compute(s, now, now, now, nil)
	if err != nil || len(r.Days) != 0 {
		t.Fatalf("empty range: %v %v", r, err)
	}
	for _, back := range []int{1, 2, 3, 5, 6} { // 3-day run ending yesterday, older 2-day run
		d := StartOfDay(AddDays(now, -back)).Add(10 * time.Hour)
		s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: d, End: d.Add(30 * time.Minute), Seconds: 1800})
	}
	cur, longest, err := Streak(s, now, 25*60, nil)
	if err != nil || cur != 3 || longest != 3 {
		t.Fatalf("streak cur=%d longest=%d err=%v", cur, longest, err)
	}
	// Today qualifying extends it.
	cur, _, _ = Streak(s, now, 25*60, []model.TimeEntry{{Source: model.EntryManual, Start: now.Add(-time.Hour), End: now, Seconds: 3600}})
	if cur != 4 {
		t.Fatalf("with today cur=%d", cur)
	}
	if FormatDuration(3900) != "1h 05m" || FormatDuration(1500) != "25m" || FormatDuration(5) != "5s" || FormatDuration(0) != "0m" {
		t.Fatal("FormatDuration")
	}
}

// Browser time on a categorised website counts by the site's category, the
// rest (other sites included) by the browser's; productive time adds up apps
// and sites.
func TestProductiveTimeWithWebsites(t *testing.T) {
	s := newStore(t)
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local)
	d := day.Format(DayLayout)
	s.AddAppUsage(d, map[string]int{"chrome.exe": 3600, "code.exe": 600})
	s.AddSiteUsage(d, map[string]int{"github.com": 1800, "youtube.com": 1200, "other.example": 300})
	s.SetAppCategory("code.exe", model.CategoryProductive)
	s.SetSiteCategory("github.com", model.CategoryProductive)
	s.SetSiteCategory("youtube.com", model.CategoryDistracting)

	r, err := Compute(s, day, AddDays(day, 1), day.Add(20*time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	u := r.Usage[0]
	// chrome.exe's 3600 s: 3000 on categorised sites, 600 elsewhere (on
	// other.example or no site), neutral like chrome.exe.
	if u.Productive != 2400 || u.Distracting != 1200 || u.Neutral != 600 {
		t.Fatalf("usage %+v", u)
	}
	if r.TotalProductiveSec != 2400 || r.AvgProductivePerDay != 2400 || !r.BestProductiveDay.Equal(day) {
		t.Fatalf("productive %d avg %d best %v", r.TotalProductiveSec, r.AvgProductivePerDay, r.BestProductiveDay)
	}
	// A browser marked productive keeps its category on uncategorised
	// sites.
	s.SetAppCategory("chrome.exe", model.CategoryProductive)
	r, _ = Compute(s, day, AddDays(day, 1), day.Add(20*time.Hour), nil)
	if u := r.Usage[0]; u.Productive != 1800+600+600 || u.Distracting != 1200 || u.Neutral != 0 {
		t.Fatalf("productive browser %+v", u)
	}
	s.SetAppCategory("chrome.exe", model.CategoryNeutral)
	// Websites tracked without app tracking still count.
	s.DeleteAllAppUsage()
	r, _ = Compute(s, day, AddDays(day, 1), day.Add(20*time.Hour), nil)
	if u := r.Usage[0]; u.Productive != 1800 || u.Distracting != 1200 || u.Neutral != 300 {
		t.Fatalf("sites only %+v", u)
	}
}

// Exported text that a spreadsheet would run as a formula is kept as text,
// and a running entry has its seconds so far.
func TestCSVExportIsSafe(t *testing.T) {
	s := newStore(t)
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local)
	evil := `=HYPERLINK("http://evil.example","x")`
	task, _ := s.SaveTask(model.Task{Title: evil})
	s.StartTimeEntry(model.TimeEntry{TaskID: task.ID, Source: model.EntryManual, Start: day.Add(9 * time.Hour), End: day.Add(10 * time.Hour), Seconds: 3600})
	s.StartTimeEntry(model.TimeEntry{TaskID: task.ID, Source: model.EntryManual, Start: day.Add(11 * time.Hour)}) // running
	var buf bytes.Buffer
	if err := ExportTimeEntriesCSV(&buf, s, day, AddDays(day, 1), day.Add(11*time.Hour+10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, `,"=HYPERLINK(`) || strings.Contains(out, ",=HYPERLINK(") || !strings.Contains(out, `"'=HYPERLINK(`) {
		t.Fatalf("formula exported unescaped:\n%s", out)
	}
	if !strings.Contains(out, ",,600,manual,") {
		t.Fatalf("running entry should have its 600 s so far:\n%s", out)
	}
	f, _ := s.StartFocusSession(model.FocusSession{TaskID: task.ID, Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: day.Add(14 * time.Hour)})
	f.EndedAt, f.ActualSec, f.InterruptReason = day.Add(14*time.Hour+10*time.Minute), 600, "@SUM(A1:A9)"
	s.FinishFocusSession(f)
	buf.Reset()
	if err := ExportFocusSessionsCSV(&buf, s, day, AddDays(day, 1)); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); !strings.Contains(out, ",'@SUM(A1:A9),") || !strings.Contains(out, `"'=HYPERLINK(`) {
		t.Fatalf("formula exported unescaped:\n%s", out)
	}
	for in, want := range map[string]string{"-1": "'-1", "+x": "'+x", "\tx": "'\tx", "a=b": "a=b", "": ""} {
		if got := cell(in); got != want {
			t.Errorf("cell(%q) = %q, want %q", in, got, want)
		}
	}
}

// In zones where summer time starts at midnight (America/Santiago on
// Sunday 6 September 2026: 00:00 becomes 01:00), that day starts at 01:00
// and days are still one per date.
func TestDaysWhereMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	old := time.Local
	time.Local = loc
	defer func() { time.Local = old }()

	now := time.Date(2026, 9, 6, 12, 0, 0, 0, loc)
	start := StartOfDay(now)
	if start.Format("2006-01-02 15:04") != "2026-09-06 01:00" || !start.Equal(time.Date(2026, 9, 6, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("StartOfDay(%v) = %v", now, start)
	}
	if got := StartOfDay(time.Date(2026, 9, 5, 23, 30, 0, 0, loc)); got.Format("2006-01-02 15:04") != "2026-09-05 00:00" {
		t.Errorf("StartOfDay of Saturday = %v", got)
	}
	sat := time.Date(2026, 9, 5, 0, 0, 0, 0, loc)
	if got := AddDays(sat, 1); !got.Equal(start) {
		t.Errorf("AddDays(Saturday, 1) = %v, want %v", got, start)
	}
	if got := AddDays(start, 1); got.Format("2006-01-02 15:04") != "2026-09-07 00:00" {
		t.Errorf("AddDays(Sunday, 1) = %v", got)
	}
	if got := AddDays(start, -1); !got.Equal(sat) {
		t.Errorf("AddDays(Sunday, -1) = %v", got)
	}
	if got := AddDays(time.Date(2026, 9, 5, 0, 30, 0, 0, loc), 1); got.Format("2006-01-02 15:04") != "2026-09-06 01:30" {
		t.Errorf("00:30 the next day = %v, want 01:30 (00:30 is skipped)", got)
	}
	if got := AddDays(time.Date(2026, 9, 5, 15, 0, 0, 0, loc), 2); got.Format("2006-01-02 15:04") != "2026-09-07 15:00" {
		t.Errorf("AddDays keeps the time: %v", got)
	}
	if got, _ := ParseDay("2026-09-06", loc); !got.Equal(start) {
		t.Errorf("ParseDay = %v", got)
	}
	for i := -40; i <= 40; i++ { // one day per date, every date, all year round
		d := AddDays(sat, i)
		if want := time.Date(2026, 9, 5+i, 12, 0, 0, 0, loc).Format(DayLayout); d.Format(DayLayout) != want || !d.Equal(StartOfDay(d)) {
			t.Errorf("AddDays(Saturday, %d) = %v, want the start of %s", i, d, want)
		}
	}

	s := newStore(t)
	satAt, sunAt := time.Date(2026, 9, 5, 10, 0, 0, 0, loc), time.Date(2026, 9, 6, 10, 0, 0, 0, loc)
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: satAt, End: satAt.Add(time.Hour), Seconds: 3600})
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: sunAt, End: sunAt.Add(30 * time.Minute), Seconds: 1800})
	r, err := Compute(s, start, AddDays(start, 1), now, nil) // what Today does
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalFocusSec != 1800 || len(r.Days) != 1 {
		t.Errorf("Sunday shows %d s over %v, want Sunday's 1800", r.TotalFocusSec, r.Days)
	}
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, loc)
	r, _ = Compute(s, from, AddDays(from, 10), now, nil)
	if len(r.Days) != 10 || r.FocusSec[4] != 3600 || r.FocusSec[5] != 1800 {
		t.Errorf("10 days: %v, focus %v", r.Days, r.FocusSec)
	}
}

// Overlapping time counts once: a manual timer running during a Pomodoro,
// "Add time" over recorded time, two schedules at once.
func TestOverlappingTimeCountsOnce(t *testing.T) {
	s := newStore(t)
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	essay, _ := s.SaveTask(model.Task{Title: "Essay"})
	vocab, _ := s.SaveTask(model.Task{Title: "Vocab"})
	// 9:00–10:00 manual on Essay, a Pomodoro 9:30–9:55 on Vocab inside it.
	s.StartTimeEntry(model.TimeEntry{TaskID: essay.ID, Source: model.EntryManual, Start: at(9, 0), End: at(10, 0), Seconds: 3600})
	s.StartTimeEntry(model.TimeEntry{TaskID: vocab.ID, Source: model.EntryPomodoro, Start: at(9, 30), End: at(9, 55), Seconds: 1500})
	// 14:00–14:40 Pomodoro paused 15 min (25 min worked), then "Add time"
	// 14:30–15:00.
	s.StartTimeEntry(model.TimeEntry{TaskID: vocab.ID, Source: model.EntryPomodoro, Start: at(14, 0), End: at(14, 40), Seconds: 1500})
	s.StartTimeEntry(model.TimeEntry{TaskID: essay.ID, Source: model.EntryManual, Start: at(14, 30), End: at(15, 0), Seconds: 1800})
	// Two schedules: 8:00–12:00 and 11:00–13:00.
	s.StartTimeEntry(model.TimeEntry{Source: model.EntrySchedule, SourceID: 1, Start: at(8, 0), End: at(12, 0), Seconds: 4 * 3600})
	s.StartTimeEntry(model.TimeEntry{Source: model.EntrySchedule, SourceID: 2, Start: at(11, 0), End: at(13, 0), Seconds: 2 * 3600})
	r, err := Compute(s, day, AddDays(day, 1), at(20, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 9–10: 3600. 14:00–14:30 at the Pomodoro's 25/40 rate (1125 s), then
	// 14:30–15:00 the manual entry (1800 s; it worked all of it).
	if want := 3600 + 1125 + 1800; r.TotalFocusSec != want {
		t.Errorf("focus %d s, want %d", r.TotalFocusSec, want)
	}
	if h := r.HourWeekday[time.Tuesday][9]; h != 3600 {
		t.Errorf("9:00 hour has %d s", h)
	}
	if r.ScheduledSec[0] != 5*3600 {
		t.Errorf("scheduled %d s, want 5 h", r.ScheduledSec[0])
	}
	got := map[string]int{}
	for _, ts := range r.ByTask {
		got[ts.Title] = ts.Seconds
	}
	if got["Essay"]+got["Vocab"] != r.TotalFocusSec || got["Vocab"] != 1125 {
		t.Errorf("by task %v, total %d", got, r.TotalFocusSec)
	}
}

func TestFlatten(t *testing.T) {
	t0 := time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)
	m := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	// Apart: unchanged, seconds exact.
	out := flatten([]span{{m(0), m(40), 1500, 1}, {m(50), m(60), 600, 2}})
	if len(out) != 2 || out[0].secs != 1500 || out[1].secs != 600 {
		t.Fatalf("%+v", out)
	}
	// Same rate: the earlier keeps the overlap; a span inside another
	// splits nothing off.
	out = flatten([]span{{m(10), m(20), 600, 2}, {m(0), m(60), 3600, 1}})
	if len(out) != 1 || out[0].taskID != 1 || out[0].secs != 3600 {
		t.Fatalf("%+v", out)
	}
	// A full-rate span inside a slower one splits it in three, the shares
	// adding up to what each worked outside the overlap.
	out = flatten([]span{{m(0), m(60), 1800, 1}, {m(20), m(30), 600, 2}})
	sum := 0
	for _, sp := range out {
		sum += sp.secs
	}
	if len(out) != 3 || out[1].taskID != 2 || sum != 1500+600 {
		t.Fatalf("%+v", out)
	}
}

// oldStreak is how Streak used to count: a full report over the year.
func oldStreak(src Source, now time.Time, minSec int, extra []model.TimeEntry) (current, longest int, err error) {
	to := AddDays(StartOfDay(now), 1)
	r, err := Compute(src, AddDays(to, -366), to, now, extra)
	if err != nil {
		return 0, 0, err
	}
	run := 0
	for _, s := range r.FocusSec {
		if s >= minSec {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	i := len(r.FocusSec) - 1
	if i >= 0 && r.FocusSec[i] < minSec {
		i--
	}
	for ; i >= 0 && r.FocusSec[i] >= minSec; i-- {
		current++
	}
	return current, longest, nil
}

// Streak reads only the focus time but counts it as the full report did:
// overlaps once, entries across midnight split, running and live entries
// up to now, schedules not at all, in zones with summer time too.
func TestStreakMatchesReport(t *testing.T) {
	for _, zone := range []string{"Local", "Europe/London", "America/Santiago"} {
		loc := time.Local
		if zone != "Local" {
			l, err := time.LoadLocation(zone)
			if err != nil {
				t.Log(err)
				continue
			}
			loc = l
		}
		old := time.Local
		time.Local = loc // the store returns times in Local, as in the app
		for seed := int64(1); seed <= 12; seed++ {
			rng := rand.New(rand.NewSource(seed))
			s := newStore(t)
			// Around the clock changes: London on 25 October, Santiago on
			// 6 September (midnight skipped).
			now := time.Date(2026, 11, 2, 0, 0, 0, 0, loc)
			if zone == "America/Santiago" {
				now = time.Date(2026, 9, 20, 0, 0, 0, 0, loc)
			}
			now = now.Add(time.Duration(rng.Intn(24*60)) * time.Minute)
			for i := 0; i < 80; i++ {
				start := now.Add(-time.Duration(rng.Intn(40*24*60)) * time.Minute)
				wall := time.Duration(5+rng.Intn(150)) * time.Minute
				if rng.Intn(15) == 0 {
					wall = time.Duration(10+rng.Intn(20)) * time.Hour // well past midnight
				}
				end := start.Add(wall)
				if end.After(now) {
					continue
				}
				secs := int(wall.Seconds())
				if rng.Intn(3) == 0 { // paused
					secs = secs * (30 + rng.Intn(70)) / 100
				}
				src := []model.EntrySource{model.EntryPomodoro, model.EntryManual, model.EntrySchedule}[rng.Intn(3)]
				s.StartTimeEntry(model.TimeEntry{Source: src, Start: start, End: end, Seconds: secs})
			}
			// One that started a year ago and one running from before
			// midnight (the manual timer).
			s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: AddDays(now, -366).Add(-time.Hour), End: AddDays(now, -365), Seconds: 3600})
			s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: StartOfDay(now).Add(-time.Duration(1+rng.Intn(90)) * time.Minute)})
			var extra []model.TimeEntry
			if seed%2 == 0 { // the running Pomodoro stretch
				extra = []model.TimeEntry{{Source: model.EntryPomodoro, Start: now.Add(-20 * time.Minute), End: now, Seconds: 1200}}
			}
			for _, minMin := range []int{1, 25, 60, 120, 240} {
				c1, l1, err1 := Streak(s, now, minMin*60, extra)
				c2, l2, err2 := oldStreak(s, now, minMin*60, extra)
				if err1 != nil || err2 != nil || c1 != c2 || l1 != l2 {
					t.Errorf("%s seed %d min %d: streak %d/%d (%v), report %d/%d (%v)", zone, seed, minMin, c1, l1, err1, c2, l2, err2)
				}
			}
		}
		time.Local = old
	}
}

// A day counts once its merged focus reaches the minimum: overlapping
// entries don't add up, and time after midnight counts for the next day.
func TestStreakCountsLikeStats(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 10, 8, 15, 0, 0, 0, time.Local)
	yday := StartOfDay(AddDays(now, -1))
	// Yesterday: 20 min manual with a Pomodoro inside it: 20 min, not 40.
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: yday.Add(10 * time.Hour), End: yday.Add(10*time.Hour + 20*time.Minute), Seconds: 1200})
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryPomodoro, Start: yday.Add(10 * time.Hour), End: yday.Add(10*time.Hour + 20*time.Minute), Seconds: 1200})
	// The day before: 23:40–00:20, 20 min on it and 20 min yesterday.
	before := StartOfDay(AddDays(now, -2))
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: before.Add(23*time.Hour + 40*time.Minute), End: before.Add(24*time.Hour + 20*time.Minute), Seconds: 2400})
	// A schedule is not focus.
	s.StartTimeEntry(model.TimeEntry{Source: model.EntrySchedule, Start: yday.Add(12 * time.Hour), End: yday.Add(14 * time.Hour), Seconds: 7200})
	if cur, longest, _ := Streak(s, now, 41*60, nil); cur != 0 || longest != 0 {
		t.Fatalf("41 min: cur=%d longest=%d, want none (yesterday has 40 min)", cur, longest)
	}
	if cur, longest, _ := Streak(s, now, 40*60, nil); cur != 1 || longest != 1 {
		t.Fatalf("40 min: cur=%d longest=%d, want yesterday", cur, longest)
	}
	if cur, longest, _ := Streak(s, now, 20*60, nil); cur != 2 || longest != 2 {
		t.Fatalf("20 min: cur=%d longest=%d, want yesterday and the day before", cur, longest)
	}
	// Today, 25 min live: counts once reached.
	live := []model.TimeEntry{{Source: model.EntryPomodoro, Start: now.Add(-25 * time.Minute), End: now, Seconds: 1500}}
	if cur, _, _ := Streak(s, now, 20*60, live); cur != 3 {
		t.Fatalf("with today's live Pomodoro cur=%d, want 3", cur)
	}
}

// Averages divide by the days on or after the first use, or from an
// earlier day with something recorded, and never by less than one.
func TestAverageSince(t *testing.T) {
	s := newStore(t)
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)
	at := func(d, h int) time.Time { return AddDays(from, d).Add(time.Duration(h) * time.Hour) }
	s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: at(8, 9), End: at(8, 10), Seconds: 3600})
	s.AddAppUsage(AddDays(from, 9).Format(DayLayout), map[string]int{"code.exe": 600})
	s.SetAppCategory("code.exe", model.CategoryProductive)
	report := func(first time.Time) *Report {
		r, err := Compute(s, from, AddDays(from, 10), at(9, 20), nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.AvgDays != 10 || r.AvgFocusPerDay != 360 {
			t.Fatalf("whole range: %d s over %d days", r.AvgFocusPerDay, r.AvgDays)
		}
		r.AverageSince(first)
		return r
	}
	for _, c := range []struct {
		name  string
		first time.Time
		days  int
	}{
		{"started in the range", at(7, 15), 3},
		{"started at midnight", AddDays(from, 7), 3},
		{"started before the range", at(-30, 12), 10},
		{"started today", at(9, 12), 2}, // day 8 has time recorded before it
		{"not known", time.Time{}, 10},
	} {
		r := report(c.first)
		if r.AvgDays != c.days || r.AvgFocusPerDay != 3600/c.days || r.AvgProductivePerDay != 600/c.days {
			t.Errorf("%s: focus %d, productive %d over %d days, want %d days", c.name, r.AvgFocusPerDay, r.AvgProductivePerDay, r.AvgDays, c.days)
		}
	}
	// After the last day: one day, not none.
	r, _ := Compute(newStore(t), from, AddDays(from, 10), at(9, 20), nil)
	if r.AverageSince(AddDays(from, 20)); r.AvgDays != 1 {
		t.Errorf("first use after the range: over %d days", r.AvgDays)
	}
}

// A site without its own category takes its nearest parent domain's, never
// a public suffix's; its own wins.
func TestSiteCategoryInheritance(t *testing.T) {
	cats := map[string]model.Category{
		"youtube.com":   model.CategoryDistracting,
		"m.youtube.com": model.CategoryNeutral,
		"bbc.co.uk":     model.CategoryProductive,
		"co.uk":         model.CategoryDistracting,
		"com":           model.CategoryDistracting,
		"github.io":     model.CategoryDistracting,
	}
	for site, want := range map[string]string{
		"youtube.com":         "distracting youtube.com",
		"music.youtube.com":   "distracting youtube.com",
		"a.b.youtube.com":     "distracting youtube.com",
		"m.youtube.com":       "neutral m.youtube.com", // its own
		"x.m.youtube.com":     "neutral m.youtube.com", // the nearest
		"news.bbc.co.uk":      "productive bbc.co.uk",
		"example.co.uk":       " ", // co.uk is a suffix
		"example.com":         " ",
		"someone.github.io":   " ",
		"notyoutube.com":      " ",
		"youtube.com.example": " ",
	} {
		c, from, ok := SiteCategory(cats, site)
		if got := string(c) + " " + from; got != want || ok != (want != " ") {
			t.Errorf("%s: %q (ok %v), want %q", site, got, ok, want)
		}
	}

	// Stats count it so.
	s := newStore(t)
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local)
	s.AddSiteUsage(day.Format(DayLayout), map[string]int{"music.youtube.com": 600, "m.youtube.com": 300, "docs.github.com": 900})
	s.SetSiteCategory("youtube.com", model.CategoryDistracting)
	s.SetSiteCategory("m.youtube.com", model.CategoryNeutral)
	s.SetSiteCategory("github.com", model.CategoryProductive)
	r, err := Compute(s, day, AddDays(day, 1), day.Add(20*time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	if u := r.Usage[0]; u.Distracting != 600 || u.Neutral != 300 || u.Productive != 900 {
		t.Fatalf("usage %+v", u)
	}
}
