package policy

import (
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
)

var now = time.Date(2026, 10, 6, 10, 30, 0, 0, time.UTC) // Tuesday

func lists() map[int64]model.BlockList {
	return map[int64]model.BlockList{
		1: {ID: 1, Name: "Games", Rules: []model.BlockRule{
			{Kind: model.RuleExeName, Value: "Steam.exe"},
			{Kind: model.RuleGlob, Value: "*launcher*.exe"},
			{Kind: model.RuleExePath, Value: `C:\Games\Roblox\RobloxPlayer.exe`},
		}},
		2: {ID: 2, Name: "Social", Rules: []model.BlockRule{{Value: "discord.exe"}, {Value: "steam.exe"}, {Value: "explorer.exe"}}},
	}
}

func sched(id, list int64, action model.Action, strict bool) model.Schedule {
	return model.Schedule{ID: id, Title: "S", Enabled: true, DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 12 * 60,
		BlockListID: list, Action: action, Strict: strict}
}

func TestMatchKindsAndNoSubstring(t *testing.T) {
	p := Resolve(Input{Now: now, Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}, Lists: lists()})
	cases := []struct {
		exe, path string
		want      bool
	}{
		{"steam.exe", "", true},
		{"STEAM.EXE", "", true},
		{"steamwebhelper.exe", "", false}, // no substring matching (Python bug #1)
		{"epicgameslauncher.exe", "", true},
		{"robloxplayer.exe", `C:\Games\Roblox\RobloxPlayer.exe`, true},
		{"robloxplayer.exe", `D:\Other\RobloxPlayer.exe`, false},
		{"code.exe", `C:\Program Files\steam.exe-tools\code.exe`, false},
	}
	for _, c := range cases {
		if _, ok := p.Match(c.exe, c.path); ok != c.want {
			t.Errorf("Match(%q,%q) = %v want %v", c.exe, c.path, ok, c.want)
		}
	}
	if !p.NeedsPath() {
		t.Error("path rule present, NeedsPath should be true")
	}
}

func TestStrongestActionWinsAndProtected(t *testing.T) {
	p := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{
		sched(1, 1, model.ActionNotify, false), sched(2, 2, model.ActionTerminate, false),
	}})
	d, ok := p.Match("steam.exe", "")
	if !ok || d.Action != model.ActionTerminate || d.Source.ID != 2 {
		t.Fatalf("got %+v", d)
	}
	if _, ok := p.Match("explorer.exe", ""); ok {
		t.Fatal("protected process must never match")
	}
	if _, ok := p.Match("x.exe", `C:\Windows\System32\x.exe`); ok {
		t.Fatal("system32 must never match")
	}
}

func TestOverridesAndStrict(t *testing.T) {
	ov := []model.Override{{Source: model.SourceSchedule, SourceID: 1, Until: now.Add(10 * time.Minute)}}
	p := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}, Overrides: ov})
	if !p.Empty() || len(p.Overridden) != 1 {
		t.Fatalf("override should suspend schedule: %+v", p)
	}
	if !p.Next.Equal(now.Add(10 * time.Minute)) {
		t.Fatalf("next should be override expiry, got %v", p.Next)
	}
	p = Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, true)}, Overrides: ov})
	if p.Empty() || !p.Strict() {
		t.Fatal("strict schedule must ignore overrides")
	}
	expired := []model.Override{{Source: model.SourceSchedule, SourceID: 1, Until: now.Add(-time.Second)}}
	p = Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}, Overrides: expired})
	if p.Empty() {
		t.Fatal("expired override must not apply")
	}
}

func TestFocusAndManual(t *testing.T) {
	f := FocusInput{Phase: model.PhaseFocus, Running: true, EndsAt: now.Add(20 * time.Minute), ListID: 2, Action: model.ActionMinimize}
	p := Resolve(Input{Now: now, Lists: lists(), Focus: f})
	if d, ok := p.Match("discord.exe", ""); !ok || d.Action != model.ActionMinimize || d.Source.Kind != model.SourceFocus {
		t.Fatalf("focus should block: %+v", d)
	}
	if !p.Next.Equal(f.EndsAt) {
		t.Fatal("next should be phase end")
	}
	f.Phase = model.PhaseShortBreak
	if p := Resolve(Input{Now: now, Lists: lists(), Focus: f}); !p.Empty() {
		t.Fatal("breaks don't block by default")
	}
	f.BlockDuringBreaks = true
	if p := Resolve(Input{Now: now, Lists: lists(), Focus: f}); p.Empty() {
		t.Fatal("breaks block when configured")
	}
	// A paused phase keeps blocking (pausing the timer isn't pausing the
	// blocking); an idle timer doesn't block.
	f.Running, f.Active = false, true
	if p := Resolve(Input{Now: now, Lists: lists(), Focus: f}); p.Empty() || p.Active[0].Title != "Focus session (paused)" {
		t.Fatalf("paused focus keeps blocking: %+v", p.Active)
	}
	f.Active = false
	if p := Resolve(Input{Now: now, Lists: lists(), Focus: f}); !p.Empty() {
		t.Fatal("an idle timer doesn't block")
	}
	m := &ManualInput{ListID: 1, Action: model.ActionTerminate, Until: now.Add(time.Hour)}
	if p := Resolve(Input{Now: now, Lists: lists(), Manual: m}); p.Empty() {
		t.Fatal("manual focus should block")
	}
	m.Until = now
	if p := Resolve(Input{Now: now, Lists: lists(), Manual: m}); !p.Empty() {
		t.Fatal("expired manual focus must not block")
	}
}

func TestFingerprintAndScheduled(t *testing.T) {
	a := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}})
	b := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, model.ActionMinimize, false)}})
	if a.Fingerprint == b.Fingerprint {
		t.Fatal("action change must change fingerprint")
	}
	focusOnly := sched(3, 0, model.ActionTerminate, false)
	p := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{focusOnly}})
	if !p.Empty() || len(p.Scheduled) != 1 {
		t.Fatal("schedule without a list is scheduled but does not block")
	}
	if !p.Next.Equal(time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("next = %v", p.Next)
	}
}

func TestValidateRule(t *testing.T) {
	bad := []model.BlockRule{
		{Kind: model.RuleExeName, Value: ""},
		{Kind: model.RuleExeName, Value: "explorer.exe"},
		{Kind: model.RuleExeName, Value: `C:\x\y.exe`},
		{Kind: model.RuleExePath, Value: `C:\Windows\System32\cmd.exe`},
		{Kind: model.RuleGlob, Value: "*"},
		{Kind: model.RuleGlob, Value: "*.exe"},
		{Kind: model.RuleGlob, Value: "[bad"},
	}
	for _, r := range bad {
		if ValidateRule(r) == nil {
			t.Errorf("expected error for %+v", r)
		}
	}
	good := []model.BlockRule{{Value: "steam.exe"}, {Kind: model.RuleGlob, Value: "*launcher*.exe"}, {Kind: model.RuleExePath, Value: `D:\Games\x.exe`}}
	for _, r := range good {
		if err := ValidateRule(r); err != nil {
			t.Errorf("unexpected error for %+v: %v", r, err)
		}
	}
}

// A pattern ending in \* names a folder and covers its subfolders too, as
// the help text's example C:/Games/* suggests.
func TestFolderPatternCoversSubfolders(t *testing.T) {
	for _, pat := range []string{`C:\Games\*`, `C:/Games/**`} {
		p := Resolve(Input{Now: now, Lists: map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{{Kind: model.RuleGlob, Value: pat}}}},
			Manual: &ManualInput{ListID: 1, Action: model.ActionTerminate, Until: now.Add(time.Hour)}})
		for _, c := range []struct {
			path string
			want bool
		}{
			{`C:\Games\x.exe`, true},
			{`C:\Games\Witcher 3\bin\x64\witcher3.exe`, true},
			{`C:\GamesX\y.exe`, false},
			{`D:\Games\y.exe`, false},
		} {
			if _, ok := p.Match(platformBase(c.path), c.path); ok != c.want {
				t.Errorf("%s: Match(%q) = %v", pat, c.path, ok)
			}
		}
	}
	// Other patterns still stop at a folder.
	if globMatch("c:/games/*.exe", "c:/games/sub/x.exe") {
		t.Error("*.exe should not cross folders")
	}
}

func platformBase(p string) string {
	return strings.ToLower(p[strings.LastIndexAny(p, `\/`)+1:])
}

// Patterns that would match common programs are refused.
func TestCatchAllPatternsRejected(t *testing.T) {
	for _, v := range []string{"?*", "*?*.exe", "[a-z]*", "*e", "*.EX?", "*o*.exe", `C:\*`, `C:\Program Files\*`} {
		if ValidateRule(model.BlockRule{Kind: model.RuleGlob, Value: v}) == nil {
			t.Errorf("%q should be refused", v)
		}
	}
	for _, v := range []string{"*launcher*.exe", "chrome*.exe", `C:\Games\*`, `D:\Steam\steamapps\common\**`, "roblox*"} {
		if err := ValidateRule(model.BlockRule{Kind: model.RuleGlob, Value: v}); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
}
