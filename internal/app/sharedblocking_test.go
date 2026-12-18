package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

func blockReq(t *testing.T, e *env, kind string, p BlockPayload) int64 {
	t.Helper()
	b, _ := json.Marshal(p)
	id, err := e.st.SendTaskRequest(kind, string(b), store.AppVoxel, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func blockResult(t *testing.T, e *env, id int64) store.TaskRequest {
	t.Helper()
	r, err := e.st.TaskRequest(id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func published(t *testing.T, e *env) (PublishedBlocking, bool) {
	t.Helper()
	var pb PublishedBlocking
	ok, err := e.st.SharedSetting("blocking", &pb)
	if err != nil {
		t.Fatal(err)
	}
	return pb, ok
}

func voxelOpen(t *testing.T, e *env) {
	t.Helper()
	if err := e.st.AppBeat(store.AppVoxel, os.Getpid(), e.now, e.now); err != nil {
		t.Fatal(err)
	}
}

// What is blocked is published only while Voxel Study is open, and kept up to date.
func TestBlockingIsPublishedWhileVoxelStudyIsOpen(t *testing.T) {
	e := newEnv(t)
	l, err := e.s.SaveBlockList(model.BlockList{Name: "Games", Rules: []model.BlockRule{{Kind: model.RuleExeName, Value: "steam.exe"}, {Kind: model.RuleWebsite, Value: "youtube.com"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if _, ok := published(t, e); ok {
		t.Fatal("published with Voxel Study closed")
	}
	voxelOpen(t, e)
	e.s.shareTimer(e.now)
	pb, ok := published(t, e)
	if !ok {
		t.Fatal("not published")
	}
	var games *PublishedBlockList
	for i := range pb.Lists {
		if pb.Lists[i].ID == l.ID {
			games = &pb.Lists[i]
		}
	}
	if games == nil || len(games.Rules) != 2 || games.Rules[0].Value != "steam.exe" || games.Rules[1].Kind != "website" {
		t.Fatalf("lists: %+v", pb.Lists)
	}
	if pb.FocusListID != e.s.Settings().FocusBlockListID {
		t.Fatalf("focus list %d, want %d", pb.FocusListID, e.s.Settings().FocusBlockListID)
	}
	// A block is counted, and is among the latest.
	e.st.RecordBlockEvent(model.BlockEvent{At: e.now, Exe: "steam.exe", PID: 7, ProcCreatedAt: e.now, Action: model.ActionTerminate, Source: model.SourceFocus, OK: true})
	e.now = e.now.Add(3 * time.Second)
	voxelOpen(t, e)
	e.s.shareTimer(e.now)
	pb, _ = published(t, e)
	if pb.BlockedToday != 1 || len(pb.Recent) != 1 || pb.Recent[0].Name != "steam.exe" || pb.Recent[0].Site || pb.Recent[0].Source != "focus" {
		t.Fatalf("blocked: %d %+v", pb.BlockedToday, pb.Recent)
	}
}

// Voxel Study's changes to the lists are made with No-Game's own list code.
func TestBlockRequestsChangeTheLists(t *testing.T) {
	e := newEnv(t)
	add := blockReq(t, e, BlockReqListAdd, BlockPayload{Name: " Study time "})
	e.s.shareTimer(e.now)
	r := blockResult(t, e, add)
	if r.Result != "ok" || r.TaskID == 0 {
		t.Fatalf("add: %+v", r)
	}
	id := r.TaskID
	blockReq(t, e, BlockReqRuleAdd, BlockPayload{ID: id, Kind: "exe_name", Value: "Steam.exe"})
	blockReq(t, e, BlockReqRuleAdd, BlockPayload{ID: id, Kind: "website", Value: "https://www.Reddit.com/r/all"})
	sys := blockReq(t, e, BlockReqRuleAdd, BlockPayload{ID: id, Kind: "exe_name", Value: "explorer.exe"})
	blockReq(t, e, BlockReqListRename, BlockPayload{ID: id, Name: "Study"})
	e.s.shareTimer(e.now)
	if r := blockResult(t, e, sys); r.Result == "ok" {
		t.Fatal("a system process was added")
	}
	l, _ := e.s.BlockList(id)
	if l.Name != "Study" || len(l.Rules) != 2 || l.Rules[1].Kind != model.RuleWebsite || l.Rules[1].Value != "reddit.com" {
		t.Fatalf("list: %+v", l)
	}
	blockReq(t, e, BlockReqRuleRemove, BlockPayload{ID: id, Kind: "exe_name", Value: "steam.exe"})
	focus := blockReq(t, e, BlockReqFocusList, BlockPayload{ID: id})
	e.s.shareTimer(e.now)
	if l, _ = e.s.BlockList(id); len(l.Rules) != 1 {
		t.Fatalf("after taking one off: %+v", l.Rules)
	}
	if r := blockResult(t, e, focus); r.Result != "ok" || e.s.Settings().FocusBlockListID != id {
		t.Fatalf("focus list: %+v, set %d", r, e.s.Settings().FocusBlockListID)
	}
	del := blockReq(t, e, BlockReqListDelete, BlockPayload{ID: id})
	e.s.shareTimer(e.now)
	if _, ok := e.s.BlockList(id); ok || blockResult(t, e, del).Result != "ok" || e.s.Settings().FocusBlockListID != 0 {
		t.Fatalf("deleted: %+v focus %d", blockResult(t, e, del), e.s.Settings().FocusBlockListID)
	}
	gone := blockReq(t, e, BlockReqRuleAdd, BlockPayload{ID: id, Kind: "exe_name", Value: "x.exe"})
	e.s.shareTimer(e.now)
	if r := blockResult(t, e, gone); !strings.Contains(r.Result, "isn't there") {
		t.Fatalf("a deleted list: %+v", r)
	}
}

// Loosening from Voxel Study takes what it takes in No-Game: with an unlock
// asked for, taking rules off the focus list is refused (the unlock is made in
// No-Game), while adding rules applies at once.
func TestBlockRequestsKeepTheProtection(t *testing.T) {
	e := newEnv(t)
	l, err := e.s.SaveBlockList(model.BlockList{Name: "Games", Rules: []model.BlockRule{{Value: "steam.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	tune(t, e, func(st *model.Settings) { st.FocusBlockListID = l.ID })
	tune(t, e, func(st *model.Settings) { st.ChallengeLen = 10 })
	if !e.s.FrictionOn() {
		t.Skip("no friction at this level")
	}
	off := blockReq(t, e, BlockReqRuleRemove, BlockPayload{ID: l.ID, Kind: "exe_name", Value: "steam.exe"})
	on := blockReq(t, e, BlockReqRuleAdd, BlockPayload{ID: l.ID, Kind: "exe_name", Value: "epicgameslauncher.exe"})
	none := blockReq(t, e, BlockReqFocusList, BlockPayload{ID: 0})
	e.s.shareTimer(e.now)
	if r := blockResult(t, e, off); !strings.Contains(r.Result, "unlock") {
		t.Fatalf("taking a rule off: %+v", r)
	}
	if r := blockResult(t, e, on); r.Result != "ok" {
		t.Fatalf("adding a rule: %+v", r)
	}
	if r := blockResult(t, e, none); r.Result == "ok" || e.s.Settings().FocusBlockListID != l.ID {
		t.Fatalf("turning focus blocking off: %+v", r)
	}
	got, _ := e.s.BlockList(l.ID)
	if len(got.Rules) != 2 {
		t.Fatalf("rules: %+v", got.Rules)
	}
}
