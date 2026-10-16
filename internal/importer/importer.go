// Package importer brings schedules, blocked apps and the override password
// over from No-Game-Python's data/config.json (or config_backup.json, which
// that app rewrites after every change to its database).
package importer

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/schedule"
)

// pyConfig mirrors the parts of the Python config we use. Several fields
// were written as either strings or native JSON types, so they are raw.
type pyConfig struct {
	Settings struct {
		Enforcement struct {
			RequirePassword json.RawMessage `json:"require_password_for_override"`
			Password        json.RawMessage `json:"override_password"`
		} `json:"enforcement"`
	} `json:"settings"`
	Schedules []struct {
		Title           string          `json:"title"`
		Active          json.RawMessage `json:"active"`
		StartTime       string          `json:"startTime"`
		EndTime         string          `json:"endTime"`
		StartRecur      *string         `json:"startRecur"`
		EndRecur        *string         `json:"endRecur"`
		BlockMethod     string          `json:"blockMethod"`
		Priority        int             `json:"priority"`
		BackgroundColor string          `json:"backgroundColor"`
		DaysOfWeek      []int           `json:"daysOfWeek"`
		BlockedApps     []string        `json:"blockedApps"`
	} `json:"schedules"`
}

// Store is what the importer writes to.
type Store interface {
	BlockLists() ([]model.BlockList, error)
	Schedules() ([]model.Schedule, error)
	SaveBlockList(model.BlockList) (model.BlockList, error)
	SaveSchedule(model.Schedule) (model.Schedule, error)
	Settings() (model.Settings, error)
	SaveSettings(model.Settings) error
}

// Result summarises an import.
type Result struct {
	Schedules, Lists, SkippedApps int
	// Password and RequirePassword are the config's override password, if
	// it has one. Import doesn't save them: the caller does, with the same
	// checks as changing the password in Settings. PasswordImported says it
	// was saved.
	Password         string
	RequirePassword  bool
	PasswordImported bool
	Warnings         []string
}

// rawString turns "1234", 1234 or true into a string.
func rawString(r json.RawMessage) string {
	if len(r) == 0 || string(r) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(r, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(r))
}

func rawBool(r json.RawMessage, def bool) bool {
	switch strings.ToLower(strings.Trim(rawString(r), `"`)) {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	}
	return def
}

// ruleKey identifies a set of app rules regardless of order and case.
func ruleKey(rules []model.BlockRule) string {
	keys := make([]string, 0, len(rules))
	for _, r := range rules {
		keys = append(keys, strings.ToLower(r.Value))
	}
	sort.Strings(keys)
	return strings.Join(keys, "|")
}

// parseTime is ParseHHMM that also takes FullCalendar's "24:00" (or
// "24:00:00"), the end of the day: as an end time, 0 runs until midnight.
func parseTime(s string) (int, bool) {
	if t := strings.TrimSpace(s); t == "24:00" || t == "24:00:00" {
		return 0, true
	}
	return schedule.ParseHHMM(s)
}

// recurDate turns FullCalendar's startRecur or endRecur, a date or an ISO
// timestamp (often in UTC), into a local date. endRecur is exclusive, so the
// last day a schedule runs is the day before it.
func recurDate(v *string, exclusive bool) string {
	if v == nil {
		return ""
	}
	s := strings.TrimSpace(*v)
	var t time.Time
	var err error
	if len(s) == len("2006-01-02") {
		t, err = time.ParseInLocation("2006-01-02", s, time.Local)
	} else if t, err = time.Parse(time.RFC3339Nano, s); err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04:05", s, time.Local) // no zone: local
	}
	if err != nil {
		return ""
	}
	t = t.In(time.Local)
	if exclusive {
		t = t.Add(-time.Nanosecond)
	}
	return t.Format("2006-01-02")
}

// Import reads a Python config and writes equivalent block lists and
// schedules. Schedules with the same set of apps share one block list.
// Importing the same file again adds nothing: a list with the same name and
// apps is reused, and a schedule already there is skipped.
func Import(r io.Reader, st Store) (Result, error) {
	var cfg pyConfig
	if err := json.NewDecoder(r).Decode(&cfg); err != nil {
		return Result{}, fmt.Errorf("not a No-Game-Python config: %w", err)
	}
	var res Result
	lists := map[string]int64{} // sorted app set → list ID
	existingLists, err := st.BlockLists()
	if err != nil {
		return res, err
	}
	existingScheds, err := st.Schedules()
	if err != nil {
		return res, err
	}
	for i, ps := range cfg.Schedules {
		title := strings.TrimSpace(ps.Title)
		if title == "" {
			title = fmt.Sprintf("Imported schedule %d", i+1)
		}
		start, ok1 := parseTime(ps.StartTime)
		end, ok2 := parseTime(ps.EndTime)
		if !ok1 || !ok2 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: bad time %q–%q, skipped", title, ps.StartTime, ps.EndTime))
			continue
		}
		var mask uint8
		for _, d := range ps.DaysOfWeek { // Python used FullCalendar days: 0 = Sunday, same as ours
			if d >= 0 && d <= 6 {
				mask |= 1 << uint(d)
			}
		}
		var rules []model.BlockRule
		seen := map[string]bool{}
		for _, a := range ps.BlockedApps {
			v := strings.TrimSpace(a)
			r := model.BlockRule{Kind: model.RuleExeName, Value: v}
			if strings.ContainsAny(v, `/\`) {
				r.Kind = model.RuleExePath
			}
			if seen[strings.ToLower(v)] {
				continue
			}
			if err := policy.ValidateRule(r); err != nil {
				res.SkippedApps++
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: skipped %q: %v", title, v, err))
				continue
			}
			seen[strings.ToLower(v)] = true
			rules = append(rules, r)
		}
		var listID int64
		if len(rules) > 0 {
			key := ruleKey(rules)
			if id, ok := lists[key]; ok {
				listID = id
			} else {
				for _, l := range existingLists {
					if l.Name == title+" apps" && ruleKey(l.Rules) == key {
						lists[key], listID = l.ID, l.ID // imported before
					}
				}
			}
			if listID == 0 {
				l, err := st.SaveBlockList(model.BlockList{Name: title + " apps", Color: ps.BackgroundColor, Rules: rules})
				if err != nil {
					return res, err
				}
				lists[key], listID = l.ID, l.ID
				res.Lists++
			}
		}
		action := model.Action(ps.BlockMethod)
		if !action.Valid() {
			action = model.ActionTerminate
		}
		sc := model.Schedule{Title: title, Color: ps.BackgroundColor, DaysMask: mask, StartMin: start, EndMin: end,
			BlockListID: listID, Action: action, Enabled: rawBool(ps.Active, true), Priority: ps.Priority}
		sc.ValidFrom, sc.ValidUntil = recurDate(ps.StartRecur, false), recurDate(ps.EndRecur, true)
		if imported(existingScheds, sc) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: already imported, skipped", title))
			continue
		}
		if _, err := st.SaveSchedule(sc); err != nil {
			return res, err
		}
		res.Schedules++
	}
	if pw := rawString(cfg.Settings.Enforcement.Password); pw != "" {
		res.Password = pw
		res.RequirePassword = rawBool(cfg.Settings.Enforcement.RequirePassword, true)
	}
	return res, nil
}

// imported reports whether a schedule like sc is already there.
func imported(existing []model.Schedule, sc model.Schedule) bool {
	for _, e := range existing {
		if e.Title == sc.Title && e.DaysMask == sc.DaysMask && e.StartMin == sc.StartMin && e.EndMin == sc.EndMin &&
			e.BlockListID == sc.BlockListID && e.ValidFrom == sc.ValidFrom && e.ValidUntil == sc.ValidUntil {
			return true
		}
	}
	return false
}

// DefaultGames is the preset "Games" list created on first run (the app set
// No-Game-Python shipped with).
func DefaultGames() model.BlockList {
	apps := []string{"steam.exe", "epicgameslauncher.exe", "goggalaxy.exe", "origin.exe", "eadesktop.exe",
		"uplay.exe", "upc.exe", "battle.net.exe", "battlenet.exe", "xboxapp.exe", "leagueclient.exe",
		"riotclientservices.exe", "robloxplayerbeta.exe", "roblox.exe", "minecraft.exe", "javaw.exe"}
	l := model.BlockList{Name: "Games", Color: "#e5484d"}
	for _, a := range apps {
		if a == "javaw.exe" { // too generic to block by default
			continue
		}
		l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleExeName, Value: a})
	}
	return l
}

// Presets are ready-made lists offered in the UI.
func Presets() []model.BlockList {
	sites := func(name, color string, domains ...string) model.BlockList {
		l := model.BlockList{Name: name, Color: color}
		for _, d := range domains {
			l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleWebsite, Value: d})
		}
		return l
	}
	mk := func(name, color string, apps ...string) model.BlockList {
		l := model.BlockList{Name: name, Color: color}
		for _, a := range apps {
			l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleExeName, Value: a})
		}
		return l
	}
	return []model.BlockList{
		DefaultGames(),
		mk("Social & chat", "#8e4ec6", "discord.exe", "slack.exe", "telegram.exe", "whatsapp.exe", "signal.exe", "messenger.exe"),
		mk("Video & music", "#0090ff", "spotify.exe", "vlc.exe", "netflix.exe", "primevideo.exe", "applemusic.exe"),
		sites("Distracting websites", "#f76b15", "youtube.com", "reddit.com", "x.com", "twitter.com", "facebook.com",
			"instagram.com", "tiktok.com", "twitch.tv", "netflix.com", "9gag.com"),
		sites("Browser games", "#e5484d", "poki.com", "crazygames.com", "miniclip.com", "coolmathgames.com", "y8.com",
			"kongregate.com", "armorgames.com", "agar.io", "slither.io", "krunker.io", "now.gg"),
	}
}
