package app

import (
	"errors"
	"strings"

	"nogame/internal/model"
	"nogame/internal/store"
)

// Tasks, notes and settings: either app writes them (Voxel Study's
// docs/standalone-plan.md, phase 3). Voxel Study changes the shared rows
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
	if moved("focus_sessions") {
		s.emit(Event{Kind: EvTime})
	}
	if moved("shared_settings") {
		s.adoptTaskSettings()
	}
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
