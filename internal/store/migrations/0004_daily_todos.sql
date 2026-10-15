-- Tasks are now daily tasks (a repeat rule naming weekdays, ticked off once
-- per day) or to-dos (done once, maybe with a due date). Projects are gone.
-- task_log records what happened to tasks each day: done or missed. It
-- keeps the title, so the history survives deleting a task.
CREATE TABLE task_log (
    id      INTEGER PRIMARY KEY,
    task_id INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
    title   TEXT NOT NULL,
    daily   INTEGER NOT NULL DEFAULT 0,
    day     TEXT NOT NULL,   -- YYYY-MM-DD, local time
    status  TEXT NOT NULL CHECK (status IN ('done', 'missed')),
    at      INTEGER NOT NULL
);
CREATE UNIQUE INDEX task_log_once ON task_log (task_id, day, status);
CREATE INDEX task_log_day ON task_log (day);

UPDATE tasks SET project_id = NULL;
DELETE FROM projects;
-- "Every N days" has no weekdays: those tasks become every day.
UPDATE tasks SET recurrence = 'daily' WHERE recurrence LIKE 'every:%';
-- The rest (history and old repeats) is converted in Go: see store.go.
