package app

import (
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/store"
)

// StrictActive reports whether a strict block is active at now, reading
// the database without side effects. The installer and uninstaller use it
// (through --uninstall-check) while the app itself may still be running.
func StrictActive(st *store.Store, now time.Time) (bool, error) {
	scheds, err := st.Schedules()
	if err != nil {
		return false, err
	}
	ls, err := st.BlockLists()
	if err != nil {
		return false, err
	}
	ov, err := st.ActiveOverrides(now)
	if err != nil {
		return false, err
	}
	lists := map[int64]model.BlockList{}
	for _, l := range ls {
		lists[l.ID] = l
	}
	in := policy.Input{Now: now, Schedules: scheds, Lists: lists, Overrides: ov}
	var m policy.ManualInput
	if ok, err := st.GetJSON(kvManual, &m); err == nil && ok {
		in.Manual = &m
	}
	return policy.Resolve(in).Strict(), nil
}
