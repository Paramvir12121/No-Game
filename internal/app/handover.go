package app

import (
	"time"

	"nogame/internal/policy"
	"nogame/internal/store"
)

// Voxel Study blocks while it is open (its docs/standalone-plan.md, phase 4,
// step 4f), with its own app watcher and website blocker, ported from
// No-Game's and run on the same tables. It says so in the shared setting
// voxel_blocks, naming its run (by when it started, as voxel_leads does) and
// which of the two it runs. While that names the Voxel Study run that is
// open, No-Game leaves those to it: its enforcer sees nothing to block, and
// its website blocking is given up (Voxel Study's blocker waits until
// No-Game's script is out of the setting, then puts its own in). The moment
// Voxel Study closes (its row in apps_open goes) or stops beating, or says it
// no longer blocks, No-Game blocks again, within a second. An older Voxel
// Study never says it blocks, so No-Game keeps blocking beside it.

const keyVoxelBlocks = "voxel_blocks"

type blocksJSON struct {
	StartedAt int64 `json:"started_at"`
	Apps      bool  `json:"apps"`
	Web       bool  `json:"web"`
}

// voxelBlocking reads what Voxel Study blocks now: apps, websites.
func (s *Service) voxelBlocking(now time.Time) (apps, web bool) {
	started, beat, ok, err := s.st.AppSeen(store.AppVoxel)
	if err != nil || !ok {
		return false, false
	}
	if d := now.Sub(time.Unix(beat, 0)); d > voxelOpenWithin || d < -voxelOpenWithin {
		return false, false
	}
	var b blocksJSON
	if has, err := s.st.SharedSetting(keyVoxelBlocks, &b); err != nil || !has || b.StartedAt != started {
		return false, false
	}
	return b.Apps, b.Web
}

// handOver runs each second: blocking is left to Voxel Study while it says
// it blocks, and taken back at once when it doesn't.
func (s *Service) handOver(now time.Time) {
	apps, web := s.voxelBlocking(now)
	s.mu.Lock()
	changed := apps != s.voxelApps || web != s.voxelWeb
	s.voxelApps, s.voxelWeb = apps, web
	s.mu.Unlock()
	if !changed {
		return
	}
	s.log.Info("blocking handed over", "voxel_study_blocks_apps", apps, "voxel_study_blocks_websites", web)
	s.enf.Wake() // its next look sees the change at once
	s.emit(Event{Kind: EvPolicy})
}

// VoxelBlocks reports what Voxel Study blocks now (apps, websites), so
// No-Game leaves it alone.
func (s *Service) VoxelBlocks() (apps, web bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.voxelApps, s.voxelWeb
}

// enforced is what the enforcer blocks: nothing while Voxel Study blocks
// the apps.
func (s *Service) enforced(now time.Time) policy.Policy {
	if apps, _ := s.VoxelBlocks(); apps {
		return policy.Policy{}
	}
	return s.resolve(now)
}
