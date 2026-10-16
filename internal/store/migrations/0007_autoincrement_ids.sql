-- Block lists and schedules get AUTOINCREMENT ids, so a deleted one's id
-- is never given to a new one: settings, a running "Focus now" and pauses
-- refer to them by id, and would silently move to the new one.
--
-- SQLite can't change this in place. Foreign keys are on, and dropping a
-- table that others refer to would delete or clear their rows, so each old
-- table is renamed first (which points the references to it at the new
-- name) and every table that refers to it is rebuilt, before the old
-- tables are dropped.
ALTER TABLE block_lists RENAME TO block_lists_old;
CREATE TABLE block_lists (
    id    INTEGER PRIMARY KEY AUTOINCREMENT,
    name  TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT ''
);
INSERT INTO block_lists (id, name, color) SELECT id, name, color FROM block_lists_old;

ALTER TABLE block_rules RENAME TO block_rules_old;
CREATE TABLE block_rules (
    id      INTEGER PRIMARY KEY,
    list_id INTEGER NOT NULL REFERENCES block_lists (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL DEFAULT 'exe_name' CHECK (kind IN ('exe_name', 'exe_path', 'glob', 'website')),
    value   TEXT NOT NULL
);
INSERT INTO block_rules (id, list_id, kind, value) SELECT id, list_id, kind, value FROM block_rules_old;
DROP TABLE block_rules_old;
CREATE INDEX block_rules_list ON block_rules (list_id);

ALTER TABLE schedules RENAME TO schedules_old;
CREATE TABLE schedules (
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
    priority         INTEGER NOT NULL DEFAULT 1
);
INSERT INTO schedules (id, title, color, days_mask, start_min, end_min, valid_from, valid_until, block_list_id, action,
                       task_id, auto_start_focus, strict, enabled, priority)
SELECT id, title, color, days_mask, start_min, end_min, valid_from, valid_until, block_list_id, action,
       task_id, auto_start_focus, strict, enabled, priority FROM schedules_old;

ALTER TABLE schedule_exceptions RENAME TO schedule_exceptions_old;
CREATE TABLE schedule_exceptions (
    schedule_id INTEGER NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
    date        TEXT NOT NULL,
    PRIMARY KEY (schedule_id, date)
);
INSERT INTO schedule_exceptions (schedule_id, date) SELECT schedule_id, date FROM schedule_exceptions_old;
DROP TABLE schedule_exceptions_old;

DROP TABLE schedules_old;
DROP TABLE block_lists_old;
