package app

// Voxel Study's villager on the phone (docs/FINAL_BUILD.md, row 52): the
// phone's does what the one on the computer does. Voxel Study keeps the
// activity chosen there in the shared setting voxel_villager; the timer's
// view carries it to the phone (TimerView.Villager). It stays as last said
// while Voxel Study is closed.

const keyVoxelVillager = "voxel_villager"

type villagerJSON struct {
	Activity string `json:"activity"`
	Rests    bool   `json:"rests"` // it can't be done this season
}

// villager is what Voxel Study last said; the zero value if it never did.
// The phone's own core has none: it hears the computer's.
func (s *Service) villager() villagerJSON {
	var v villagerJSON
	if s.companion {
		return v
	}
	if has, err := s.st.SharedSetting(keyVoxelVillager, &v); err != nil || !has {
		return villagerJSON{}
	}
	return v
}

// watchVillager tells the phones watching the timer when the villager's
// activity changed.
func (s *Service) watchVillager() {
	v := s.villager()
	if v == s.lastVillager {
		return
	}
	s.lastVillager = v
	s.emit(Event{Kind: EvFocus, Focus: s.timer.State()})
}
