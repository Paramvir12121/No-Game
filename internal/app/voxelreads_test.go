package app

import (
	"testing"
	"time"

	"nogame/internal/store"
)

// A Voxel Study that works the stats out itself (voxel_reads, naming its
// run) isn't sent them; an older one (no voxel_reads) or another run's claim
// still is.
func TestStatsLeftToVoxelStudyThatReadsThem(t *testing.T) {
	e := newEnv(t)
	started := e.now.Add(-time.Hour)
	published := func(why string) bool {
		t.Helper()
		if _, err := e.st.DB().Exec(`DELETE FROM shared_settings WHERE key = 'stats'`); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.Add(2 * statsEvery)
		if err := e.st.AppBeat(store.AppVoxel, 42, started, e.now); err != nil {
			t.Fatal(err)
		}
		e.s.shareTimer(e.now)
		var v any
		has, err := e.st.SharedSetting("stats", &v)
		if err != nil {
			t.Fatal(why, err)
		}
		return has
	}
	if !published("an older Voxel Study") {
		t.Fatal("an older Voxel Study (no voxel_reads) gets the stats")
	}
	reads := func(at time.Time, stats bool) {
		if err := e.st.SetSharedSetting(keyVoxelReads, readsJSON{StartedAt: at.Unix(), Stats: stats}, store.AppVoxel, e.now); err != nil {
			t.Fatal(err)
		}
	}
	reads(started, true)
	if published("Voxel Study reads them") {
		t.Fatal("published for a Voxel Study that works them out itself")
	}
	reads(started.Add(-time.Minute), true)
	if !published("another run's claim") {
		t.Fatal("another run's voxel_reads kept the stats from this one")
	}
	reads(started, false)
	if !published("stats not read") {
		t.Fatal("a voxel_reads without the stats kept them")
	}
}

func TestBlockingLeftToVoxelStudyThatReadsIt(t *testing.T) {
	e := newEnv(t)
	started := e.now.Add(-time.Hour)
	published := func(why string) bool {
		t.Helper()
		if _, err := e.st.DB().Exec(`DELETE FROM shared_settings WHERE key = 'blocking'`); err != nil {
			t.Fatal(err)
		}
		e.s.lastBlocking = "" // as if something changed, so it is written when it is published
		e.now = e.now.Add(2 * blockingEvery)
		if err := e.st.AppBeat(store.AppVoxel, 42, started, e.now); err != nil {
			t.Fatal(err)
		}
		e.s.shareTimer(e.now)
		var v any
		has, err := e.st.SharedSetting("blocking", &v)
		if err != nil {
			t.Fatal(why, err)
		}
		return has
	}
	if !published("an older Voxel Study") {
		t.Fatal("an older Voxel Study (no voxel_reads) gets the blocking")
	}
	reads := func(at time.Time, r readsJSON) {
		r.StartedAt = at.Unix()
		if err := e.st.SetSharedSetting(keyVoxelReads, r, store.AppVoxel, e.now); err != nil {
			t.Fatal(err)
		}
	}
	reads(started, readsJSON{Stats: true, Blocking: true})
	if published("Voxel Study reads it") {
		t.Fatal("published for a Voxel Study that works the blocking out itself")
	}
	reads(started.Add(-time.Minute), readsJSON{Stats: true, Blocking: true})
	if !published("another run's claim") {
		t.Fatal("another run's voxel_reads kept the blocking from this one")
	}
	reads(started, readsJSON{Stats: true})
	if !published("blocking not read") {
		t.Fatal("a voxel_reads with the stats only (step 5a) kept the blocking")
	}
}
