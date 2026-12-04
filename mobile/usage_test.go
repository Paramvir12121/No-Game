package mobile

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func at(base time.Time, min int) int64 { return base.Add(time.Duration(min) * time.Minute).UnixMilli() }

// Events to spans: each app from its resume to its pause; the screen
// going off ends what's in front; an app in front when the window began
// (carried over, or only its pause seen) counts from the start; the one
// in front at the end counts to the end and is carried on.
func TestBuildSpans(t *testing.T) {
	b := time.Date(2026, 11, 29, 10, 0, 0, 0, time.Local)
	from, to := at(b, 0), at(b, 60)
	ev := func(typ, pkg string, min int) UsageEvent { return UsageEvent{T: typ, Pkg: pkg, At: at(b, min)} }

	spans, last := buildSpans([]UsageEvent{
		ev("paused", "maps", 5), // in front since before the window (first reading)
		ev("resumed", "chat", 10),
		ev("resumed", "video", 20), // chat lost the front without a pause
		ev("paused", "video", 30),
		ev("screen_off", "", 40), // nothing in front: nothing to end
		ev("resumed", "chat", 50),
		ev("resumed", "late", 61), // after the window: next time
	}, from, to, "")
	want := []span{{"maps", from, at(b, 5)}, {"chat", at(b, 10), at(b, 20)}, {"video", at(b, 20), at(b, 30)}, {"chat", at(b, 50), to}}
	if len(spans) != len(want) {
		t.Fatalf("spans %+v", spans)
	}
	for i := range want {
		if spans[i] != want[i] {
			t.Fatalf("span %d: %+v, want %+v", i, spans[i], want[i])
		}
	}
	if last != "chat" {
		t.Fatalf("in front at the end: %q", last)
	}

	// The next window: chat carried over, ended by the screen going off;
	// a pause of another app before anything else isn't the first
	// reading's case any more.
	spans, last = buildSpans([]UsageEvent{ev("paused", "maps", 65), ev("screen_off", "", 70)}, to, at(b, 120), "chat")
	if len(spans) != 1 || spans[0] != (span{"chat", to, at(b, 70)}) || last != "" {
		t.Fatalf("carried: %+v, last %q", spans, last)
	}
}

func TestSplitDays(t *testing.T) {
	b := time.Date(2026, 11, 29, 23, 30, 0, 0, time.Local)
	got := splitDays(at(b, 0), at(b, 45))
	if got["2026-11-29"] != 30*60*1000 || got["2026-11-30"] != 15*60*1000 || len(got) != 2 {
		t.Fatalf("%v", got)
	}
}

// Readings recorded: time per app per day with names; No-Game itself
// isn't counted; the home screen is named; a window read twice counts
// once; the app in front is carried into the next reading.
func TestAddUsage(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Now()
	from := c.UsageFrom()
	if from != time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).UnixMilli() {
		t.Fatalf("the first reading starts at %v", time.UnixMilli(from))
	}
	// Keep the test's minutes inside today.
	if now.Sub(time.UnixMilli(from)) < 30*time.Minute {
		t.Skip("too close to midnight")
	}
	to := from + 20*60*1000
	batch := UsageBatch{From: from, To: to, Self: "app.nogame", Home: "launcher",
		Events: []UsageEvent{
			{T: "resumed", Pkg: "com.video", At: from},
			{T: "resumed", Pkg: "app.nogame", At: from + 5*60*1000},
			{T: "resumed", Pkg: "launcher", At: from + 6*60*1000},
			{T: "resumed", Pkg: "com.video", At: from + 7*60*1000},
		},
		Labels: map[string]string{"com.video": "Video", "app.nogame": "No-Game", "launcher": "Pixel Launcher"}}
	b, _ := json.Marshal(batch)
	if err := c.AddUsage(string(b)); err != nil {
		t.Fatal(err)
	}
	if err := c.AddUsage(string(b)); err != nil { // the same window again
		t.Fatal(err)
	}
	if c.UsageFrom() != to {
		t.Fatalf("next reading from %d, want %d", c.UsageFrom(), to)
	}
	// The next window: video still in front, carried over.
	next, _ := json.Marshal(UsageBatch{From: to, To: to + 10*60*1000, Self: "app.nogame",
		Events: []UsageEvent{{T: "screen_off", At: to + 3*60*1000}}})
	if err := c.AddUsage(string(next)); err != nil {
		t.Fatal(err)
	}

	var u Usage
	js, err := c.UsageJSON(1)
	if err != nil || json.Unmarshal([]byte(js), &u) != nil {
		t.Fatalf("%q %v", js, err)
	}
	// Video: 5 + 13 + 3 = 21 min; the home screen 1 min; No-Game none.
	if u.TotalSec != 22*60 || len(u.Apps) != 2 || u.Apps[0].Label != "Video" || u.Apps[0].Sec != 21*60 ||
		u.Apps[1].Label != HomeLabel || u.Apps[1].Sec != 60 || len(u.Days) != 1 || u.Days[0].Sec != 22*60 {
		t.Fatalf("usage %+v", u)
	}

	var today Today
	js, _ = c.TodayJSON()
	json.Unmarshal([]byte(js), &today)
	if today.PhoneSec != 22*60 || today.TopApp != "Video" || today.TopAppSec != 21*60 {
		t.Fatalf("today %+v", today)
	}
}

// Home's tasks: added by quick add, ticked off and back, due dates in
// words.
func TestTasks(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.AddTask("Essay"); err != nil {
		t.Fatal(err)
	}
	list := func() []TaskItem {
		t.Helper()
		var out []TaskItem
		js, err := c.TasksJSON()
		if err != nil || json.Unmarshal([]byte(js), &out) != nil {
			t.Fatalf("%q %v", js, err)
		}
		return out
	}
	items := list()
	if len(items) != 1 || items[0].Title != "Essay" || items[0].Done {
		t.Fatalf("%+v", items)
	}
	if err := c.SetTaskDone(items[0].ID, true); err != nil || !list()[0].Done {
		t.Fatalf("ticked: %+v %v", list(), err)
	}
	if err := c.SetTaskDone(items[0].ID, false); err != nil || list()[0].Done {
		t.Fatalf("unticked: %+v %v", list(), err)
	}

	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.Local) // a Sunday
	for _, c := range []struct {
		due  time.Time
		text string
		late bool
	}{
		{now.AddDate(0, 0, -3), "3 days late", true},
		{now.AddDate(0, 0, -1), "1 day late", true},
		{now.Add(5 * time.Hour), "today", false},
		{now.AddDate(0, 0, 1), "tomorrow", false},
		{now.AddDate(0, 0, 2), "Tue", false},
		{now.AddDate(0, 0, 10), "Dec 9", false},
	} {
		if text, late := dueText(c.due, now); text != c.text || late != c.late {
			t.Errorf("%v: %q %v, want %q %v", c.due, text, late, c.text, c.late)
		}
	}
}

// Pickups are counted per phone, from a moment and for today.
func TestPickups(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	now := time.Now()
	for _, ago := range []time.Duration{2 * time.Minute, time.Minute, 50 * time.Hour} {
		if err := c.AddPickup(now.Add(-ago).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := c.PickupsSince(now.Add(-90 * time.Second).UnixMilli()); err != nil || n != 1 {
		t.Fatalf("since 90 s ago: %d %v", n, err)
	}
	var td Today
	js, _ := c.TodayJSON()
	json.Unmarshal([]byte(js), &td)
	if now.Sub(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)) > 3*time.Minute && td.Pickups != 2 {
		t.Fatalf("today %d, want 2", td.Pickups)
	}
}

// The Stats tab: today, the week and all along; the grids' days start on
// a Monday GridWeeks-1 weeks back and end today; the phone's own screen
// time and pickups on each day; focus by weekday and hour.
func TestStatsView(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	now := time.Now()
	if now.Hour() == 0 && now.Minute() < 30 {
		t.Skip("too close to midnight")
	}
	start := now.Add(-25 * time.Minute)
	res, err := c.st.DB().Exec(`INSERT INTO focus_sessions (kind, planned_sec, started_at, ended_at, actual_sec, completed)
		VALUES ('focus', 1500, ?, ?, 1500, 1)`, start.Unix(), now.Unix())
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := res.LastInsertId()
	if _, err := c.st.DB().Exec(`INSERT INTO time_entries (source, source_id, start_at, end_at, seconds) VALUES ('pomodoro', ?, ?, ?, 1500)`,
		sid, start.Unix(), now.Unix()); err != nil {
		t.Fatal(err)
	}
	today := now.Format("2006-01-02")
	c.st.AddAppUsage(today, map[string]int{"com.video": 600})
	c.AddPickup(now.UnixMilli())

	v, err := c.stats(now)
	if err != nil {
		t.Fatal(err)
	}
	if v.TodayFocusSec != 1500 || v.WeekFocusSec != 1500 || v.TotalFocusSec != 1500 || v.TotalPomodoros != 1 || v.BestDay != today {
		t.Fatalf("totals %+v", v)
	}
	wantDays := 7*(GridWeeks-1) + (int(now.Weekday())+6)%7 + 1
	if len(v.Days) != wantDays {
		t.Fatalf("%d days, want %d", len(v.Days), wantDays)
	}
	first, _ := time.ParseInLocation("2006-01-02", v.Days[0].Day, time.Local)
	last := v.Days[len(v.Days)-1]
	if first.Weekday() != time.Monday || last.Day != today || last.PhoneSec != 600 || last.Pickups != 1 || last.FocusSec != 1500 {
		t.Fatalf("days from %s, today %+v", v.Days[0].Day, last)
	}
	sum := 0
	for _, h := range v.Hours[(int(now.Weekday())+6)%7] {
		sum += h
	}
	if sum != 1500 {
		t.Fatalf("today's hours %d", sum)
	}

	if err := c.AddDailyTask("Stretch"); err != nil {
		t.Fatal(err)
	}
	var items []TaskItem
	js, _ := c.TasksJSON()
	json.Unmarshal([]byte(js), &items)
	if len(items) != 1 || !items[0].Daily {
		t.Fatalf("a daily task: %+v", items)
	}
}

// Tasks reordered by dragging: among those shown, the moved one takes its
// new place; the active task is chosen with no session running.
func TestMoveAndPickTask(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, s := range []string{"A", "B", "C"} {
		c.AddTask(s)
	}
	list := func() (titles []string, ids []string) {
		var items []FullTask
		js, _ := c.AllTasksJSON()
		json.Unmarshal([]byte(js), &items)
		for _, it := range items {
			titles = append(titles, it.Title)
			ids = append(ids, strconv.FormatInt(it.ID, 10))
		}
		return
	}
	titles, ids := list()
	if strings.Join(titles, "") != "ABC" {
		t.Fatalf("at first %v", titles)
	}
	c3, _ := strconv.ParseInt(ids[2], 10, 64)
	if err := c.MoveTask(strings.Join(ids, ","), c3, 0); err != nil {
		t.Fatal(err)
	}
	if titles, _ = list(); strings.Join(titles, "") != "CAB" {
		t.Fatalf("after moving C first: %v", titles)
	}
	if err := c.MoveTask("1,x", c3, 0); err == nil {
		t.Fatal("a bad id taken")
	}

	if err := c.Command(CmdSetTask, c3); err != nil {
		t.Fatal(err)
	}
	if tm := timerOf(t, c); tm.Phase != "idle" || tm.TaskID != c3 || tm.TaskTitle != "C" {
		t.Fatalf("the active task while idle: %+v", tm)
	}
}

// A task edited on the phone: title, priority, due date, kind, steps;
// deleted, then put back with its steps.
func TestEditTask(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.AddTask("Essay")
	var items []TaskItem
	js, _ := c.TasksJSON()
	json.Unmarshal([]byte(js), &items)
	id := items[0].ID
	detail := func() TaskDetail {
		t.Helper()
		var d TaskDetail
		js, err := c.TaskJSON(id)
		if err != nil || json.Unmarshal([]byte(js), &d) != nil {
			t.Fatalf("%q %v", js, err)
		}
		return d
	}
	due := time.Date(2026, 12, 4, 23, 59, 0, 0, time.Local).UnixMilli()
	if err := c.UpdateTask(id, "Essay draft", "two pages", 2, due, false); err != nil {
		t.Fatal(err)
	}
	if d := detail(); d.Title != "Essay draft" || d.Notes != "two pages" || d.Priority != 2 || d.DueAt != due || d.Daily {
		t.Fatalf("edited: %+v", d)
	}
	if err := c.UpdateTask(id, "Essay draft", "", 9, due, true); err != nil {
		t.Fatal(err)
	}
	if d := detail(); !d.Daily || d.Repeat != "daily" || d.DueAt != 0 || d.Priority != 3 {
		t.Fatalf("made daily: %+v", d)
	}
	if err := c.UpdateTask(id, " ", "", 0, 0, false); err == nil {
		t.Fatal("a task without a title saved")
	}
	c.AddSubtask(id, "Outline")
	c.AddSubtask(id, "Sources")
	d := detail()
	if len(d.Subtasks) != 2 {
		t.Fatalf("steps %+v", d.Subtasks)
	}
	c.SetSubtaskDone(d.Subtasks[0].ID, true, true)
	c.DeleteSubtask(d.Subtasks[1].ID)

	saved, err := c.DeleteTask(id)
	if err != nil {
		t.Fatal(err)
	}
	js, _ = c.TasksJSON()
	if json.Unmarshal([]byte(js), &items); len(items) != 0 {
		t.Fatalf("still listed: %+v", items)
	}
	if err := c.RestoreTask(saved); err != nil {
		t.Fatal(err)
	}
	var all []FullTask
	js, _ = c.AllTasksJSON()
	json.Unmarshal([]byte(js), &all)
	if len(all) != 1 || all[0].Title != "Essay draft" || len(all[0].Subtasks) != 1 || !all[0].Subtasks[0].Done || !all[0].Daily {
		t.Fatalf("put back: %+v", all)
	}
}

// The calendar lists the to-dos due that day, in time order, and not the
// ones done.
func TestCalendarDue(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.AddTask("Late one 23:00 2027-03-05")
	c.AddTask("Early one 9am 2027-03-05")
	c.AddTask("Done one 2027-03-05")
	c.AddTask("Another day 2027-03-06")
	var items []TaskItem
	js, _ := c.TasksJSON()
	json.Unmarshal([]byte(js), &items)
	for _, it := range items {
		if it.Title == "Done one" {
			c.SetTaskDone(it.ID, true)
		}
	}
	var day CalDay
	js, _ = c.CalendarJSON("2027-03-05")
	json.Unmarshal([]byte(js), &day)
	if len(day.Due) != 2 || day.Due[0].Title != "Early one" || day.Due[1].Title != "Late one" {
		t.Fatalf("due: %s", js)
	}
}
