package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
	"nogame/internal/stats"
)

// The shared protection cases (testdata/protection_cases.json) are what
// loosening blocking takes, whichever app is asked: the unlocks (countdown,
// characters, password, reason, wrong passwords), what a change of the
// settings, a list or a schedule costs (at once, after an unlock, waiting,
// refused while strict), skips, pauses and their budget, Focus now, and
// changes coming due. Each case is steps run on a real Service; Voxel Study
// runs a copy (pinned by the .sum) against its Rust port
// (src-tauri/src/block/guard.rs). Change them in both repositories together.

type protRule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type protSchedule struct {
	Name           string   `json:"name"`
	DaysMask       uint8    `json:"days_mask"`
	StartMin       int      `json:"start_min"`
	EndMin         int      `json:"end_min"`
	List           string   `json:"list"`
	Action         string   `json:"action"`
	Strict         bool     `json:"strict"`
	Enabled        bool     `json:"enabled"`
	ValidFrom      string   `json:"valid_from"`
	ValidUntil     string   `json:"valid_until"`
	Exceptions     []string `json:"exceptions"`
	AutoStartFocus bool     `json:"auto_start_focus"`
}

type protStep struct {
	Op       string                     `json:"op"`
	Action   string                     `json:"action"`
	Set      map[string]json.RawMessage `json:"set"`
	List     string                     `json:"list"`
	Rules    []protRule                 `json:"rules"`
	Schedule *protSchedule              `json:"schedule"`
	Name     string                     `json:"name"`
	Source   string                     `json:"source"`
	Minutes  int                        `json:"minutes"`
	Strict   bool                       `json:"strict"`
	Block    string                     `json:"block_action"`
	Fresh    bool                       `json:"fresh"`
	Typed    string                     `json:"typed"`
	Password string                     `json:"password"`
	Reason   string                     `json:"reason"`
	AfterSec int                        `json:"after_sec"`
	Unlock   bool                       `json:"unlock"`
	Expect   []string                   `json:"expect"`
	Checks   map[string]string          `json:"checks"`
}

type protCase struct {
	Name      string                     `json:"name"`
	Now       string                     `json:"now"`
	Settings  map[string]json.RawMessage `json:"settings"`
	FocusList string                     `json:"focus_list"`
	Lists     []struct {
		Name  string     `json:"name"`
		Rules []protRule `json:"rules"`
	} `json:"lists"`
	Schedules    []protSchedule `json:"schedules"`
	UnlocksToday struct {
		Blocking int `json:"blocking"`
		Timer    int `json:"timer"`
	} `json:"unlocks_today"`
	// Timer is the timer's phase at the start ("", "focus" or
	// "short_break": a Pomodoro of the settings started now, or a focus
	// session just over), ending at TimerEnds.
	Timer     string     `json:"timer"`
	TimerEnds string     `json:"timer_ends"`
	Steps     []protStep `json:"steps"`
}

type protCases struct {
	// Defaults are No-Game's default settings that the cases rely on.
	Defaults map[string]json.RawMessage `json:"defaults"`
	Cases    []protCase                 `json:"cases"`
}

func loadProtCases(t *testing.T) protCases {
	t.Helper()
	data, err := os.ReadFile("testdata/protection_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("testdata/protection_cases.json.sum")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte(strings.ReplaceAll(string(data), "\r\n", "\n"))) // as written: Git on Windows may check it out with CRLF
	if got := hex.EncodeToString(h[:]); got != strings.TrimSpace(string(sum)) {
		t.Fatalf("protection_cases.json changed (sha256 %s): update protection_cases.json.sum, and Voxel Study's copy of both", got)
	}
	var cs protCases
	if err := json.Unmarshal(data, &cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

// protOutcome is an answer as the cases write it.
func protOutcome(err error, now time.Time) string {
	var (
		need   *NeedUnlock
		queued *Queued
		strict *StrictError
		locked *LockedError
		wait   *WaitError
		reason *ReasonError
	)
	switch {
	case err == nil:
		return "done"
	case errors.As(err, &need):
		return "unlock:" + string(need.Action)
	case errors.As(err, &queued):
		s := fmt.Sprintf("queued:%d", int(math.Round(queued.Due.Sub(queued.At).Minutes())))
		if queued.More > 0 {
			s += fmt.Sprintf("+%d", queued.More)
		}
		return s
	case errors.As(err, &strict):
		until := ""
		if !strict.Until.IsZero() {
			until = strict.Until.UTC().Format("2006-01-02T15:04")
		}
		return "strict:" + strict.Block + "@" + until
	case errors.As(err, &locked):
		return fmt.Sprintf("locked:%d", int(locked.Until.Sub(now).Seconds()))
	case errors.As(err, &wait):
		return fmt.Sprintf("wait:%d", int(wait.Until.Sub(now).Seconds()))
	case errors.As(err, &reason):
		return fmt.Sprintf("reason:%d", reason.MinWords)
	}
	for name, e := range map[string]error{"no_overrides": ErrNoOverrides, "budget": ErrBudget, "nothing_active": ErrNothingActive,
		"skip_by_edit": ErrSkipByEdit, "need_password": ErrNeedPassword, "weaker_focus_now": ErrWeakerFocusNow,
		"mistyped": ErrMistyped, "password": ErrPassword, "already_made": ErrAlreadyMade, "strict:@": ErrStrict} {
		if errors.Is(err, e) {
			return name
		}
	}
	return "error:" + err.Error()
}

func overlay(t *testing.T, st model.Settings, set map[string]json.RawMessage) model.Settings {
	t.Helper()
	m := settingsMap(st)
	for k, v := range set {
		if _, ok := m[k]; !ok {
			t.Fatalf("unknown setting %q", k)
		}
		m[k] = v
	}
	b, _ := json.Marshal(m)
	var out model.Settings
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSharedProtectionCases(t *testing.T) {
	platform.SetWindowsFolder(`C:\Windows`)
	cs := loadProtCases(t)
	defaults := settingsMap(model.DefaultSettings())
	for k, v := range cs.Defaults {
		if string(defaults[k]) != string(v) {
			t.Errorf("default %s is %s here, %s in the cases", k, defaults[k], v)
		}
	}
	for _, c := range cs.Cases {
		t.Run(c.Name, func(t *testing.T) { runProtCase(t, c) })
	}
}

func runProtCase(t *testing.T, c protCase) {
	e := newEnv(t)
	s := e.s
	now, err := time.Parse(time.RFC3339, c.Now)
	if err != nil {
		t.Fatal(err)
	}
	e.now = now.UTC()
	// A clean slate: no seeded lists or schedules.
	for _, sc := range s.Schedules() {
		if err := e.st.DeleteSchedule(sc.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range s.BlockLists() {
		if err := e.st.DeleteBlockList(l.ID); err != nil {
			t.Fatal(err)
		}
	}
	lists := map[string]int64{}
	for _, l := range c.Lists {
		bl := model.BlockList{Name: l.Name}
		for _, r := range l.Rules {
			bl.Rules = append(bl.Rules, model.BlockRule{Kind: model.RuleKind(r.Kind), Value: r.Value})
		}
		bl, err := e.st.SaveBlockList(bl)
		if err != nil {
			t.Fatal(err)
		}
		lists[l.Name] = bl.ID
	}
	toSchedule := func(p protSchedule, base model.Schedule) model.Schedule {
		sc := base
		sc.Title, sc.DaysMask, sc.StartMin, sc.EndMin = p.Name, p.DaysMask, p.StartMin, p.EndMin
		sc.BlockListID, sc.Action, sc.Strict, sc.Enabled = lists[p.List], model.Action(p.Action), p.Strict, p.Enabled
		sc.ValidFrom, sc.ValidUntil, sc.Exceptions, sc.AutoStartFocus = p.ValidFrom, p.ValidUntil, p.Exceptions, p.AutoStartFocus
		return sc
	}
	schedules := map[string]int64{}
	for _, p := range c.Schedules {
		sc, err := e.st.SaveSchedule(toSchedule(p, model.Schedule{}))
		if err != nil {
			t.Fatal(err)
		}
		schedules[p.Name] = sc.ID
	}
	st := overlay(t, model.DefaultSettings(), c.Settings)
	st.FocusBlockListID = lists[c.FocusList]
	if err := e.st.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if err := s.reload(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < c.UnlocksToday.Blocking+c.UnlocksToday.Timer; i++ {
		a := ActPause
		if i >= c.UnlocksToday.Blocking {
			a = ActStopSession
		}
		if _, err := e.st.AddUnlock(model.Unlock{At: e.now.Add(-time.Hour), Action: string(a), Label: "before"}); err != nil {
			t.Fatal(err)
		}
	}
	switch c.Timer {
	case "focus":
		s.FocusStart(0)
	case "short_break":
		e.now = e.now.Add(-time.Duration(s.Settings().FocusMin) * time.Minute)
		s.FocusStart(0)
		e.run(time.Duration(s.Settings().FocusMin) * time.Minute)
	}
	if c.Timer != "" {
		fs := s.timer.State()
		if string(fs.Phase) != c.Timer || fs.EndsAt.UTC().Format(time.RFC3339) != c.TimerEnds {
			t.Fatalf("timer %s ending %s, the case says %s ending %s", fs.Phase, fs.EndsAt.UTC().Format(time.RFC3339), c.Timer, c.TimerEnds)
		}
	}
	name := func(src policy.Source) string {
		if src.Kind == model.SourceSchedule {
			for n, id := range schedules {
				if id == src.ID {
					return "schedule:" + n
				}
			}
		}
		return string(src.Kind)
	}
	keys := func(ss []policy.Source) string {
		var out []string
		for _, src := range ss {
			out = append(out, name(src))
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	check := func(k string) string {
		switch {
		case k == "pending":
			var out []string
			for _, p := range s.PendingChanges() {
				out = append(out, p.Label+"@"+p.DueAt.UTC().Format("2006-01-02T15:04"))
			}
			sort.Strings(out)
			return strings.Join(out, "; ")
		case strings.HasPrefix(k, "setting:"):
			return string(settingsMap(s.Settings())[strings.TrimPrefix(k, "setting:")])
		case strings.HasPrefix(k, "list:"):
			l, ok := s.BlockList(lists[strings.TrimPrefix(k, "list:")])
			if !ok {
				return "gone"
			}
			var out []string
			for _, r := range l.Rules {
				out = append(out, ruleKey(r))
			}
			sort.Strings(out)
			return strings.Join(out, ",")
		case strings.HasPrefix(k, "schedule:"):
			sc, ok := s.schedule(schedules[strings.TrimPrefix(k, "schedule:")])
			if !ok {
				return "gone"
			}
			ex := append([]string(nil), sc.Exceptions...)
			sort.Strings(ex)
			return fmt.Sprintf("%d-%d days=%d %s strict=%v enabled=%v skip=%s", sc.StartMin, sc.EndMin, sc.DaysMask, sc.Action, sc.Strict, sc.Enabled, strings.Join(ex, ","))
		case k == "policy":
			pol := s.Policy()
			return "active=" + keys(pol.Active) + " paused=" + keys(pol.Overridden)
		case k == "overrides_today":
			n, err := e.st.CountOverridesSince(stats.StartOfDay(e.now))
			if err != nil {
				t.Fatal(err)
			}
			return fmt.Sprint(n)
		case k == "unlocks_today":
			us, err := e.st.UnlocksSince(stats.StartOfDay(e.now))
			if err != nil {
				t.Fatal(err)
			}
			return fmt.Sprint(len(us))
		case k == "manual":
			m, ok := s.ManualFocus()
			if !ok {
				return "none"
			}
			for n, id := range lists {
				if id == m.ListID {
					return fmt.Sprintf("%s %s until %s strict=%v", n, m.Action, m.Until.UTC().Format("15:04"), m.Strict)
				}
			}
		}
		t.Fatalf("unknown check %q", k)
		return ""
	}
	token := ""
	for i, step := range c.Steps {
		a := Action(step.Action)
		var do func(tok string) string
		switch step.Op {
		case "challenge":
			do = func(string) string {
				ch := s.NewChallenge(a)
				return fmt.Sprintf("len=%d pw=%v reason=%v words=%d wait=%d timer=%v level=%s", len(ch.Text), ch.Password, ch.Reason,
					ch.MinWords, int(ch.Wait.Seconds()), ch.Timer, ch.Level)
			}
		case "attempt":
			do = func(string) string {
				if step.Fresh {
					s.NewChallenge(a)
				}
				e.run(time.Duration(step.AfterSec) * time.Second)
				typed := step.Typed
				switch typed {
				case "right":
					s.unlock.mu.Lock()
					typed = s.unlock.text
					s.unlock.mu.Unlock()
				case "wrong":
					typed = "?"
				}
				pw := step.Password
				if pw == "right" {
					pw = s.Settings().Password
				}
				tok, err := s.Unlock(a, "", typed, pw, step.Reason)
				if err == nil {
					token = tok
				}
				return protOutcome(err, e.now)
			}
		case "proof":
			do = func(string) string { return protOutcome(s.proof(token, a), e.now) }
		case "advance":
			do = func(string) string {
				e.run(time.Duration(step.Minutes) * time.Minute)
				s.refreshOverrides(e.now)
				return "done"
			}
		case "apply_due":
			do = func(string) string { s.applyDue(e.now); return "done" }
		case "save_settings":
			do = func(tok string) string {
				return protOutcome(s.SaveSettings(overlay(t, s.Settings(), step.Set), tok), e.now)
			}
		case "set_settings_raw":
			do = func(string) string {
				st := overlay(t, s.Settings(), step.Set)
				st.Sanitize()
				s.setMu.Lock()
				defer s.setMu.Unlock()
				return protOutcome(s.applySettings(st), e.now)
			}
		case "cost_of":
			do = func(string) string {
				co := s.CostOf(overlay(t, s.Settings(), step.Set))
				out := fmt.Sprintf("looser=%v unlock=%v", co.Looser, co.Unlock)
				if co.Err != nil {
					out += " " + protOutcome(co.Err, e.now)
				}
				return out
			}
		case "save_list":
			do = func(tok string) string {
				l, _ := s.BlockList(lists[step.List])
				l.Rules = nil
				for _, r := range step.Rules {
					l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleKind(r.Kind), Value: r.Value})
				}
				_, err := s.SaveBlockList(l, tok)
				return protOutcome(err, e.now)
			}
		case "delete_list":
			do = func(tok string) string { return protOutcome(s.DeleteBlockList(lists[step.List], tok), e.now) }
		case "save_schedule", "set_schedule_raw":
			do = func(tok string) string {
				old, _ := s.schedule(schedules[step.Schedule.Name])
				sc := toSchedule(*step.Schedule, old)
				if step.Op == "set_schedule_raw" {
					if _, err := e.st.SaveSchedule(sc); err != nil {
						t.Fatal(err)
					}
					return protOutcome(s.reload(), e.now)
				}
				_, err := s.SaveSchedule(sc, tok)
				return protOutcome(err, e.now)
			}
		case "delete_schedule":
			do = func(tok string) string { return protOutcome(s.DeleteSchedule(schedules[step.Name], tok), e.now) }
		case "skip_today":
			do = func(tok string) string { return protOutcome(s.SkipScheduleToday(schedules[step.Name], tok), e.now) }
		case "pause":
			do = func(tok string) string {
				pol := s.Policy()
				var src policy.Source
				for _, x := range append(pol.Active, pol.Overridden...) {
					if name(x) == step.Source {
						src = x
					}
				}
				if src.Kind == "" {
					t.Fatalf("no source %s", step.Source)
				}
				return protOutcome(s.RequestOverride(src, step.Minutes, tok, "a reason"), e.now)
			}
		case "pause_all":
			do = func(tok string) string { return protOutcome(s.PauseAll(step.Minutes, tok), e.now) }
		case "start_focus_now":
			do = func(string) string {
				return protOutcome(s.StartManualFocus(lists[step.List], step.Minutes, model.Action(step.Block), step.Strict), e.now)
			}
		case "stop_focus_now":
			do = func(tok string) string { return protOutcome(s.StopManualFocus(tok), e.now) }
		case "quit":
			do = func(tok string) string { return protOutcome(s.CanQuit(tok), e.now) }
		default:
			t.Fatalf("step %d: unknown op %q", i, step.Op)
		}
		got := []string{do("")}
		if step.Unlock && strings.HasPrefix(got[0], "unlock:") {
			tok := unlockService(t, s, Action(strings.TrimPrefix(got[0], "unlock:")))
			got = append(got, do(tok))
		}
		if strings.Join(got, " | ") != strings.Join(step.Expect, " | ") {
			t.Errorf("step %d (%s): got %q, want %q", i, step.Op, got, step.Expect)
		}
		var ks []string
		for k := range step.Checks {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			if g := check(k); g != step.Checks[k] {
				t.Errorf("step %d (%s): %s is %q, want %q", i, step.Op, k, g, step.Checks[k])
			}
		}
	}
}
