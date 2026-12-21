package app

import (
	"testing"

	"nogame/internal/store"
)

// The timer's view says what Voxel Study's villager does, and the phones
// watching are told when that changes (and only then).
func TestVillagerInTheTimersView(t *testing.T) {
	e := newEnv(t)
	told := 0
	e.s.Subscribe(func(ev Event) {
		if ev.Kind == EvFocus {
			told++
		}
	})
	e.s.watchTogether() // the first look
	if v := e.s.TimerView(e.now); v.Villager != "" || v.VillagerRests {
		t.Fatalf("never said, yet: %+v", v)
	}
	say := func(activity string, rests bool) {
		t.Helper()
		if err := e.st.SetSharedSetting(keyVoxelVillager, villagerJSON{activity, rests}, store.AppVoxel, e.now); err != nil {
			t.Fatal(err)
		}
		e.s.watchTogether()
	}
	say("fishing", false)
	if v := e.s.TimerView(e.now); v.Villager != "fishing" || v.VillagerRests || told != 1 {
		t.Fatalf("fishing: %+v, told %d times", v, told)
	}
	say("fishing", false)
	if told != 1 {
		t.Fatalf("told %d times of one change", told)
	}
	say("gardening", true)
	if v := e.s.TimerView(e.now); v.Villager != "gardening" || !v.VillagerRests || told != 2 {
		t.Fatalf("gardening, resting: %+v, told %d times", v, told)
	}
	if _, err := e.st.DB().Exec(`UPDATE shared_settings SET value = 'not json' WHERE key = ?`, keyVoxelVillager); err != nil {
		t.Fatal(err)
	}
	if v := e.s.TimerView(e.now); v.Villager != "" {
		t.Fatalf("unreadable: %+v", v)
	}
}
