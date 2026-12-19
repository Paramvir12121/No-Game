-- compatible: yes
-- The history Voxel Study's blocker and timer write becomes shared with it
-- (its docs/standalone-plan.md, phase 5, step 5c): what was blocked
-- (block_events), the time records (time_entries) and coming back from
-- breaks (break_returns). Either app writes them, by the same rules.
--
-- In No-Game's file they are already there, made by No-Game's own migrations
-- (1, 15 and 16): each statement here is IF NOT EXISTS, so there it makes
-- nothing and every row stays exactly as it is. In a file of Voxel Study's
-- own they are made here, in the same shape (without the phone-sync
-- triggers, which need No-Game's sync tables). Additive only.

CREATE TABLE IF NOT EXISTS time_entries (
    id           INTEGER PRIMARY KEY,
    task_id      INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
    source       TEXT NOT NULL,
    source_id    INTEGER NOT NULL DEFAULT 0,
    start_at     INTEGER NOT NULL,
    end_at       INTEGER,
    seconds      INTEGER NOT NULL DEFAULT 0,
    heartbeat_at INTEGER,
    uid          TEXT,
    changed_at   INTEGER,
    changed_by   TEXT,
    device_id    TEXT
);
CREATE INDEX IF NOT EXISTS time_entries_start ON time_entries (start_at);
CREATE UNIQUE INDEX IF NOT EXISTS time_entries_uid ON time_entries (uid);

CREATE TABLE IF NOT EXISTS block_events (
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
CREATE INDEX IF NOT EXISTS block_events_at ON block_events (at);

CREATE TABLE IF NOT EXISTS break_returns (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    break_kind TEXT    NOT NULL,
    mode       TEXT    NOT NULL DEFAULT '',
    ended_at   INTEGER NOT NULL,
    closed_at  INTEGER NOT NULL,
    outcome    TEXT    NOT NULL,
    uid        TEXT,
    changed_at INTEGER,
    changed_by TEXT,
    device_id  TEXT
);
CREATE INDEX IF NOT EXISTS break_returns_ended ON break_returns (ended_at);
CREATE UNIQUE INDEX IF NOT EXISTS break_returns_uid ON break_returns (uid);
