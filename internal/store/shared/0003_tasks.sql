-- compatible: yes
-- Requests to change the task list from the other app while No-Game runs:
-- No-Game carries them out with its own task rules (the history, the
-- timer's task, sync) and writes when and how in done_at and result, and
-- for an added task its id in task_id. Additive only.
CREATE TABLE IF NOT EXISTS task_requests (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    kind    TEXT    NOT NULL,
    payload TEXT    NOT NULL DEFAULT '',
    sent_by TEXT    NOT NULL,
    sent_at INTEGER NOT NULL,
    done_at INTEGER,
    result  TEXT    NOT NULL DEFAULT '',
    task_id INTEGER
);
CREATE INDEX IF NOT EXISTS task_requests_open ON task_requests (done_at);
