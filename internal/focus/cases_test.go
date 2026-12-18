package focus

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
)

// The shared timer cases (testdata/timer_cases.json): the rules Voxel Study's
// timer must keep too. The file is the same in both repositories, as the sum
// in timer_cases.sum (kept in both) says.

type caseConfig struct {
	Mode            *string `json:"mode"`
	FocusMin        *int    `json:"focus_min"`
	ShortBreakMin   *int    `json:"short_break_min"`
	LongBreakMin    *int    `json:"long_break_min"`
	LongBreakEvery  *int    `json:"long_break_every"`
	AutoStartBreaks *bool   `json:"auto_start_breaks"`
	AutoStartFocus  *bool   `json:"auto_start_focus"`
	FlowMaxFocusMin *int    `json:"flow_max_focus_min"`
	FlowMaxBreakMin *int    `json:"flow_max_break_min"`
	FlowEarnEvery   *int    `json:"flow_earn_every_sec"`
	FlowMinFocusMin *int    `json:"flow_min_focus_min"`
	FlowLongBreak   *int    `json:"flow_long_break_min"`
	FlowLongAfter   *int    `json:"flow_long_after_min"`
	FlowKeepHours   *int    `json:"flow_keep_hours"`
}

// over returns c with o's settings over it.
func (c caseConfig) over(o caseConfig) caseConfig {
	if o.Mode != nil {
		c.Mode = o.Mode
	}
	for _, p := range [][2]**int{{&c.FocusMin, &o.FocusMin}, {&c.ShortBreakMin, &o.ShortBreakMin}, {&c.LongBreakMin, &o.LongBreakMin},
		{&c.LongBreakEvery, &o.LongBreakEvery}, {&c.FlowMaxFocusMin, &o.FlowMaxFocusMin}, {&c.FlowMaxBreakMin, &o.FlowMaxBreakMin},
		{&c.FlowEarnEvery, &o.FlowEarnEvery}, {&c.FlowMinFocusMin, &o.FlowMinFocusMin}, {&c.FlowLongBreak, &o.FlowLongBreak},
		{&c.FlowLongAfter, &o.FlowLongAfter}, {&c.FlowKeepHours, &o.FlowKeepHours}} {
		if *p[1] != nil {
			*p[0] = *p[1]
		}
	}
	if o.AutoStartBreaks != nil {
		c.AutoStartBreaks = o.AutoStartBreaks
	}
	if o.AutoStartFocus != nil {
		c.AutoStartFocus = o.AutoStartFocus
	}
	return c
}

func (c caseConfig) config() Config {
	m := func(p *int) time.Duration { return time.Duration(*p) * time.Minute }
	return Config{Focus: m(c.FocusMin), Short: m(c.ShortBreakMin), Long: m(c.LongBreakMin), LongEvery: *c.LongBreakEvery,
		AutoStartBreaks: *c.AutoStartBreaks, AutoStartFocus: *c.AutoStartFocus, Mode: Mode(*c.Mode),
		Flow: FlowConfig{MaxFocus: m(c.FlowMaxFocusMin), MaxBreak: m(c.FlowMaxBreakMin), EarnEvery: time.Duration(*c.FlowEarnEvery) * time.Second,
			MinFocus: m(c.FlowMinFocusMin), Long: m(c.FlowLongBreak), LongAfter: m(c.FlowLongAfter), Keep: time.Duration(*c.FlowKeepHours) * time.Hour}}
}

type caseStep struct {
	Op     string         `json:"op"`
	Arg    int64          `json:"arg"`
	Secs   int64          `json:"secs"`
	Text   string         `json:"text"`
	Config caseConfig     `json:"config"`
	Expect map[string]any `json:"expect"`
}

type caseSession struct {
	Kind      string `json:"kind"`
	Mode      string `json:"mode"`
	Task      int64  `json:"task"`
	Planned   int    `json:"planned"`
	Actual    int    `json:"actual"`
	Paused    int    `json:"paused"`
	Completed bool   `json:"completed"`
	Reason    string `json:"reason"`
	Open      bool   `json:"open"`
}

type caseEntry struct {
	Task  int64 `json:"task"`
	Start int64 `json:"start"`
	End   int64 `json:"end"`
	Secs  int   `json:"secs"`
}

type caseReturn struct {
	Break   string `json:"break"`
	Ended   int64  `json:"ended"`
	Closed  int64  `json:"closed"`
	Outcome string `json:"outcome"`
}

type timerCase struct {
	Name     string        `json:"name"`
	Config   caseConfig    `json:"config"`
	Steps    []caseStep    `json:"steps"`
	Sessions []caseSession `json:"sessions"`
	Entries  []caseEntry   `json:"entries"`
	Returns  []caseReturn  `json:"returns"`
}

type caseFile struct {
	Defaults caseConfig  `json:"defaults"`
	Cases    []timerCase `json:"cases"`
}

// caseStore is memStore with each session's last heartbeat, for a restart.
type caseStore struct {
	*memStore
	beat  map[int64]time.Time
	order []int64
}

func (c *caseStore) StartFocusSession(f model.FocusSession) (model.FocusSession, error) {
	f, err := c.memStore.StartFocusSession(f)
	c.beat[f.ID] = f.StartedAt
	c.order = append(c.order, f.ID)
	return f, err
}
func (c *caseStore) FinishFocusSession(f model.FocusSession) error {
	c.beat[f.ID] = f.EndedAt
	cur := c.sessions[f.ID]
	cur.TaskID = f.TaskID
	c.sessions[f.ID] = cur
	return c.memStore.FinishFocusSession(f)
}
func (c *caseStore) HeartbeatFocusSession(id int64, at time.Time, task int64) error {
	c.beat[id] = at
	return c.memStore.HeartbeatFocusSession(id, at, task)
}

func TestSharedTimerCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/timer_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("testdata/timer_cases.sum")
	if err != nil {
		t.Fatal(err)
	}
	got := sha256.Sum256([]byte(strings.ReplaceAll(string(raw), "\r\n", "\n"))) // as written: Git on Windows may check it out with CRLF
	if want := strings.TrimSpace(string(sum)); hex.EncodeToString(got[:]) != want {
		t.Fatalf("timer_cases.json has sum %s, timer_cases.sum says %s: the cases must change in both apps (and the sum in both)", hex.EncodeToString(got[:]), want)
	}
	var file caseFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) { runCase(t, file.Defaults.over(c.Config), c) })
	}
}

func runCase(t *testing.T, conf caseConfig, c timerCase) {
	base := time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)
	m := &caseStore{memStore: newMem(), beat: map[int64]time.Time{}}
	now := base
	clock := func() time.Time { return now }
	tm := New(conf.config(), m, clock, nil)
	secs := func(d time.Duration) float64 { return d.Seconds() }
	for i, s := range c.Steps {
		switch s.Op {
		case "wait":
			for left := time.Duration(s.Secs) * time.Second; left > 0; {
				step := min(left, 30*time.Second)
				now, left = now.Add(step), left-step
				tm.Tick()
			}
		case "jump":
			now = now.Add(time.Duration(s.Secs) * time.Second)
		case "tick":
			tm.Tick()
		case "start":
			tm.Start(s.Arg)
		case "start_focus":
			tm.StartFocusIn(Mode(s.Text), s.Arg)
		case "pause":
			tm.Pause()
		case "pause_at":
			tm.PauseAt(now.Add(-time.Duration(s.Secs) * time.Second))
		case "resume":
			tm.Resume()
		case "resume_counting":
			tm.ResumeCounting()
		case "skip":
			tm.Skip()
		case "stop":
			tm.Stop(s.Text)
		case "extend":
			tm.Extend(time.Duration(s.Arg) * time.Minute)
		case "set_task":
			tm.SetTask(s.Arg)
		case "release_task":
			tm.ReleaseTask(s.Arg)
		case "take_break":
			tm.TakeBreak(s.Arg == 1)
		case "end_break":
			tm.EndBreak()
		case "done_for_now":
			tm.DoneForNow()
		case "config":
			conf = conf.over(s.Config)
			tm.SetConfig(conf.config())
		case "restart":
			now = now.Add(time.Duration(s.Secs) * time.Second)
			b, err := json.Marshal(m.saved)
			if err != nil {
				t.Fatal(err)
			}
			var st State
			if err := json.Unmarshal(b, &st); err != nil {
				t.Fatal(err)
			}
			tm = New(conf.config(), m, clock, nil)
			tm.Restore(st, m.beat[st.SessionID])
		case "":
		default:
			t.Fatalf("step %d: no op %q", i, s.Op)
		}
		st := tm.State()
		for k, want := range s.Expect {
			var have any
			switch k {
			case "phase":
				have = string(st.Phase)
			case "next":
				have = string(st.Next)
			case "paused":
				have = st.Paused
			case "mode":
				have = string(st.Mode)
			case "cycle":
				have = float64(st.Cycle)
			case "task":
				have = float64(st.TaskID)
			case "remaining":
				have = math.Floor(secs(st.Remaining(now)))
			case "wait":
				have = st.Wait.On()
			case "restart_at":
				have = !st.Wait.RestartAt.IsZero()
			case "bank_breaks":
				have = math.Round(secs(st.Bank.Breaks.sum()))
			case "bank_focus":
				have = math.Round(secs(st.Bank.Focus.sum()))
			case "bank_long":
				have = math.Round(secs(st.Bank.Long.D))
			default:
				t.Fatalf("step %d: no expectation %q", i, k)
			}
			if have != want {
				t.Errorf("step %d (%s): %s is %v, want %v", i, s.Op, k, have, want)
			}
		}
	}
	var sessions []caseSession
	for _, id := range m.order {
		f := m.sessions[id]
		cs := caseSession{Kind: string(f.Kind), Mode: f.Mode, Task: f.TaskID, Planned: f.PlannedSec, Open: f.EndedAt.IsZero()}
		if !cs.Open {
			cs.Actual, cs.Paused, cs.Completed, cs.Reason = f.ActualSec, f.PausedSec, f.Completed, f.InterruptReason
		}
		sessions = append(sessions, cs)
	}
	at := func(x time.Time) int64 { return int64(x.Sub(base) / time.Second) }
	var entries []caseEntry
	for _, e := range m.entries {
		entries = append(entries, caseEntry{Task: e.TaskID, Start: at(e.Start), End: at(e.End), Secs: e.Seconds})
	}
	var returns []caseReturn
	for _, r := range m.returns {
		returns = append(returns, caseReturn{Break: string(r.Break), Ended: at(r.EndedAt), Closed: at(r.ClosedAt), Outcome: string(r.Outcome)})
	}
	same := func(what string, have, want any) {
		h, _ := json.Marshal(have)
		w, _ := json.Marshal(want)
		if string(h) != string(w) && !(string(h) == "null" && string(w) == "[]") {
			t.Errorf("%s:\n have %s\n want %s", what, h, w)
		}
	}
	same("sessions", sessions, c.Sessions)
	same("entries", entries, c.Entries)
	same("returns", returns, c.Returns)
}

// A state as Voxel Study writes it (src/timer/engine.ts encodeNg): No-Game reads every part of it.
func TestStateAsVoxelStudyWritesIt(t *testing.T) {
	const raw = `{"phase":"short_break","next":"focus","paused":false,"started_at":"2026-10-06T09:00:00.250Z","ends_at":"2026-10-06T09:05:00.250Z","paused_at":"0001-01-01T00:00:00Z","paused_total":0,"run_start":"2026-10-06T09:00:00.250Z","recorded":0,"planned":300000000000,"cycle":0,"task_id":4,"session_id":9,"mode":"flow","bank":{"breaks":[{"d":300000000000,"at":"2026-10-06T09:00:00.250Z"}],"long":{"d":600000000000,"at":"2026-10-06T09:00:00.250Z"},"focus":[{"d":1500000000000,"at":"2026-10-06T09:00:00.250Z"}]},"wait":{"break":"short_break","ended_at":"2026-10-06T08:59:59.250Z","restart_at":"2026-10-06T09:00:59.250Z"}}`
	var st State
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 6, 9, 0, 0, 250e6, time.UTC)
	var want State
	want.Phase, want.Next, want.Mode = model.PhaseShortBreak, model.PhaseFocus, ModeFlow
	want.StartedAt, want.EndsAt, want.RunStart, want.Planned = at, at.Add(5*time.Minute), at, 5*time.Minute
	want.TaskID, want.SessionID = 4, 9
	want.Bank.Breaks.add(5*time.Minute, at)
	want.Bank.Long = Lot{10 * time.Minute, at}
	want.Bank.Focus.add(25*time.Minute, at)
	want.Wait = Wait{Break: model.PhaseShortBreak, EndedAt: at.Add(-time.Second), RestartAt: at.Add(59 * time.Second)}
	// (Times compare by instant: JSON's carry no monotonic reading and may be in another zone.)
	norm := func(s State) string { b, _ := json.Marshal(s); return string(b) }
	if norm(st) != norm(want) {
		t.Fatalf("read\n %s\nwant\n %s", norm(st), norm(want))
	}
}
