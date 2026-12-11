-- compatible: yes
-- The timer both apps show, its settings, and requests to it. Additive only.

-- The running timer: one row. state is No-Game's timer state as JSON
-- (focus.State; docs/shared-database.md describes it). rev goes up with
-- each change; updated_by says which app made it ('nogame' or 'voxel').
CREATE TABLE IF NOT EXISTS timer (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    state      TEXT    NOT NULL DEFAULT '',
    rev        INTEGER NOT NULL DEFAULT 0,
    updated_by TEXT    NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO timer (id) VALUES (1);

-- Settings both apps use, as JSON by key: 'timer' holds the timer's lengths
-- and habits, published by No-Game.
CREATE TABLE IF NOT EXISTS shared_settings (
    key        TEXT    PRIMARY KEY,
    value      TEXT    NOT NULL,
    updated_by TEXT    NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL DEFAULT 0
);

-- Requests to the timer from the other app while No-Game runs: No-Game
-- carries them out with its own timer (and its own unlock rules), and
-- writes when and how ('ok', or why not) in done_at and result.
CREATE TABLE IF NOT EXISTS timer_requests (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    kind    TEXT    NOT NULL,
    arg     INTEGER NOT NULL DEFAULT 0,
    sent_by TEXT    NOT NULL,
    sent_at INTEGER NOT NULL,
    done_at INTEGER,
    result  TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS timer_requests_open ON timer_requests (done_at);
