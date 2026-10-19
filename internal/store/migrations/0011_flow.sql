-- A focus phase belongs to a timer: '' for Pomodoro, 'flow' for Flow (focus
-- counts up and earns break time). Existing phases are Pomodoro.
ALTER TABLE focus_sessions ADD COLUMN mode TEXT NOT NULL DEFAULT '';
