package enforcer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
)

// The shared enforcer cases (testdata/enforcer_cases.json) are the app
// watcher step by step: processes start, end and come back, the rules and
// actions change, time passes, and after each poll the cases say how long
// the loop waits, whether it took a snapshot, which processes it closed (in
// order) and minimized, and the block events it reported. Voxel Study runs a
// copy (pinned by the .sum) against its port (src-tauri/src/block/enforcer.rs,
// its docs/standalone-plan.md step 4d). Change them in both repositories
// together. With UPDATE_ENFORCER_CASES=1 the results are written from what
// this enforcer does, to be checked by eye.

type encProc struct {
	PID       uint32 `json:"pid"`
	PPID      uint32 `json:"ppid"`
	Exe       string `json:"exe"`
	Original  string `json:"original,omitempty"`
	Path      string `json:"path,omitempty"`
	Created   *int64 `json:"created,omitempty"` // seconds from the case's start; none: the fake's own (the PID's second of 1970)
	Windows   int    `json:"windows,omitempty"`
	Protected bool   `json:"protected,omitempty"` // closing it is refused
}

type encRule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type encList struct {
	Name  string    `json:"name"`
	Rules []encRule `json:"rules"`
}

type encSchedule struct {
	Title  string `json:"title"`
	Start  int    `json:"start_min"`
	End    int    `json:"end_min"`
	List   string `json:"list"`
	Action string `json:"action"`
}

type encExpect struct {
	WaitMs    int64    `json:"wait_ms"`
	Scanned   bool     `json:"scanned"`
	Killed    []uint32 `json:"killed"`
	Minimized []uint32 `json:"minimized"`
	// "exe pid action ok|failed source:id title created"
	Events []string `json:"events"`
}

type encStep struct {
	Op      string     `json:"op"` // add, remove, restore, advance, action, rule, path_fails, interval, tick
	Procs   []encProc  `json:"procs,omitempty"`
	PID     uint32     `json:"pid,omitempty"`
	Windows int        `json:"windows,omitempty"`
	Ms      int64      `json:"ms,omitempty"`
	Action  string     `json:"action,omitempty"`
	List    string     `json:"list,omitempty"`
	Rule    *encRule   `json:"rule,omitempty"`
	N       int        `json:"n,omitempty"`
	Expect  *encExpect `json:"expect,omitempty"`
}

type encCase struct {
	Name          string       `json:"name"`
	WindowsFolder string       `json:"windows_folder"`
	Lists         []encList    `json:"lists"`
	Schedule      *encSchedule `json:"schedule"`
	SelfPID       uint32       `json:"self_pid"`
	Steps         []encStep    `json:"steps"`
}

type encCases struct {
	Start string    `json:"start"`
	Cases []encCase `json:"cases"`
}

// failingPaths fails ImagePath the next n times, as Windows can right as a
// process starts.
type failingPaths struct {
	*platform.Fake
	n int
}

func (f *failingPaths) ImagePath(pid uint32) (string, error) {
	if f.n > 0 {
		f.n--
		return "", platform.ErrAccessDenied
	}
	return f.Fake.ImagePath(pid)
}

func TestSharedEnforcerCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/enforcer_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	update := os.Getenv("UPDATE_ENFORCER_CASES") == "1"
	if !update {
		sum, err := os.ReadFile("testdata/enforcer_cases.json.sum")
		if err != nil {
			t.Fatal(err)
		}
		got := sha256.Sum256([]byte(strings.ReplaceAll(string(raw), "\r\n", "\n"))) // as written: Git on Windows may check it out with CRLF
		if want := strings.Fields(string(sum))[0]; hex.EncodeToString(got[:]) != want {
			t.Fatalf("enforcer_cases.json changed without its .sum: run with UPDATE_ENFORCER_CASES=1, check it, and copy both to Voxel Study")
		}
	}
	var all encCases
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	start, err := time.Parse(time.RFC3339, all.Start)
	if err != nil {
		t.Fatal(err)
	}
	for ci := range all.Cases {
		c := &all.Cases[ci]
		t.Run(c.Name, func(t *testing.T) {
			folder := c.WindowsFolder
			if folder == "" {
				folder = `C:\Windows`
			}
			defer platform.SetWindowsFolder(folder)()
			runEnforcerCase(t, start, c, update)
		})
	}
	if update {
		b, err := json.MarshalIndent(all, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		b = append(b, '\n')
		if err := os.WriteFile("testdata/enforcer_cases.json", b, 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		line := hex.EncodeToString(sum[:]) + "  enforcer_cases.json\n"
		if err := os.WriteFile("testdata/enforcer_cases.json.sum", []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func runEnforcerCase(t *testing.T, start time.Time, c *encCase, update bool) {
	fake := platform.NewFake()
	ctl := &failingPaths{Fake: fake}
	ids := map[string]int64{}
	in := policy.Input{Now: start, Lists: map[int64]model.BlockList{}}
	for i, l := range c.Lists {
		id := int64(i + 1)
		ids[l.Name] = id
		bl := model.BlockList{ID: id, Name: l.Name}
		for _, r := range l.Rules {
			bl.Rules = append(bl.Rules, model.BlockRule{ListID: id, Kind: model.RuleKind(r.Kind), Value: r.Value})
		}
		in.Lists[id] = bl
	}
	if s := c.Schedule; s != nil {
		in.Schedules = []model.Schedule{{ID: 7, Title: s.Title, Enabled: true, DaysMask: model.AllDays,
			StartMin: s.Start, EndMin: s.End, BlockListID: ids[s.List], Action: model.Action(s.Action)}}
	}
	var events []Event
	e := New(Options{
		Controller: ctl,
		Resolve:    func(now time.Time) policy.Policy { in.Now = now; return policy.Resolve(in) },
		Now:        func() time.Time { return in.Now },
		OnEvent:    func(ev Event) { events = append(events, ev) },
		SelfPID:    c.SelfPID,
	})
	for si := range c.Steps {
		st := &c.Steps[si]
		switch st.Op {
		case "add":
			for _, p := range st.Procs {
				fp := platform.FakeProc{Proc: platform.Proc{PID: p.PID, PPID: p.PPID, Exe: p.Exe, Original: p.Original},
					Path: p.Path, Windows: p.Windows, Protected: p.Protected}
				if p.Created != nil {
					fp.Created = start.Add(time.Duration(*p.Created) * time.Second)
				}
				fake.Add(fp)
			}
		case "remove": // it ended on its own
			n := len(fake.Killed)
			fake.Terminate(st.PID)
			fake.Killed = fake.Killed[:n]
		case "restore":
			fake.Restore(st.PID, st.Windows)
		case "advance":
			in.Now = in.Now.Add(time.Duration(st.Ms) * time.Millisecond)
		case "action":
			in.Schedules[0].Action = model.Action(st.Action)
		case "rule":
			id := ids[st.List]
			l := in.Lists[id]
			l.Rules = append(l.Rules, model.BlockRule{ListID: id, Kind: model.RuleKind(st.Rule.Kind), Value: st.Rule.Value})
			in.Lists[id] = l
		case "path_fails":
			ctl.n = st.N
		case "interval":
			e.SetInterval(time.Duration(st.Ms) * time.Millisecond)
		case "tick":
			k, m, ev, snaps := len(fake.Killed), len(fake.Minimized), len(events), fake.Snapshots
			wait := e.Tick()
			got := encExpect{WaitMs: wait.Milliseconds(), Scanned: fake.Snapshots > snaps,
				Killed: append([]uint32{}, fake.Killed[k:]...), Minimized: append([]uint32{}, fake.Minimized[m:]...), Events: []string{}}
			for _, x := range events[ev:] {
				got.Events = append(got.Events, eventLine(x))
			}
			if update {
				st.Expect = &got
				continue
			}
			if st.Expect == nil {
				t.Fatalf("step %d: a tick without its expect", si)
			}
			want, _ := json.Marshal(st.Expect)
			have, _ := json.Marshal(got)
			if string(want) != string(have) {
				t.Errorf("step %d:\n got %s\nwant %s", si, have, want)
			}
		default:
			t.Fatalf("step %d: unknown op %q", si, st.Op)
		}
	}
}

func eventLine(e Event) string {
	ok := "ok"
	if !e.OK {
		ok = "failed"
	}
	return fmt.Sprintf("%s %d %s %s %s:%d %s %s", e.Exe, e.PID, e.Action, ok, e.Source, e.SourceID, e.Title,
		e.ProcCreatedAt.UTC().Format(time.RFC3339))
}
