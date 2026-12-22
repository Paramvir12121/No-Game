package app

import (
	"errors"
	"reflect"
	"strings"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/store"
)

// Tasks, notes and settings: either app writes them (Voxel Study's
// docs/standalone-plan.md, phase 3); blocking's lists, waiting changes and
// settings too, from its step 4c. Voxel Study changes the shared rows
// itself, by No-Game's rules, while No-Game is closed or follows its timer;
// it moves the shared change counters (revs) on as it does, and No-Game,
// open beside it, shows the change: the lists, the notes, the Stats. Each
// update made here to something typed (a note, a task's dialog) checks that
// the row is still what was read: if Voxel Study changed it meanwhile, its
// change stands and this one is not written over it.

// watchTogether runs each second: what Voxel Study changed is shown anew.
func (s *Service) watchTogether() {
	revs, err := s.st.Revs()
	if err != nil {
		return
	}
	last := s.lastRevs
	s.lastRevs = revs
	if last == nil {
		s.lastVillager = s.villager()
		return
	}
	moved := func(names ...string) bool {
		for _, n := range names {
			if revs[n] != last[n] {
				return true
			}
		}
		return false
	}
	if moved("tasks", "subtasks", "task_log") {
		s.emit(Event{Kind: EvTasks})
	}
	if moved("notes") {
		s.emit(Event{Kind: EvNotes})
	}
	// Voxel Study's habits and goals: not shown here, but its phone app has
	// them, so a linked one is told to sync.
	if moved("habits") {
		s.dataChanged()
	}
	if moved("focus_sessions") {
		s.emit(Event{Kind: EvTime})
	}
	if moved("shared_settings") {
		s.adoptTaskSettings()
		s.watchVillager()
	}
	// Tracking & data, changed in Voxel Study's Settings: categories
	// given, recorded time deleted. The minute the tracker holds unwritten
	// is dropped (all of it: which app or site was deleted isn't said), so
	// deleted time doesn't come back with its next write.
	if moved("usage_deleted") {
		s.trk.ForgetApp("")
		s.trk.ForgetSite("")
	}
	if moved("usage", "usage_deleted") {
		s.emit(Event{Kind: EvSettings})
	}
	// Blocking (step 4c): the lists, the changes waiting and the settings,
	// changed in Voxel Study by the same rules, are read again and used.
	if moved("settings") {
		s.adoptStoredSettings()
	}
	// Unlocks made in Voxel Study's window (step 4g): the history and the
	// set to type next (longer with each one today) are read anew.
	if moved("unlocks") {
		s.emit(Event{Kind: EvUnlocks})
	}
	if moved("block_lists", "pending_changes", "settings") {
		s.logged("reading blocking Voxel Study changed", s.reload())
		s.reloadPending()
		s.emit(Event{Kind: EvLists})
		s.emit(Event{Kind: EvSchedules})
		s.enf.Wake()
	}
}

// adoptStoredSettings takes up the settings as Voxel Study saved them (the
// timer's lengths and mode, the list focus sessions block): what saving
// them here does, but the saving and starting with Windows (which Voxel
// Study doesn't change).
func (s *Service) adoptStoredSettings() {
	s.setMu.Lock()
	defer s.setMu.Unlock()
	st, err := s.st.Settings()
	if err != nil {
		s.log.Warn("reading the settings Voxel Study changed", "err", err)
		return
	}
	if reflect.DeepEqual(st, s.Settings()) {
		return
	}
	s.mu.Lock()
	s.settings = st
	s.mu.Unlock()
	s.timer.SetConfig(focus.ConfigFrom(st))
	s.publishTimerSettings(st)
	s.trk.Configure(st.TrackActivity, time.Duration(st.IdleMin)*time.Minute)
	s.configureSites(st)
	s.enf.SetInterval(time.Duration(st.PollSeconds) * time.Second)
	s.emit(Event{Kind: EvSettings})
}

// voxelTaskSetting returns the task list's setting as Voxel Study last
// changed it (ticking a task's last sub-task ticks the task off); ok is
// false when No-Game wrote it last.
func (s *Service) voxelTaskSetting() (on, ok bool) {
	var ts TaskSettings
	by, has, err := s.st.SharedSettingBy("tasks", &ts)
	if err != nil || !has || by != store.AppVoxel {
		return false, false
	}
	return ts.SubtasksCompleteTask, true
}

// adoptTaskSettings takes up the task list's setting as Voxel Study changed it.
func (s *Service) adoptTaskSettings() {
	on, ok := s.voxelTaskSetting()
	st := s.Settings()
	if !ok || st.SubtasksCompleteTask == on {
		return
	}
	st.SubtasksCompleteTask = on
	if err := s.SaveSettings(st, ""); err != nil {
		s.log.Warn("taking up the task setting Voxel Study changed", "err", err)
	}
}

// ErrChangedElsewhere: what was being changed here was changed in Voxel
// Study meanwhile; its change stands.
var ErrChangedElsewhere = errors.New("it was changed in Voxel Study meanwhile, so it is shown as it is now")

// SaveNoteOver saves what was typed in a note that was shown as wasTitle
// and wasBody, as SaveNote does, unless it was changed elsewhere since
// (the title is checked only with checkTitle: Home's editor has none):
// then nothing is written and ErrChangedElsewhere is returned.
func (s *Service) SaveNoteOver(id int64, wasTitle, wasBody string, checkTitle bool, title, body string) error {
	n, err := s.Note(id)
	if err != nil {
		return err
	}
	if n.Body != wasBody || (checkTitle && n.Title != strings.TrimSpace(wasTitle)) {
		return ErrChangedElsewhere
	}
	return s.SaveNote(id, title, body)
}

// SaveTaskOver saves a task edited from was (its dialog's fields), unless
// those fields were changed elsewhere since: then ErrChangedElsewhere.
func (s *Service) SaveTaskOver(was, t model.Task) (model.Task, error) {
	if t.ID != 0 {
		now, err := s.st.Task(t.ID)
		if err != nil {
			return t, err
		}
		if now.Title != was.Title || now.Notes != was.Notes || now.EstimatePomos != was.EstimatePomos || now.Recurrence != was.Recurrence ||
			now.Priority != was.Priority || !now.DueAt.Equal(was.DueAt) {
			return t, ErrChangedElsewhere
		}
	}
	return s.SaveTask(t)
}
