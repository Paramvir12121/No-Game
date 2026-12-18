-- compatible: yes
-- Blocking's tables become shared with Voxel Study (its docs/standalone-plan.md,
-- phase 4, step 4c): the block lists and their rules, the schedules and their
-- skipped days, the pauses, the changes waiting and the unlocks, and the
-- settings they are kept with. Either app writes them, by the same rules.
--
-- In No-Game's file they are already there, made by No-Game's own migrations
-- (to 18): each statement here is IF NOT EXISTS, so there it makes nothing and
-- every row stays exactly as it is. In a file of Voxel Study's own they are
-- made here, in the same shape (without the phone-sync triggers, which need
-- No-Game's sync tables). Additive only.

CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    uid        TEXT,
    changed_at INTEGER,
    changed_by TEXT
);
CREATE UNIQUE INDEX IF NOT EXISTS settings_uid ON settings (uid);

CREATE TABLE IF NOT EXISTS block_lists (
    id    INTEGER PRIMARY KEY AUTOINCREMENT,
    name  TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS block_rules (
    id      INTEGER PRIMARY KEY,
    list_id INTEGER NOT NULL REFERENCES block_lists (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL DEFAULT 'exe_name' CHECK (kind IN ('exe_name', 'exe_path', 'glob', 'website')),
    value   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS block_rules_list ON block_rules (list_id);

CREATE TABLE IF NOT EXISTS schedules (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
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
    priority         INTEGER NOT NULL DEFAULT 1,
    shown_from       INTEGER NOT NULL DEFAULT 0,
    ended_at         INTEGER NOT NULL DEFAULT 0,
    uid              TEXT,
    changed_at       INTEGER,
    changed_by       TEXT
);
CREATE UNIQUE INDEX IF NOT EXISTS schedules_uid ON schedules (uid);
CREATE TABLE IF NOT EXISTS schedule_exceptions (
    schedule_id INTEGER NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
    date        TEXT NOT NULL,
    skipped_at  INTEGER NOT NULL DEFAULT 0,
    uid         TEXT,
    changed_at  INTEGER,
    changed_by  TEXT,
    PRIMARY KEY (schedule_id, date)
);
CREATE UNIQUE INDEX IF NOT EXISTS schedule_exceptions_uid ON schedule_exceptions (uid);

CREATE TABLE IF NOT EXISTS overrides (
    id         INTEGER PRIMARY KEY,
    source     TEXT NOT NULL,
    source_id  INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    until_at   INTEGER NOT NULL,
    reason     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS overrides_until ON overrides (until_at);

CREATE TABLE IF NOT EXISTS pending_changes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT    NOT NULL,
    target     INTEGER NOT NULL DEFAULT 0,
    key        TEXT    NOT NULL DEFAULT '',
    label      TEXT    NOT NULL,
    payload    TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    due_at     INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS unlocks (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    at     INTEGER NOT NULL,
    action TEXT    NOT NULL,
    label  TEXT    NOT NULL DEFAULT '',
    reason TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS unlocks_at ON unlocks (at);
