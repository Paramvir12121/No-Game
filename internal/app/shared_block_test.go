package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// The shared block cases (testdata/block_cases.json) are the changes Voxel
// Study makes to blocking's tables itself (its docs/standalone-plan.md, step
// 4c): the requests its Blocking panel sends (a list added, renamed or
// deleted, a rule added or taken off, the list focus sessions block) and the
// timer's settings, each as No-Game carries it out with no unlock, and the
// changes waiting that come due. After each case the tables must hold exactly
// the rows given: the lists and rules, the changes waiting (their payloads
// byte for byte) and the settings named. Voxel Study runs a copy (pinned by the
// .sum) against its own writes (src-tauri/src/shared_block.rs). Change them in
// both repositories together. With UPDATE_BLOCK_CASES=1 the rows are written
// from what No-Game does, to be checked by eye.

type blockStep struct {
	Op       string                     `json:"op"` // request, settings, advance
	Kind     string                     `json:"kind"`
	List     string                     `json:"list"` // the list the request names ("missing": none)
	Name     string                     `json:"name"`
	RuleKind string                     `json:"rule_kind"`
	Value    string                     `json:"value"`
	Set      map[string]json.RawMessage `json:"set"`
	Minutes  int                        `json:"minutes"`
	Want     string                     `json:"want"`
	Made     []string                   `json:"made,omitempty"`
}

type blockRows struct {
	Lists    []blockListRow             `json:"lists"`
	Pending  []blockPendingRow          `json:"pending"`
	Settings map[string]json.RawMessage `json:"settings"`
}

type blockListRow struct {
	Name  string     `json:"name"`
	Color string     `json:"color"`
	Rules []protRule `json:"rules"`
}

type blockPendingRow struct {
	Kind    string `json:"kind"`
	Target  string `json:"target"`
	Key     string `json:"key"`
	Label   string `json:"label"`
	Payload string `json:"payload"`
	Created string `json:"created"`
	Due     string `json:"due"`
}

type blockCase struct {
	Name      string                     `json:"name"`
	Settings  map[string]json.RawMessage `json:"settings"`
	FocusList string                     `json:"focus_list"`
	Lists     []blockListRow             `json:"lists"`
	Schedules []protSchedule             `json:"schedules"`
	Timer     string                     `json:"timer"`
	TimerEnds string                     `json:"timer_ends"`
	Steps     []blockStep                `json:"steps"`
	// The settings to compare at the end (their JSON keys).
	Keys   []string  `json:"keys"`
	Expect blockRows `json:"expect"`
}

type blockCases struct {
	Now   string      `json:"now"`
	Cases []blockCase `json:"cases"`
}

const blockCasesPath = "testdata/block_cases.json"

func TestSharedBlockCases(t *testing.T) {
	platform.SetWindowsFolder(`C:\Windows`)
	raw, err := os.ReadFile(blockCasesPath)
	if err != nil {
		t.Fatal(err)
	}
	update := os.Getenv("UPDATE_BLOCK_CASES") == "1"
	if !update {
		sum, err := os.ReadFile(blockCasesPath + ".sum")
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(strings.ReplaceAll(string(raw), "\r\n", "\n"))) // as written: Git on Windows may check it out with CRLF
		if got, want := hex.EncodeToString(h[:]), strings.Fields(string(sum))[0]; got != want {
			t.Fatalf("block_cases.json changed without its .sum (%s, want %s): change both, and Voxel Study's copy", got, want)
		}
	}
	var cs blockCases
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatal(err)
	}
	for i := range cs.Cases {
		c := &cs.Cases[i]
		t.Run(c.Name, func(t *testing.T) {
			got := runBlockCase(t, cs.Now, c, update)
			if update {
				c.Expect = got
				return
			}
			a, _ := json.MarshalIndent(got, "", "  ")
			b, _ := json.MarshalIndent(c.Expect, "", "  ")
			if string(a) != string(b) {
				t.Errorf("the tables hold\n%s\nthe case says\n%s", a, b)
			}
		})
	}
	if update {
		out, err := json.MarshalIndent(cs, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, '\n')
		if err := os.WriteFile(blockCasesPath, out, 0o644); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(out)
		if err := os.WriteFile(blockCasesPath+".sum", []byte(hex.EncodeToString(h[:])+"  block_cases.json\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func runBlockCase(t *testing.T, nowText string, c *blockCase, update bool) blockRows {
	e := newEnv(t)
	s := e.s
	now, err := time.Parse(time.RFC3339, nowText)
	if err != nil {
		t.Fatal(err)
	}
	e.now = now.UTC()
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
		bl := model.BlockList{Name: l.Name, Color: l.Color}
		for _, r := range l.Rules {
			bl.Rules = append(bl.Rules, model.BlockRule{Kind: model.RuleKind(r.Kind), Value: r.Value})
		}
		bl, err := e.st.SaveBlockList(bl)
		if err != nil {
			t.Fatal(err)
		}
		lists[l.Name] = bl.ID
	}
	// The rules as made, named by list and place: a waiting change names them by id.
	tags := blockTags(t, e.st)
	for _, p := range c.Schedules {
		sc := model.Schedule{Title: p.Name, DaysMask: p.DaysMask, StartMin: p.StartMin, EndMin: p.EndMin, BlockListID: lists[p.List],
			Action: model.Action(p.Action), Strict: p.Strict, Enabled: p.Enabled, ValidFrom: p.ValidFrom, ValidUntil: p.ValidUntil,
			Exceptions: p.Exceptions, AutoStartFocus: p.AutoStartFocus}
		if _, err := e.st.SaveSchedule(sc); err != nil {
			t.Fatal(err)
		}
	}
	st := overlay(t, model.DefaultSettings(), c.Settings)
	st.FocusBlockListID = lists[c.FocusList]
	if err := e.st.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if err := s.reload(); err != nil {
		t.Fatal(err)
	}
	if c.Timer == "focus" {
		s.FocusStart(0)
		if fs := s.timer.State(); fs.EndsAt.UTC().Format(time.RFC3339) != c.TimerEnds {
			t.Fatalf("the timer ends %s, the case says %s", fs.EndsAt.UTC().Format(time.RFC3339), c.TimerEnds)
		}
	}
	for i := range c.Steps {
		step := &c.Steps[i]
		var got string
		var made []string
		switch step.Op {
		case "request":
			id := lists[step.List]
			if step.List == "missing" {
				id = 999999
			}
			p, _ := json.Marshal(BlockPayload{ID: id, Name: step.Name, Kind: step.RuleKind, Value: step.Value})
			newID, err := s.carryOutBlock(store.TaskRequest{Kind: step.Kind, Payload: string(p)})
			got = "ok"
			if err != nil {
				got = err.Error()
			} else if step.Kind == BlockReqListAdd {
				lists[step.Name] = newID
			}
		case "settings":
			got = "ok"
			if err := blockRefusal(s.SaveSettings(overlay(t, s.Settings(), step.Set), "")); err != nil {
				got = err.Error()
			}
		case "advance":
			e.now = e.now.Add(time.Duration(step.Minutes) * time.Minute)
			before := len(notesGot(e.n))
			s.applyDue(e.now)
			made = append(made, notesGot(e.n)[before:]...)
			got = "ok"
		default:
			t.Fatalf("unknown op %q", step.Op)
		}
		if update {
			step.Want, step.Made = got, made
			continue
		}
		if got != step.Want {
			t.Fatalf("step %d (%s %s): %q, the case says %q", i, step.Op, step.Kind, got, step.Want)
		}
		if strings.Join(made, "|") != strings.Join(step.Made, "|") {
			t.Fatalf("step %d: made %q, the case says %q", i, made, step.Made)
		}
	}
	return blockDump(t, e.st, lists, tags, c.Keys)
}

// blockTags names each rule's id by its list and place ("Games.0").
func blockTags(t *testing.T, st *store.Store) map[int64]string {
	ls, err := st.BlockLists()
	if err != nil {
		t.Fatal(err)
	}
	tags := map[int64]string{}
	for _, l := range ls {
		for i, r := range l.Rules {
			tags[r.ID] = fmt.Sprintf("%s.%d", l.Name, i)
		}
	}
	return tags
}

// blockDump reads the rows back, ids written as the names the case uses.
func blockDump(t *testing.T, st *store.Store, lists map[string]int64, tags map[int64]string, keys []string) blockRows {
	names := map[int64]string{}
	for n, id := range lists {
		names[id] = n
	}
	var out blockRows
	ls, err := st.BlockLists()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		row := blockListRow{Name: l.Name, Color: l.Color, Rules: []protRule{}}
		for _, r := range l.Rules {
			row.Rules = append(row.Rules, protRule{Kind: string(r.Kind), Value: r.Value})
		}
		out.Lists = append(out.Lists, row)
	}
	ps, err := st.PendingChanges()
	if err != nil {
		t.Fatal(err)
	}
	out.Pending = []blockPendingRow{}
	for _, p := range ps {
		payload := p.Payload
		for id, tag := range tags {
			payload = strings.ReplaceAll(payload, fmt.Sprintf(`{"ID":%d,"ListID"`, id), fmt.Sprintf(`{"ID":"#%s","ListID"`, tag))
		}
		for id, n := range names {
			payload = strings.ReplaceAll(payload, fmt.Sprintf(`{"ID":%d,"Name"`, id), fmt.Sprintf(`{"ID":"#%s","Name"`, n))
			payload = strings.ReplaceAll(payload, fmt.Sprintf(`"ListID":%d,`, id), fmt.Sprintf(`"ListID":"#%s",`, n))
		}
		if p.Kind == model.PendingSetting && p.Key == "focus_block_list_id" {
			var id int64
			if json.Unmarshal([]byte(payload), &id) == nil && names[id] != "" {
				payload = `"#` + names[id] + `"`
			}
		}
		target := fmt.Sprint(p.Target)
		if n, ok := names[p.Target]; ok {
			target = "#" + n
		}
		out.Pending = append(out.Pending, blockPendingRow{Kind: string(p.Kind), Target: target, Key: p.Key, Label: p.Label, Payload: payload,
			Created: p.CreatedAt.UTC().Format(time.RFC3339), Due: p.DueAt.UTC().Format(time.RFC3339)})
	}
	var m map[string]json.RawMessage
	raw, ok, err := st.GetKV("settings")
	if err != nil || !ok {
		t.Fatalf("settings: %v %v", ok, err)
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	out.Settings = map[string]json.RawMessage{}
	sort.Strings(keys)
	for _, k := range append([]string{"focus_block_list_id"}, keys...) {
		v := m[k]
		if k == "focus_block_list_id" {
			var id int64
			json.Unmarshal(v, &id)
			if n, ok := names[id]; ok {
				v = json.RawMessage(`"#` + n + `"`)
			}
		}
		out.Settings[k] = v
	}
	return out
}

func notesGot(n *notes) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.got...)
}
