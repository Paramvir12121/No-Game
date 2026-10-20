package app

import (
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/schedule"
	"nogame/internal/store"
)

// StrictActive reports whether a strict block is protected at now: on, or
// starting within Settings.ProtectLeadMin (strict blocks can't be paused),
// reading the database without side effects. The installer and
// uninstaller use it (through --uninstall-check) while the app itself may
// still be running.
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
	if policy.Resolve(in).Strict() {
		return true, nil
	}
	set, err := st.Settings()
	if err != nil {
		return false, err
	}
	lead := time.Duration(set.ProtectLeadMin) * time.Minute
	for _, sc := range scheds {
		if !sc.Strict {
			continue
		}
		for _, w := range schedule.Windows(sc, now, now.Add(lead)) {
			if w.End.After(now) && w.Start.Before(now.Add(lead)) {
				return true, nil
			}
		}
	}
	return false, nil
}
