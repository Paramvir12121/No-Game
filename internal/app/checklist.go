package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/tasks"
)

// ResolveTask turns what the user typed ("Vocab deck", "Essay #french")
// into a task ID: an open task with the same title is reused, otherwise a
// new task is created. Empty text means no task (0).
func (s *Service) ResolveTask(text string) (int64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	p, err := tasks.ParseQuickAdd(text, s.now())
	if err != nil {
		p = tasks.Parsed{Title: text} // not quick-add syntax: use it verbatim
	}
	var projectID int64
	if p.Project != "" {
		proj, err := s.st.ProjectByName(p.Project)
		if err != nil {
			return 0, err
		}
		projectID = proj.ID
	}
	all, err := s.st.Tasks()
	if err != nil {
		return 0, err
	}
	for _, t := range all {
		open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
		if open && strings.EqualFold(t.Title, p.Title) && (p.Project == "" || t.ProjectID == projectID) {
			return t.ID, nil
		}
	}
	t, err := s.SaveTask(model.Task{Title: p.Title, ProjectID: projectID, Priority: p.Priority,
		EstimatePomos: p.EstimatePomos, DueAt: p.Due, Recurrence: p.Recurrence})
	return t.ID, err
}

// TaskTitle returns the title of a task, or "" when id is 0 or unknown.
func (s *Service) TaskTitle(id int64) string {
	if id == 0 {
		return ""
	}
	t, err := s.st.Task(id)
	if err != nil {
		return ""
	}
	return t.Title
}

// Checklist returns the dashboard checklist for a project (-1 = all tasks):
// open tasks plus the ones ticked today, in display order.
func (s *Service) Checklist(projectID int64) ([]model.Task, error) {
	all, err := s.st.Tasks()
	if err != nil {
		return nil, err
	}
	today := stats.StartOfDay(s.now())
	var out []model.Task
	for _, t := range all {
		if projectID >= 0 && t.ProjectID != projectID {
			continue
		}
		open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
		doneToday := t.Status == model.TaskDone && !t.CompletedAt.Before(today)
		if open || doneToday {
			out = append(out, t)
		}
	}
	return out, nil
}

// ResetChecks unticks the tasks ticked today in a project (-1 = all).
// Repeating tasks are skipped: ticking them already created the next one.
func (s *Service) ResetChecks(projectID int64) (int, error) {
	list, err := s.Checklist(projectID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range list {
		if t.Status != model.TaskDone || t.Recurrence != "" {
			continue
		}
		t.Status, t.CompletedAt = model.TaskTodo, time.Time{}
		if _, err := s.st.SaveTask(t); err != nil {
			return n, err
		}
		n++
	}
	s.emit(Event{Kind: EvTasks})
	return n, nil
}

// backgroundExts are the image formats the UI can decode.
var backgroundExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true}

// SetBackground copies an image into the data folder (so it keeps working
// if the original moves) and makes it the window background.
func (s *Service) SetBackground(src string) error {
	ext := strings.ToLower(filepath.Ext(src))
	if !backgroundExts[ext] {
		return fmt.Errorf("pick a PNG or JPEG image")
	}
	dir := filepath.Join(s.dataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, fmt.Sprintf("background-%d%s", s.now().UnixNano(), ext))
	if err := copyFile(src, dst); err != nil {
		return err
	}
	st := s.Settings()
	old := st.BackgroundImage
	st.BackgroundImage = dst
	if err := s.SaveSettings(st, ""); err != nil {
		os.Remove(dst)
		return err
	}
	s.removeManagedBackground(old)
	return nil
}

// ClearBackground goes back to the built-in gradient.
func (s *Service) ClearBackground() error {
	st := s.Settings()
	old := st.BackgroundImage
	st.BackgroundImage = ""
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	s.removeManagedBackground(old)
	return nil
}

// removeManagedBackground deletes a background file only if it is one of
// our copies inside the data folder.
func (s *Service) removeManagedBackground(path string) {
	if path == "" {
		return
	}
	dir := filepath.Join(s.dataDir, "backgrounds")
	if rel, err := filepath.Rel(dir, path); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
		os.Remove(path)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}
