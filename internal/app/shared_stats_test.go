package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// The shared stats cases (testdata/stats_cases.json) are No-Game's Stats as
// it publishes them for Voxel Study (sharedstats.go), worked out from rows put
// in the tables. Voxel Study works the same stats out itself (its
// docs/standalone-plan.md, step 5a: src-tauri/src/shared_stats.rs), from a copy
// of these cases pinned by the .sum, and must publish exactly what is
// expected here. Change them in both repositories together. With
// UPDATE_STATS_CASES=1 the expected stats are written from what No-Game works
// out, to be checked by eye.
//
// Rows are given by table, a row by its columns; a string that is a moment
// (2026-10-26T09:00:00Z) is written as unix seconds. The tables named in
// statsTables are emptied first (a device of this computer's own is kept).
// Days whose figures are all 0 are left out of the expected stats (and of
// what is compared), to keep the file small.

type statsCase struct {
	Name string `json:"name"`
	// The first use, unix seconds (0: not saved, worked out from the records).
	FirstUse int64 `json:"first_use,omitempty"`
	// No-Game's settings JSON keys to set (streak_min_min), and the UI
	// preferences ("stats.phone": the phone's use shown in Stats).
	Settings map[string]json.RawMessage  `json:"settings,omitempty"`
	Prefs    map[string]json.RawMessage  `json:"prefs,omitempty"`
	Rows     map[string][]map[string]any `json:"rows"`
	Expect   json.RawMessage             `json:"expect"`
	// What the Blocking panel suggests adding (its step 5b): the apps and
	// websites most used lately, as No-Game publishes them in "blocking".
	Suggest json.RawMessage `json:"suggest"`
}

type statsCases struct {
	Zone  string      `json:"zone"`
	Now   string      `json:"now"`
	Cases []statsCase `json:"cases"`
}

const statsCasesPath = "testdata/stats_cases.json"

// statsTables are what the stats read, emptied before each case.
var statsTables = []string{"subtasks", "task_log", "tasks", "time_entries", "focus_sessions", "block_events", "app_usage", "site_usage", "site_categories", "apps",
	"schedule_exceptions", "schedules", "break_returns", "device_app_usage", "pickups"}

var momentRe = regexp.MustCompile(`^\d{4}-\d\d-\d\dT`)

func TestSharedStatsCases(t *testing.T) {
	raw, err := os.ReadFile(statsCasesPath)
	if err != nil {
		t.Fatal(err)
	}
	update := os.Getenv("UPDATE_STATS_CASES") == "1"
	if !update {
		sum, err := os.ReadFile(statsCasesPath + ".sum")
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(strings.ReplaceAll(string(raw), "\r\n", "\n")))
		if got, want := hex.EncodeToString(h[:]), strings.Fields(string(sum))[0]; got != want {
			t.Fatalf("stats_cases.json changed without its .sum (%s, want %s): change both, and Voxel Study's copy", got, want)
		}
	}
	var cs statsCases
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(cs.Zone)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })
	now, err := time.Parse(time.RFC3339, cs.Now)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cs.Cases {
		c := &cs.Cases[i]
		t.Run(c.Name, func(t *testing.T) {
			stats, suggest := runStatsCase(t, now.In(loc), c)
			got := withoutEmptyDays(t, stats)
			if update {
				c.Expect, c.Suggest = got, suggest
				return
			}
			if a, b := indentJSON(t, got), indentJSON(t, c.Expect); a != b {
				t.Errorf("No-Game publishes\n%s\nthe case says\n%s", a, b)
			}
			if a, b := indentJSON(t, suggest), indentJSON(t, c.Suggest); a != b {
				t.Errorf("No-Game suggests\n%s\nthe case says\n%s", a, b)
			}
		})
	}
	if update {
		out, err := json.MarshalIndent(cs, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, '\n')
		if err := os.WriteFile(statsCasesPath, out, 0o644); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(out)
		if err := os.WriteFile(statsCasesPath+".sum", []byte(hex.EncodeToString(h[:])+"  stats_cases.json\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// withoutEmptyDays leaves out each range's days with nothing recorded.
func withoutEmptyDays(t *testing.T, raw json.RawMessage) json.RawMessage {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	ranges, _ := v["ranges"].(map[string]any)
	for _, r := range ranges {
		rm, _ := r.(map[string]any)
		days, _ := rm["days"].([]any)
		kept := []any{}
		for _, d := range days {
			dm, _ := d.(map[string]any)
			for k, x := range dm {
				if n, ok := x.(float64); ok && n != 0 && k != "day" {
					kept = append(kept, d)
					break
				}
			}
		}
		rm["days"] = kept
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func indentJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	out, _ := json.MarshalIndent(v, "", "  ")
	return string(out)
}

func runStatsCase(t *testing.T, now time.Time, c *statsCase) (stats, suggest json.RawMessage) {
	e := newEnv(t)
	e.now = now
	db := e.st.DB()
	for _, tbl := range statsTables {
		if _, err := db.Exec("DELETE FROM " + tbl); err != nil {
			t.Fatal(tbl, err)
		}
	}
	if _, err := db.Exec("DELETE FROM devices WHERE self = 0"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM settings WHERE key IN ('first.use', 'ui.stats.phone')"); err != nil {
		t.Fatal(err)
	}
	if c.FirstUse != 0 {
		if err := e.st.SetKV(kvFirstUse, fmt.Sprint(c.FirstUse)); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range c.Prefs {
		if err := e.st.SetKV("ui."+k, string(v)); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.Settings) > 0 {
		st := overlay(t, e.s.Settings(), c.Settings)
		e.s.setMu.Lock()
		err := e.s.applySettings(st)
		e.s.setMu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	}
	tables := make([]string, 0, len(c.Rows))
	for tbl := range c.Rows {
		tables = append(tables, tbl)
	}
	// Devices and schedules before what refers to them.
	sort.Slice(tables, func(i, j int) bool {
		return statsOrder(tables[i]) < statsOrder(tables[j]) || (statsOrder(tables[i]) == statsOrder(tables[j]) && tables[i] < tables[j])
	})
	for _, tbl := range tables {
		for _, row := range c.Rows[tbl] {
			cols := make([]string, 0, len(row))
			for k := range row {
				cols = append(cols, k)
			}
			sort.Strings(cols)
			args := make([]any, len(cols))
			for i, k := range cols {
				args[i] = statsValue(t, row[k])
			}
			q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", tbl, strings.Join(cols, ", "), strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", "))
			if _, err := db.Exec(q, args...); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	}
	if err := e.s.publishStats(now); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := db.QueryRow(`SELECT value FROM shared_settings WHERE key = 'stats'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := e.s.publishBlocking(now); err != nil {
		t.Fatal(err)
	}
	var b struct {
		Apps  []PublishedApp `json:"apps"`
		Sites []string       `json:"sites"`
	}
	if _, err := e.st.SharedSetting("blocking", &b); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return json.RawMessage(raw), out
}

func statsOrder(tbl string) int {
	switch tbl {
	case "devices", "schedules", "tasks":
		return 0
	}
	return 1
}

// statsValue is a column's value: a moment as unix seconds, a whole number as one.
func statsValue(t *testing.T, v any) any {
	switch x := v.(type) {
	case string:
		if momentRe.MatchString(x) {
			at, err := time.Parse(time.RFC3339, x)
			if err != nil {
				t.Fatal(err)
			}
			return at.Unix()
		}
		return x
	case float64:
		if x == float64(int64(x)) {
			return int64(x)
		}
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	}
	return v
}
