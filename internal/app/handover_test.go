package app

import (
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// Voxel Study blocks while it is open and says so: No-Game's enforcer sees
// nothing to block and its website blocking is given up; an older Voxel
// Study (no voxel_blocks), another run's claim, or one that stopped beating
// leave No-Game blocking; and the moment Voxel Study closes No-Game blocks
// again.
func TestHandsBlockingToVoxelStudy(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sys := &fakeSysProxy{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	s, err := New(Options{Store: st, Controller: platform.NewFake(), Notifier: &notes{}, Now: func() time.Time { return now }, SystemProxy: sys})
	if err != nil {
		t.Fatal(err)
	}
	relax(t, s)
	if err := s.web.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.web.Stop()
	l, err := s.SaveBlockList(model.BlockList{Name: "Both", Rules: []model.BlockRule{
		{Kind: model.RuleWebsite, Value: "youtube.com"}, {Kind: model.RuleExeName, Value: "steam.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartManualFocus(l.ID, 30, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	pass := func() {
		s.handOver(now)
		s.syncWeb(now)
	}
	noGameBlocks := func(apps, web bool, why string) {
		t.Helper()
		if got := !s.enforced(now).Empty(); got != apps {
			t.Fatalf("%s: No-Game blocks apps %v, want %v", why, got, apps)
		}
		if got := strings.Contains(sys.get(), "/nogame.pac"); got != web {
			t.Fatalf("%s: No-Game's script in the setting %v (%q), want %v", why, got, sys.get(), web)
		}
		if s.resolve(now).Empty() {
			t.Fatalf("%s: the block itself is gone", why)
		}
	}
	pass()
	noGameBlocks(true, true, "Voxel Study closed")

	db := st.DB()
	if _, err := db.Exec(`INSERT INTO apps_open (app, pid, started_at, beat_at) VALUES ('voxel', 7, 100, ?)`, now.Unix()); err != nil {
		t.Fatal(err)
	}
	pass()
	noGameBlocks(true, true, "an older Voxel Study, which never says it blocks")

	claim := func(started int64, apps, web bool) {
		t.Helper()
		if err := st.SetSharedSetting(keyVoxelBlocks, blocksJSON{StartedAt: started, Apps: apps, Web: web}, store.AppVoxel, now); err != nil {
			t.Fatal(err)
		}
	}
	claim(99, true, true)
	pass()
	noGameBlocks(true, true, "a claim of another run of Voxel Study")

	claim(100, true, true)
	pass()
	noGameBlocks(false, false, "Voxel Study blocks both")
	if a, w := s.VoxelBlocks(); !a || !w {
		t.Fatal("not said to the dashboard")
	}

	claim(100, false, true)
	pass()
	noGameBlocks(true, false, "Voxel Study blocks websites only")
	claim(100, true, false)
	pass()
	noGameBlocks(false, true, "Voxel Study blocks apps only")

	claim(100, true, true)
	pass()
	now = now.Add(20 * time.Second) // no beat since
	pass()
	noGameBlocks(true, true, "Voxel Study stopped beating")

	if _, err := db.Exec(`UPDATE apps_open SET beat_at = ? WHERE app = 'voxel'`, now.Unix()); err != nil {
		t.Fatal(err)
	}
	pass()
	noGameBlocks(false, false, "beating again")
	if _, err := db.Exec(`DELETE FROM apps_open WHERE app = 'voxel'`); err != nil {
		t.Fatal(err)
	}
	pass()
	noGameBlocks(true, true, "Voxel Study closed")
}
