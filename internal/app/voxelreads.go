package app

import (
	"time"

	"nogame/internal/store"
)

// Voxel Study works out what No-Game used to publish for it from the tables
// itself (its docs/standalone-plan.md, phase 5): the stats from step 5a, the
// Blocking panel's view (with the apps and websites it suggests) from 5b. It
// says so in the shared setting voxel_reads, naming its run (by when it
// started, as voxel_leads and voxel_blocks do) and what it reads itself.
// While that names the Voxel Study run that is open, No-Game doesn't publish
// those for it. An older Voxel Study never says so, and gets them published
// as before.

const keyVoxelReads = "voxel_reads"

type readsJSON struct {
	StartedAt int64 `json:"started_at"`
	Stats     bool  `json:"stats"`
	Blocking  bool  `json:"blocking"`
}

// voxelReads reads what the open Voxel Study works out itself: the stats, the blocking.
func (s *Service) voxelReads(now time.Time) (stats, blocking bool) {
	started, beat, ok, err := s.st.AppSeen(store.AppVoxel)
	if err != nil || !ok {
		return false, false
	}
	if d := now.Sub(time.Unix(beat, 0)); d > voxelOpenWithin || d < -voxelOpenWithin {
		return false, false
	}
	var r readsJSON
	if has, err := s.st.SharedSetting(keyVoxelReads, &r); err != nil || !has || r.StartedAt != started {
		return false, false
	}
	return r.Stats, r.Blocking
}
