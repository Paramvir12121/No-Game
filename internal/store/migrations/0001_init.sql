-- All timestamps are UTC unix seconds. NULL means "not set".

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE apps (
    id           INTEGER PRIMARY KEY,
    display_name TEXT NOT NULL DEFAULT '',
    exe_name     TEXT NOT NULL UNIQUE,
    category     TEXT NOT NULL DEFAULT 'neutral'
                 CHECK (category IN ('productive', 'neutral', 'distracting'))
);

CREATE TABLE block_lists (
    id    INTEGER PRIMARY KEY,
    name  TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT ''
);

CREATE TABLE block_rules (
    id      INTEGER PRIMARY KEY,
    list_id INTEGER NOT NULL REFERENCES block_lists (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL DEFAULT 'exe_name' CHECK (kind IN ('exe_name', 'exe_path', 'glob')),
    value   TEXT NOT NULL
);
CREATE INDEX block_rules_list ON block_rules (list_id);

CREATE TABLE projects (
    id       INTEGER PRIMARY KEY,
    name     TEXT NOT NULL,
    color    TEXT NOT NULL DEFAULT '',
    archived INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE tasks (
    id             INTEGER PRIMARY KEY,
    project_id     INTEGER REFERENCES projects (id) ON DELETE SET NULL,
    title          TEXT NOT NULL,
    notes          TEXT NOT NULL DEFAULT '',
    priority       INTEGER NOT NULL DEFAULT 0,
    estimate_pomos INTEGER NOT NULL DEFAULT 0,
    due_at         INTEGER,
    status         TEXT NOT NULL DEFAULT 'todo',
    sort_order     REAL NOT NULL DEFAULT 0,
    recurrence     TEXT NOT NULL DEFAULT '',
    created_at     INTEGER NOT NULL,
    completed_at   INTEGER,
    reminded_at    INTEGER
);
CREATE INDEX tasks_status ON tasks (status);

CREATE TABLE schedules (
    id               INTEGER PRIMARY KEY,
    title            TEXT NOT NULL,
    color            TEXT NOT NULL DEFAULT '',
    days_mask        INTEGER NOT NULL,
    start_min        INTEGER NOT NULL,
    end_min          INTEGER NOT NULL,
    valid_from       TEXT NOT NULL DEFAULT '',
    valid_until      TEXT NOT NULL DEFAULT '',
    block_list_id    INTEGER REFERENCES block_lists (id) ON DELETE SET NULL,
    action           TEXT NOT NULL DEFAULT 'terminate',
    task_id          INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
    auto_start_focus INTEGER NOT NULL DEFAULT 0,
    strict           INTEGER NOT NULL DEFAULT 0,
    enabled          INTEGER NOT NULL DEFAULT 1,
    priority         INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE schedule_exceptions (
    schedule_id INTEGER NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
    date        TEXT NOT NULL,
    PRIMARY KEY (schedule_id, date)
);

CREATE TABLE overrides (
    id         INTEGER PRIMARY KEY,
    source     TEXT NOT NULL,
    source_id  INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    until_at   INTEGER NOT NULL,
    reason     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX overrides_until ON overrides (until_at);

CREATE TABLE focus_sessions (
    id               INTEGER PRIMARY KEY,
    task_id          INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
    kind             TEXT NOT NULL,
    planned_sec      INTEGER NOT NULL,
    started_at       INTEGER NOT NULL,
    ended_at         INTEGER,
    actual_sec       INTEGER NOT NULL DEFAULT 0,
    paused_sec       INTEGER NOT NULL DEFAULT 0,
    completed        INTEGER NOT NULL DEFAULT 0,
    interrupt_reason TEXT NOT NULL DEFAULT '',
    heartbeat_at     INTEGER
);
CREATE INDEX focus_sessions_started ON focus_sessions (started_at);

CREATE TABLE time_entries (
    id           INTEGER PRIMARY KEY,
    task_id      INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
    source       TEXT NOT NULL,
    source_id    INTEGER NOT NULL DEFAULT 0,
    start_at     INTEGER NOT NULL,
    end_at       INTEGER,
    seconds      INTEGER NOT NULL DEFAULT 0,
    heartbeat_at INTEGER
);
CREATE INDEX time_entries_start ON time_entries (start_at);

CREATE TABLE block_events (
    id              INTEGER PRIMARY KEY,
    at              INTEGER NOT NULL,
    exe             TEXT NOT NULL,
    pid             INTEGER NOT NULL,
    proc_created_at INTEGER NOT NULL,
    action          TEXT NOT NULL,
    source          TEXT NOT NULL,
    source_id       INTEGER NOT NULL DEFAULT 0,
    ok              INTEGER NOT NULL,
    UNIQUE (pid, proc_created_at, action)
);
CREATE INDEX block_events_at ON block_events (at);

CREATE TABLE app_usage (
    day     TEXT NOT NULL,
    exe     TEXT NOT NULL,
    seconds INTEGER NOT NULL,
    PRIMARY KEY (day, exe)
);
