package app

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"nogame/internal/store"
)

// Voxel Study serves the paired phone while it is open and says so: No-Game
// says it makes way, stops its server, and starts it again when Voxel Study
// closes, or stops beating. An older Voxel Study, and another run's claim,
// leave the phone to No-Game.
func TestHandsSyncToVoxelStudy(t *testing.T) {
	oldPort, oldAddrs := SyncPort, SyncAddrs
	SyncPort = 0
	SyncAddrs = func(port int) []string { return []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(port))} }
	t.Cleanup(func() { SyncPort, SyncAddrs = oldPort, oldAddrs })
	e := newEnv(t)
	s, db := e.s, e.st.DB()
	t.Cleanup(s.stopSyncServer)
	now := time.Now()

	s.sayYieldsSync()
	var y leadsJSON
	if has, err := e.st.SharedSetting("nogame_sync_yields", &y); !has || err != nil || y.StartedAt != s.startedAt.Unix() {
		t.Fatalf("making way isn't said: %v %v %+v", has, err, y)
	}
	if _, err := db.Exec(`INSERT INTO devices (id, name, kind, self, cert_sha256) VALUES ('p', 'Pixel 8', ?, 0, 'ab')`, store.DeviceAndroid); err != nil {
		t.Fatal(err)
	}
	if err := s.startSyncServer(false); err != nil {
		t.Fatal(err)
	}
	told := 0
	s.Subscribe(func(e Event) {
		if e.Kind == EvSettings {
			told++
		}
	})
	serves := func(want bool, why string) {
		t.Helper()
		s.syncHandOver(now)
		s.sync.mu.Lock()
		got := s.sync.ln != nil
		s.sync.mu.Unlock()
		if got != want || s.VoxelSyncs() == want {
			t.Fatalf("%s: No-Game serves %v, want %v (said %v)", why, got, want, s.VoxelSyncs())
		}
	}
	claim := func(started int64, on bool) {
		t.Helper()
		if err := e.st.SetSharedSetting(keyVoxelSyncs, voxelSyncsJSON{StartedAt: started, Serves: on}, store.AppVoxel, now); err != nil {
			t.Fatal(err)
		}
	}
	serves(true, "Voxel Study closed")
	if _, err := db.Exec(`INSERT INTO apps_open (app, pid, started_at, beat_at) VALUES ('voxel', 7, 100, ?)`, now.Unix()); err != nil {
		t.Fatal(err)
	}
	serves(true, "an older Voxel Study")
	claim(99, true)
	serves(true, "a claim of another run")
	claim(100, false)
	serves(true, "Voxel Study doesn't serve")

	claim(100, true)
	serves(false, "Voxel Study serves")
	serves(false, "still")
	if told != 1 {
		t.Fatalf("the screens were told %d times", told)
	}
	// Nothing starts it meanwhile, and a phone is paired there.
	if err := s.startSyncServer(false); err != nil || s.sync.ln != nil {
		t.Fatalf("started beside Voxel Study: %v", err)
	}
	if _, err := s.PairPhone(func(string, string) bool { return true }); err == nil || !strings.Contains(err.Error(), "Voxel Study is open") {
		t.Fatalf("pairing here meanwhile: %v", err)
	}

	db.Exec(`UPDATE apps_open SET beat_at = ? WHERE app = 'voxel'`, now.Unix()-60)
	serves(true, "Voxel Study stopped beating")
	db.Exec(`UPDATE apps_open SET beat_at = ? WHERE app = 'voxel'`, now.Unix())
	serves(false, "Voxel Study is back")
	db.Exec(`DELETE FROM apps_open WHERE app = 'voxel'`)
	serves(true, "Voxel Study closed again")
}
