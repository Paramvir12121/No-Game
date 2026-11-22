package ui

import "nogame/internal/model"

// Helpers only the tests use, kept out of the app.

// tracks returns the library in its order.
func (c *musicCtl) tracks() []model.MusicTrack { return c.tracksOf(srcAll) }

// visible reports whether the panel is up.
func (s *sheetLayer) visible() bool { return s.on }

// openTasks returns open tasks for selectors.
func (u *UI) openTasks() []model.Task {
	all, _ := u.svc.Tasks()
	var out []model.Task
	for _, t := range all {
		if t.Status == model.TaskTodo || t.Status == model.TaskDoing {
			out = append(out, t)
		}
	}
	return out
}

// validate says which number is missing or out of range, if one is, on
// either tab. Saving it anyway would quietly put the default back.
func (p *settingsPage) validate() error {
	for _, t := range formTabs {
		if err := p.validateTab(t); err != nil {
			return err
		}
	}
	return nil
}

// save saves the changes of both tabs.
func (p *settingsPage) save() { p.saveThen(func() {}) }

// changed lists the settings whose fields show as changed (for tests).
func (p *settingsPage) changed() []string {
	var out []string
	for _, m := range p.marks {
		if m.look.Theme.(changedInk).on {
			out = append(out, m.key)
		}
	}
	return out
}
