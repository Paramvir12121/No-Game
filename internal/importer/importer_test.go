package importer

import (
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/schedule"
	"nogame/internal/store"
)

// Shape copied from No-Game-Python's data/config.json.
const pyJSON = `{
  "settings": {"app": {"timezone": "America/Toronto"}, "version": "1.0.0",
    "enforcement": {"require_password_for_override": true, "override_password": 1234}},
  "schedules": [
    {"id": "schedule-1", "title": "Étudie Français", "active": "true", "startTime": "22:00:00", "endTime": "02:00:00",
     "startRecur": null, "endRecur": "2026-12-31", "blockMethod": "terminate", "priority": 4, "backgroundColor": "#bd4759",
     "daysOfWeek": [1,2,3,4,5,6], "blockedApps": ["steam.exe", "Roblox.exe", "explorer.exe"]},
    {"id": "schedule-2", "title": "Test", "active": "false", "startTime": "01:00", "endTime": "17:00",
     "blockMethod": "minimize", "daysOfWeek": [0,6], "blockedApps": ["Roblox.exe", "STEAM.exe"]},
    {"id": "schedule-3", "title": "Broken", "startTime": "nope", "endTime": "17:00", "daysOfWeek": [0]}
  ]
}`

func TestImport(t *testing.T) {
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := Import(strings.NewReader(pyJSON), s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Schedules != 2 || res.Lists != 1 || res.SkippedApps != 1 || len(res.Warnings) != 2 {
		t.Fatalf("result %+v", res)
	}
	scheds, _ := s.Schedules()
	byTitle := map[string]model.Schedule{}
	for _, sc := range scheds {
		byTitle[sc.Title] = sc
	}
	fr := byTitle["Étudie Français"]
	if fr.StartMin != 22*60 || fr.EndMin != 120 || fr.DaysMask != 0b1111110 || !fr.Enabled || fr.ValidUntil != "2026-12-30" {
		t.Fatalf("schedule %+v", fr)
	}
	test := byTitle["Test"]
	if test.Enabled || test.Action != model.ActionMinimize || test.BlockListID != fr.BlockListID {
		t.Fatalf("same app set should share a list, disabled flag kept: %+v", test)
	}
	// The password is handed back, not saved: the service saves it with the
	// same checks as Settings.
	if res.Password != "1234" || !res.RequirePassword {
		t.Fatalf("password %+v", res)
	}
	if st, _ := s.Settings(); st.Password != "" {
		t.Fatalf("Import must not save the password itself: %+v", st)
	}
	if _, err := Import(strings.NewReader("not json"), s); err == nil {
		t.Fatal("expected error")
	}
	// Importing the same file again adds nothing.
	res, err = Import(strings.NewReader(pyJSON), s)
	if err != nil {
		t.Fatal(err)
	}
	lists, _ := s.BlockLists()
	again, _ := s.Schedules()
	if res.Schedules != 0 || res.Lists != 0 || len(again) != len(scheds) || len(lists) != 1 {
		t.Fatalf("re-import duplicated: %+v, %d schedules, %d lists", res, len(again), len(lists))
	}
}

// FullCalendar writes a block that runs to midnight as "24:00" (or
// "24:00:00"); it ends at the end of the day instead of being skipped.
func TestImportEndTime2400(t *testing.T) {
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := Import(strings.NewReader(`{"schedules":[
		{"title":"Evening","startTime":"18:00","endTime":"24:00:00","daysOfWeek":[1,2,3,4,5],"blockedApps":["steam.exe"]},
		{"title":"All day","startTime":"00:00","endTime":"24:00","daysOfWeek":[6],"blockedApps":["steam.exe"]}]}`), s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Schedules != 2 {
		t.Fatalf("schedules ending at 24:00 not imported: %+v", res)
	}
	scheds, _ := s.Schedules()
	for _, sc := range scheds {
		mon := time.Date(2026, 10, 5, 12, 0, 0, 0, time.Local) // a Monday
		if sc.Title == "All day" {
			mon = mon.AddDate(0, 0, 5)
		}
		w, ok := schedule.Occurrence(sc, mon)
		y, m, d := mon.Date()
		if !ok || !w.End.Equal(time.Date(y, m, d+1, 0, 0, 0, 0, time.Local)) {
			t.Errorf("%s: window %v %v, want it to end at midnight", sc.Title, w, ok)
		}
	}
}

// endRecur is exclusive (FullCalendar) and may be a UTC timestamp; the last
// day the schedule runs is the day before it, in local time.
func TestImportRecurDates(t *testing.T) {
	old := time.Local
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Skip(err)
	}
	time.Local = loc
	defer func() { time.Local = old }()
	str := func(s string) *string { return &s }
	cases := []struct {
		in        *string
		exclusive bool
		want      string
	}{
		{nil, true, ""},
		{str("2026-12-31"), true, "2026-12-30"},
		{str("2026-12-31"), false, "2026-12-31"},
		{str("2026-12-31T05:00:00.000Z"), true, "2026-12-30"}, // local midnight on the 31st
		{str("2026-12-31T05:00:00Z"), false, "2026-12-31"},
		{str("2026-12-31T00:00:00"), true, "2026-12-30"},
		{str("garbage"), true, ""},
	}
	for i, c := range cases {
		if got := recurDate(c.in, c.exclusive); got != c.want {
			t.Errorf("case %d: recurDate = %q, want %q", i, got, c.want)
		}
	}
}
