package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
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

// A name rule also catches a renamed copy by the name in its file details;
// Windows' own programs stay untouched whatever their details say.
func TestMatchOriginalName(t *testing.T) {
	l := map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{{Value: "game.exe"}, {Value: "Notepad.exe"}}}}
	p := Resolve(Input{Now: now, Lists: l, Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}})
	for _, c := range []struct {
		proc platform.Proc
		path string
		want bool
	}{
		{platform.Proc{Exe: "renamed.exe", Original: "game.exe"}, "", true},
		{platform.Proc{Exe: "Renamed.EXE", Original: "GAME.EXE"}, `D:\Games\Renamed.exe`, true},
		{platform.Proc{Exe: "game.exe"}, "", true},
		{platform.Proc{Exe: "renamed.exe"}, "", false},
		{platform.Proc{Exe: "renamed.exe", Original: "other.exe"}, "", false},
		{platform.Proc{Exe: "pad.exe", Original: "notepad.exe"}, `C:\Users\kid\pad.exe`, true},
		// In the Windows folder, or a system process by name: never.
		{platform.Proc{Exe: "x.exe", Original: "game.exe"}, `C:\Windows\System32\x.exe`, false},
		{platform.Proc{Exe: "notepad.exe", Original: "notepad.exe"}, `C:\Windows\System32\notepad.exe`, false},
		{platform.Proc{Exe: "svchost.exe", Original: "game.exe"}, "", false},
	} {
		if _, ok := p.MatchProc(c.proc, c.path); ok != c.want {
			t.Errorf("MatchProc(%+v, %q) = %v, want %v", c.proc, c.path, ok, c.want)
		}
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

// Overrides the app couldn't have made (dated in the future, or longer
// than a day) are ignored; Pause all's rows dated at the epoch still work.
func TestImplausibleOverridesIgnored(t *testing.T) {
	for _, c := range []struct {
		name           string
		created, until time.Time
		want           bool // the override applies
	}{
		{"made now", now, now.Add(30 * time.Minute), true},
		{"made a minute late (clock leeway)", now.Add(50 * time.Second), now.Add(time.Hour), true},
		{"a day long", now.Add(-time.Hour), now.Add(23 * time.Hour), true},
		{"dated in the future", now.Add(time.Hour), now.Add(2 * time.Hour), false},
		{"longer than a day", now.Add(-time.Hour), now.Add(24 * time.Hour), false},
		{"for years", now, now.AddDate(10, 0, 0), false},
		{"pause all, epoch", time.Unix(0, 0), now.Add(30 * time.Minute), true},
		{"pause all, epoch, a day", time.Unix(0, 0), now.Add(24 * time.Hour), true},
		{"epoch, for years", time.Unix(0, 0), now.AddDate(10, 0, 0), false},
		{"no date, for years", time.Time{}, now.AddDate(10, 0, 0), false},
	} {
		ov := []model.Override{{Source: model.SourceSchedule, SourceID: 1, CreatedAt: c.created, Until: c.until}}
		p := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}, Overrides: ov})
		if got := len(p.Overridden) == 1 && p.Empty(); got != c.want {
			t.Errorf("%s: override applies = %v, want %v", c.name, got, c.want)
		}
	}
}

// A strict block closes programs whatever action its schedule or "Focus
// now" names: minimising or notifying is easy to get round.
func TestStrictAlwaysCloses(t *testing.T) {
	for _, a := range []model.Action{model.ActionMinimize, model.ActionNotify} {
		p := Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, a, true)}})
		if d, ok := p.Match("steam.exe", ""); !ok || d.Action != model.ActionTerminate {
			t.Errorf("strict %s schedule: %+v, %v", a, d, ok)
		}
		m := &ManualInput{ListID: 2, Action: a, Until: now.Add(time.Hour), Strict: true}
		p = Resolve(Input{Now: now, Lists: lists(), Manual: m})
		if d, ok := p.Match("discord.exe", ""); !ok || d.Action != model.ActionTerminate {
			t.Errorf("strict %s Focus now: %+v, %v", a, d, ok)
		}
		// Not strict, the action stays.
		p = Resolve(Input{Now: now, Lists: lists(), Schedules: []model.Schedule{sched(1, 1, a, false)}})
		if d, _ := p.Match("steam.exe", ""); d.Action != a {
			t.Errorf("%s schedule: %+v", a, d)
		}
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

// Rules that are accepted but can't block anything get a warning, which
// agrees with what Match does with them.
func TestRuleWarning(t *testing.T) {
	// A Windows folder holding notepad.exe, as on any Windows PC.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "System32"), 0o755); err != nil {
		t.Fatal(err)
	}
	notepad := filepath.Join(root, "System32", "notepad.exe")
	if err := os.WriteFile(notepad, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	restore := platform.SetWindowsFolder(root)
	defer func() { restore() }()
	for _, c := range []struct {
		kind  model.RuleKind
		value string
		want  string // part of the warning, "" for none
	}{
		{model.RuleExeName, "notepad.exe", "only catches a copy"},
		{model.RuleExeName, "NOTEPAD.EXE", "Windows program"},
		{model.RuleExeName, "steam.exe", ""},
		{model.RuleExeName, "steam", "Did you mean steam.exe?"},
		{model.RuleExePath, `C:\Games\*`, "can't use * or ?"},
		{model.RuleExePath, `C:\Games\Game?.exe`, "can't use * or ?"},
		{model.RuleExePath, `C:\Games\`, "is a folder"},
		{model.RuleExePath, `Games\Game.exe`, "starts with the drive"},
		{model.RuleExePath, `game.exe`, "starts with the drive"},
		{model.RuleExePath, `C:\Games\Game.exe`, ""},
		{model.RuleExePath, `c:/games/game.exe`, ""},
		{model.RuleExePath, `\\nas\games\game.exe`, ""},
		{model.RuleGlob, `Games\*`, "starts with the drive"},
		{model.RuleGlob, `C:\Games\*`, ""},
		{model.RuleGlob, `*\Games\*.exe`, ""},
		{model.RuleGlob, `?:\Games\*`, ""},
		{model.RuleGlob, "*launcher*.exe", ""},
		{model.RuleWebsite, "youtube.com", ""},
	} {
		got := RuleWarning(c.kind, c.value)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("RuleWarning(%s, %q) = %q, want %q", c.kind, c.value, got, c.want)
		}
	}

	// As the enforcer sees them: notepad.exe from the Windows folder is
	// left alone, a copy elsewhere (Windows 11's Store Notepad) is blocked;
	// a full path with * matches nothing, the pattern it becomes does.
	l := map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{
		{Kind: model.RuleExeName, Value: "notepad.exe"},
		{Kind: model.RuleExePath, Value: `C:\Games\*`},
	}}}
	p := Resolve(Input{Now: now, Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}, Lists: l})
	if _, ok := p.Match("notepad.exe", notepad); ok {
		t.Error("notepad.exe in the Windows folder must not match")
	}
	if _, ok := p.Match("notepad.exe", `C:\Program Files\WindowsApps\Microsoft.WindowsNotepad\Notepad\notepad.exe`); !ok {
		t.Error("a copy elsewhere should match")
	}
	if _, ok := p.Match("game.exe", `C:\Games\game.exe`); ok {
		t.Error("a full path with * matches nothing")
	}
	l[1].Rules[1] = NormalizeRule(l[1].Rules[1])
	p = Resolve(Input{Now: now, Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)}, Lists: l})
	if _, ok := p.Match("game.exe", `C:\Games\game.exe`); !ok {
		t.Error("as a pattern it matches")
	}

	// A pattern for the real Windows folder.
	restore()
	restore = platform.SetWindowsFolder(`C:\Windows`)
	if w := RuleWarning(model.RuleGlob, `C:\Windows\System32\*.exe`); !strings.Contains(w, "Windows folder") {
		t.Errorf("System32 pattern: %q", w)
	}
	if w := RuleWarning(model.RuleGlob, `C:\Windows*\*.exe`); w != "" {
		t.Errorf("C:\\WindowsApps can match: %q", w)
	}
	p = Resolve(Input{Now: now, Schedules: []model.Schedule{sched(1, 1, model.ActionTerminate, false)},
		Lists: map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{{Kind: model.RuleGlob, Value: `C:\Windows\System32\*.exe`}}}}})
	if _, ok := p.Match("mspaint.exe", `C:\Windows\System32\mspaint.exe`); ok {
		t.Error("a pattern in the Windows folder matches nothing")
	}
}

func TestNormalizeRule(t *testing.T) {
	for _, c := range []struct {
		in, want model.BlockRule
	}{
		{model.BlockRule{Value: " steam.exe "}, model.BlockRule{Kind: model.RuleExeName, Value: "steam.exe"}},
		{model.BlockRule{Kind: model.RuleExePath, Value: `"C:\Games\Game.exe"`}, model.BlockRule{Kind: model.RuleExePath, Value: `C:\Games\Game.exe`}},
		{model.BlockRule{Kind: model.RuleExePath, Value: `C:\Games\*`}, model.BlockRule{Kind: model.RuleGlob, Value: `C:\Games\*`}},
		{model.BlockRule{Kind: model.RuleExePath, Value: `"C:\Games\game?.exe"`}, model.BlockRule{Kind: model.RuleGlob, Value: `C:\Games\game?.exe`}},
		{model.BlockRule{Kind: model.RuleGlob, Value: `"*launcher*.exe"`}, model.BlockRule{Kind: model.RuleGlob, Value: "*launcher*.exe"}},
	} {
		if got := NormalizeRule(c.in); got != c.want {
			t.Errorf("NormalizeRule(%+v) = %+v, want %+v", c.in, got, c.want)
		}
	}
}
