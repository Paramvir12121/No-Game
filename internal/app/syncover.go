package app

import (
	"errors"
	"time"

	"nogame/internal/store"
)

// Voxel Study serves the paired phone while it is open (its
// docs/shared-database.md, "The phone"), as this computer: with the same
// identity, paired devices and port, all in the shared database, so a phone
// paired in either app is paired in both. As with blocking (handover.go),
// each app says its part in a shared setting, naming its run:
//   - nogame_sync_yields: this run of No-Game makes way. Voxel Study serves
//     beside an open No-Game only once this says so (an older one never does,
//     and keeps the phone);
//   - voxel_syncs: whether the Voxel Study open now serves the phone.
//
// While it does, No-Game's server and its announcement on the network are
// stopped; they start again within a second of Voxel Study closing.

const (
	keyVoxelSyncs       = "voxel_syncs"
	keyNoGameSyncYields = "nogame_sync_yields"
)

type voxelSyncsJSON struct {
	StartedAt int64 `json:"started_at"`
	Serves    bool  `json:"serves"`
}

var errVoxelSyncs = errors.New("Voxel Study is open and syncs with the phone: pair it there, in Settings › Phone, or close Voxel Study")

// sayYieldsSync tells Voxel Study that this No-Game makes way for it.
func (s *Service) sayYieldsSync() {
	s.logged("saying that No-Game makes way for Voxel Study's sync",
		s.st.SetSharedSetting(keyNoGameSyncYields, leadsJSON{StartedAt: s.startedAt.Unix()}, store.AppNoGame, s.now()))
}

// voxelSyncing reports whether Voxel Study is open and serves the phone.
func (s *Service) voxelSyncing(now time.Time) bool {
	started, beat, ok, err := s.st.AppSeen(store.AppVoxel)
	if err != nil || !ok {
		return false
	}
	if d := now.Sub(time.Unix(beat, 0)); d > voxelOpenWithin || d < -voxelOpenWithin {
		return false
	}
	var v voxelSyncsJSON
	has, err := s.st.SharedSetting(keyVoxelSyncs, &v)
	return err == nil && has && v.Serves && v.StartedAt == started
}

// syncHandOver runs each second: the phone is left to Voxel Study while it
// serves it, and served here again once it doesn't.
func (s *Service) syncHandOver(now time.Time) {
	voxel := s.voxelSyncing(now)
	s.sync.mu.Lock()
	changed := voxel != s.sync.handed
	s.sync.handed = voxel
	s.sync.mu.Unlock()
	if !changed {
		return
	}
	s.log.Info("sync with the phone handed over", "voxel_study_serves", voxel)
	if voxel {
		s.stopSyncServer()
	} else {
		s.logged("starting the sync server", s.startSyncServer(false))
	}
	s.emit(Event{Kind: EvSettings}) // Settings › Devices says who serves
}

// VoxelSyncs reports whether Voxel Study serves the phone now.
func (s *Service) VoxelSyncs() bool {
	s.sync.mu.Lock()
	defer s.sync.mu.Unlock()
	return s.sync.handed
}
