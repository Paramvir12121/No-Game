package importer

import (
	"strings"
	"testing"

	"nogame/internal/model"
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
	if fr.StartMin != 22*60 || fr.EndMin != 120 || fr.DaysMask != 0b1111110 || !fr.Enabled || fr.ValidUntil != "2026-12-31" {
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
}
