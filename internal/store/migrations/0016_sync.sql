-- Sync columns (docs/android/DESIGN.md, section 5): what lets records
-- made on the desktop and on the phone be told apart and merged.
--
-- devices: this install (self = 1, its id made here) and the devices
-- paired with it: each one's TLS certificate (its SHA-256, pinned at
-- pairing), where it was last reached (addrs: host:port, comma-separated)
-- and how far sync has got with it (pulled_seq: its change log,
-- read up to; pushed_seq: this one's, sent up to).
-- sync_clock: the hybrid clock's floor. A change is stamped with the wall
-- clock, but always past every stamp seen here, made or received, so
-- changes keep their order even when the devices' clocks disagree.
-- On each synced table: uid (a random 128-bit id, the same on every
-- device; sync speaks only uids), changed_at (when it last changed, in
-- unix milliseconds) and changed_by (the device that changed it). Tables
-- whose rows are made on one device (sessions, time, break returns) also
-- keep device_id, the device the row was made on.
-- sync_changes: one row per synced row, the latest change to it, in one
-- increasing sequence (seq): the cursor sync reads from. A new change
-- replaces the row's old one (deleted, then inserted: a new, higher seq). A delete is kept
-- here as op 'delete' (the tombstone), so rows themselves are still
-- deleted as before.
-- device_app_usage: other devices' app use (the phone's); this device's
-- own stays in app_usage.
-- app_labels: an app's name to show ("YouTube" for com.google.android.
-- youtube): Android apps are known by package, not by a file name.
--
-- Triggers keep it all up to date, so the store's writes stay as they
-- are. A write that sets changed_at or changed_by itself (sync applying a
-- change made elsewhere) keeps them. An update that changes no synced
-- column (a heartbeat) is not a change.

CREATE TABLE devices (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL DEFAULT '',
    kind         TEXT NOT NULL DEFAULT '',
    self         INTEGER NOT NULL DEFAULT 0,
    cert_sha256  TEXT NOT NULL DEFAULT '',
    addrs        TEXT NOT NULL DEFAULT '',
    pulled_seq   INTEGER NOT NULL DEFAULT 0,
    pushed_seq   INTEGER NOT NULL DEFAULT 0,
    paired_at    INTEGER,
    last_sync_at INTEGER
);
CREATE UNIQUE INDEX devices_self ON devices (self) WHERE self = 1;
INSERT INTO devices (id, self) VALUES (lower(hex(randomblob(16))), 1);

CREATE TABLE sync_clock (floor INTEGER NOT NULL);
INSERT INTO sync_clock (floor) VALUES (0);

CREATE TABLE sync_changes (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    tbl TEXT NOT NULL,
    uid TEXT NOT NULL,
    op  TEXT NOT NULL CHECK (op IN ('upsert', 'delete')),
    at  INTEGER NOT NULL,
    UNIQUE (tbl, uid)
);

-- pickups: each time the phone was unlocked during a focus session (its
-- vibration's moment), made on the phone, synced like a session.
CREATE TABLE pickups (
    id INTEGER PRIMARY KEY,
    at INTEGER NOT NULL
);

CREATE TABLE app_labels (
    app   TEXT PRIMARY KEY,
    label TEXT NOT NULL
);

CREATE TABLE device_app_usage (
    device_id TEXT NOT NULL,
    day       TEXT NOT NULL,
    app       TEXT NOT NULL,
    label     TEXT NOT NULL DEFAULT '',
    seconds   INTEGER NOT NULL,
    PRIMARY KEY (device_id, day, app)
);

-- tasks
ALTER TABLE tasks ADD COLUMN uid TEXT;
ALTER TABLE tasks ADD COLUMN changed_at INTEGER;
ALTER TABLE tasks ADD COLUMN changed_by TEXT;
UPDATE tasks SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX tasks_uid ON tasks (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'tasks', uid, 'upsert', changed_at FROM tasks;
CREATE TRIGGER tasks_sync_insert AFTER INSERT ON tasks
BEGIN
    UPDATE tasks SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM tasks WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'tasks' AND uid = (SELECT uid FROM tasks WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'tasks', uid, 'upsert', changed_at FROM tasks WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER tasks_sync_update AFTER UPDATE OF project_id, title, notes, priority, estimate_pomos, due_at, status, sort_order, recurrence, created_at, completed_at ON tasks
WHEN NEW.project_id IS NOT OLD.project_id OR NEW.title IS NOT OLD.title OR NEW.notes IS NOT OLD.notes OR NEW.priority IS NOT OLD.priority OR NEW.estimate_pomos IS NOT OLD.estimate_pomos OR NEW.due_at IS NOT OLD.due_at OR NEW.status IS NOT OLD.status OR NEW.sort_order IS NOT OLD.sort_order OR NEW.recurrence IS NOT OLD.recurrence OR NEW.created_at IS NOT OLD.created_at OR NEW.completed_at IS NOT OLD.completed_at
BEGIN
    UPDATE tasks SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM tasks WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'tasks' AND uid = (SELECT uid FROM tasks WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'tasks', uid, 'upsert', changed_at FROM tasks WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER tasks_sync_delete AFTER DELETE ON tasks
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'tasks' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('tasks', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- subtasks
ALTER TABLE subtasks ADD COLUMN uid TEXT;
ALTER TABLE subtasks ADD COLUMN changed_at INTEGER;
ALTER TABLE subtasks ADD COLUMN changed_by TEXT;
UPDATE subtasks SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX subtasks_uid ON subtasks (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'subtasks', uid, 'upsert', changed_at FROM subtasks;
CREATE TRIGGER subtasks_sync_insert AFTER INSERT ON subtasks
BEGIN
    UPDATE subtasks SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM subtasks WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'subtasks' AND uid = (SELECT uid FROM subtasks WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'subtasks', uid, 'upsert', changed_at FROM subtasks WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER subtasks_sync_update AFTER UPDATE OF task_id, title, done, sort_order ON subtasks
WHEN NEW.task_id IS NOT OLD.task_id OR NEW.title IS NOT OLD.title OR NEW.done IS NOT OLD.done OR NEW.sort_order IS NOT OLD.sort_order
BEGIN
    UPDATE subtasks SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM subtasks WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'subtasks' AND uid = (SELECT uid FROM subtasks WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'subtasks', uid, 'upsert', changed_at FROM subtasks WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER subtasks_sync_delete AFTER DELETE ON subtasks
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'subtasks' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('subtasks', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- projects
ALTER TABLE projects ADD COLUMN uid TEXT;
ALTER TABLE projects ADD COLUMN changed_at INTEGER;
ALTER TABLE projects ADD COLUMN changed_by TEXT;
UPDATE projects SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX projects_uid ON projects (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'projects', uid, 'upsert', changed_at FROM projects;
CREATE TRIGGER projects_sync_insert AFTER INSERT ON projects
BEGIN
    UPDATE projects SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM projects WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'projects' AND uid = (SELECT uid FROM projects WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'projects', uid, 'upsert', changed_at FROM projects WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER projects_sync_update AFTER UPDATE OF name, color, archived ON projects
WHEN NEW.name IS NOT OLD.name OR NEW.color IS NOT OLD.color OR NEW.archived IS NOT OLD.archived
BEGIN
    UPDATE projects SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM projects WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'projects' AND uid = (SELECT uid FROM projects WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'projects', uid, 'upsert', changed_at FROM projects WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER projects_sync_delete AFTER DELETE ON projects
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'projects' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('projects', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- task_log
ALTER TABLE task_log ADD COLUMN uid TEXT;
ALTER TABLE task_log ADD COLUMN changed_at INTEGER;
ALTER TABLE task_log ADD COLUMN changed_by TEXT;
UPDATE task_log SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX task_log_uid ON task_log (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'task_log', uid, 'upsert', changed_at FROM task_log;
CREATE TRIGGER task_log_sync_insert AFTER INSERT ON task_log
BEGIN
    UPDATE task_log SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM task_log WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'task_log' AND uid = (SELECT uid FROM task_log WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'task_log', uid, 'upsert', changed_at FROM task_log WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER task_log_sync_update AFTER UPDATE OF task_id, title, daily, day, status, at ON task_log
WHEN NEW.task_id IS NOT OLD.task_id OR NEW.title IS NOT OLD.title OR NEW.daily IS NOT OLD.daily OR NEW.day IS NOT OLD.day OR NEW.status IS NOT OLD.status OR NEW.at IS NOT OLD.at
BEGIN
    UPDATE task_log SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM task_log WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'task_log' AND uid = (SELECT uid FROM task_log WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'task_log', uid, 'upsert', changed_at FROM task_log WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER task_log_sync_delete AFTER DELETE ON task_log
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'task_log' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('task_log', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- notes
ALTER TABLE notes ADD COLUMN uid TEXT;
ALTER TABLE notes ADD COLUMN changed_at INTEGER;
ALTER TABLE notes ADD COLUMN changed_by TEXT;
UPDATE notes SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX notes_uid ON notes (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'notes', uid, 'upsert', changed_at FROM notes;
CREATE TRIGGER notes_sync_insert AFTER INSERT ON notes
BEGIN
    UPDATE notes SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM notes WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'notes' AND uid = (SELECT uid FROM notes WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'notes', uid, 'upsert', changed_at FROM notes WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER notes_sync_update AFTER UPDATE OF title, body, pinned, created_at, updated_at, deleted_at ON notes
WHEN NEW.title IS NOT OLD.title OR NEW.body IS NOT OLD.body OR NEW.pinned IS NOT OLD.pinned OR NEW.created_at IS NOT OLD.created_at OR NEW.updated_at IS NOT OLD.updated_at OR NEW.deleted_at IS NOT OLD.deleted_at
BEGIN
    UPDATE notes SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM notes WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'notes' AND uid = (SELECT uid FROM notes WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'notes', uid, 'upsert', changed_at FROM notes WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER notes_sync_delete AFTER DELETE ON notes
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'notes' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('notes', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- focus_sessions
ALTER TABLE focus_sessions ADD COLUMN uid TEXT;
ALTER TABLE focus_sessions ADD COLUMN changed_at INTEGER;
ALTER TABLE focus_sessions ADD COLUMN changed_by TEXT;
ALTER TABLE focus_sessions ADD COLUMN device_id TEXT;
UPDATE focus_sessions SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1), device_id = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX focus_sessions_uid ON focus_sessions (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'focus_sessions', uid, 'upsert', changed_at FROM focus_sessions;
CREATE TRIGGER focus_sessions_sync_insert AFTER INSERT ON focus_sessions
BEGIN
    UPDATE focus_sessions SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)), device_id = coalesce(NEW.device_id, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM focus_sessions WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'focus_sessions' AND uid = (SELECT uid FROM focus_sessions WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'focus_sessions', uid, 'upsert', changed_at FROM focus_sessions WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER focus_sessions_sync_update AFTER UPDATE OF task_id, kind, planned_sec, started_at, ended_at, actual_sec, paused_sec, completed, interrupt_reason, mode ON focus_sessions
WHEN NEW.task_id IS NOT OLD.task_id OR NEW.kind IS NOT OLD.kind OR NEW.planned_sec IS NOT OLD.planned_sec OR NEW.started_at IS NOT OLD.started_at OR NEW.ended_at IS NOT OLD.ended_at OR NEW.actual_sec IS NOT OLD.actual_sec OR NEW.paused_sec IS NOT OLD.paused_sec OR NEW.completed IS NOT OLD.completed OR NEW.interrupt_reason IS NOT OLD.interrupt_reason OR NEW.mode IS NOT OLD.mode
BEGIN
    UPDATE focus_sessions SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM focus_sessions WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'focus_sessions' AND uid = (SELECT uid FROM focus_sessions WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'focus_sessions', uid, 'upsert', changed_at FROM focus_sessions WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER focus_sessions_sync_delete AFTER DELETE ON focus_sessions
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'focus_sessions' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('focus_sessions', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- time_entries
ALTER TABLE time_entries ADD COLUMN uid TEXT;
ALTER TABLE time_entries ADD COLUMN changed_at INTEGER;
ALTER TABLE time_entries ADD COLUMN changed_by TEXT;
ALTER TABLE time_entries ADD COLUMN device_id TEXT;
UPDATE time_entries SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1), device_id = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX time_entries_uid ON time_entries (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'time_entries', uid, 'upsert', changed_at FROM time_entries;
CREATE TRIGGER time_entries_sync_insert AFTER INSERT ON time_entries
BEGIN
    UPDATE time_entries SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)), device_id = coalesce(NEW.device_id, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM time_entries WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'time_entries' AND uid = (SELECT uid FROM time_entries WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'time_entries', uid, 'upsert', changed_at FROM time_entries WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER time_entries_sync_update AFTER UPDATE OF task_id, source, source_id, start_at, end_at, seconds ON time_entries
WHEN NEW.task_id IS NOT OLD.task_id OR NEW.source IS NOT OLD.source OR NEW.source_id IS NOT OLD.source_id OR NEW.start_at IS NOT OLD.start_at OR NEW.end_at IS NOT OLD.end_at OR NEW.seconds IS NOT OLD.seconds
BEGIN
    UPDATE time_entries SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM time_entries WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'time_entries' AND uid = (SELECT uid FROM time_entries WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'time_entries', uid, 'upsert', changed_at FROM time_entries WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER time_entries_sync_delete AFTER DELETE ON time_entries
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'time_entries' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('time_entries', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- break_returns
ALTER TABLE break_returns ADD COLUMN uid TEXT;
ALTER TABLE break_returns ADD COLUMN changed_at INTEGER;
ALTER TABLE break_returns ADD COLUMN changed_by TEXT;
ALTER TABLE break_returns ADD COLUMN device_id TEXT;
UPDATE break_returns SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1), device_id = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX break_returns_uid ON break_returns (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'break_returns', uid, 'upsert', changed_at FROM break_returns;
CREATE TRIGGER break_returns_sync_insert AFTER INSERT ON break_returns
BEGIN
    UPDATE break_returns SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)), device_id = coalesce(NEW.device_id, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM break_returns WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'break_returns' AND uid = (SELECT uid FROM break_returns WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'break_returns', uid, 'upsert', changed_at FROM break_returns WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER break_returns_sync_update AFTER UPDATE OF break_kind, mode, ended_at, closed_at, outcome ON break_returns
WHEN NEW.break_kind IS NOT OLD.break_kind OR NEW.mode IS NOT OLD.mode OR NEW.ended_at IS NOT OLD.ended_at OR NEW.closed_at IS NOT OLD.closed_at OR NEW.outcome IS NOT OLD.outcome
BEGIN
    UPDATE break_returns SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM break_returns WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'break_returns' AND uid = (SELECT uid FROM break_returns WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'break_returns', uid, 'upsert', changed_at FROM break_returns WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER break_returns_sync_delete AFTER DELETE ON break_returns
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'break_returns' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('break_returns', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- pickups
ALTER TABLE pickups ADD COLUMN uid TEXT;
ALTER TABLE pickups ADD COLUMN changed_at INTEGER;
ALTER TABLE pickups ADD COLUMN changed_by TEXT;
ALTER TABLE pickups ADD COLUMN device_id TEXT;
UPDATE pickups SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1), device_id = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX pickups_uid ON pickups (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'pickups', uid, 'upsert', changed_at FROM pickups;
CREATE TRIGGER pickups_sync_insert AFTER INSERT ON pickups
BEGIN
    UPDATE pickups SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)), device_id = coalesce(NEW.device_id, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM pickups WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'pickups' AND uid = (SELECT uid FROM pickups WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'pickups', uid, 'upsert', changed_at FROM pickups WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER pickups_sync_update AFTER UPDATE OF at ON pickups
WHEN NEW.at IS NOT OLD.at
BEGIN
    UPDATE pickups SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM pickups WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'pickups' AND uid = (SELECT uid FROM pickups WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'pickups', uid, 'upsert', changed_at FROM pickups WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER pickups_sync_delete AFTER DELETE ON pickups
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'pickups' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('pickups', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- schedules
ALTER TABLE schedules ADD COLUMN uid TEXT;
ALTER TABLE schedules ADD COLUMN changed_at INTEGER;
ALTER TABLE schedules ADD COLUMN changed_by TEXT;
UPDATE schedules SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX schedules_uid ON schedules (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'schedules', uid, 'upsert', changed_at FROM schedules;
CREATE TRIGGER schedules_sync_insert AFTER INSERT ON schedules
BEGIN
    UPDATE schedules SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM schedules WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'schedules' AND uid = (SELECT uid FROM schedules WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'schedules', uid, 'upsert', changed_at FROM schedules WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER schedules_sync_update AFTER UPDATE OF title, color, days_mask, start_min, end_min, valid_from, valid_until, block_list_id, action, task_id, auto_start_focus, strict, enabled, priority, shown_from, ended_at ON schedules
WHEN NEW.title IS NOT OLD.title OR NEW.color IS NOT OLD.color OR NEW.days_mask IS NOT OLD.days_mask OR NEW.start_min IS NOT OLD.start_min OR NEW.end_min IS NOT OLD.end_min OR NEW.valid_from IS NOT OLD.valid_from OR NEW.valid_until IS NOT OLD.valid_until OR NEW.block_list_id IS NOT OLD.block_list_id OR NEW.action IS NOT OLD.action OR NEW.task_id IS NOT OLD.task_id OR NEW.auto_start_focus IS NOT OLD.auto_start_focus OR NEW.strict IS NOT OLD.strict OR NEW.enabled IS NOT OLD.enabled OR NEW.priority IS NOT OLD.priority OR NEW.shown_from IS NOT OLD.shown_from OR NEW.ended_at IS NOT OLD.ended_at
BEGIN
    UPDATE schedules SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM schedules WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'schedules' AND uid = (SELECT uid FROM schedules WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'schedules', uid, 'upsert', changed_at FROM schedules WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER schedules_sync_delete AFTER DELETE ON schedules
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'schedules' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('schedules', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- schedule_exceptions
ALTER TABLE schedule_exceptions ADD COLUMN uid TEXT;
ALTER TABLE schedule_exceptions ADD COLUMN changed_at INTEGER;
ALTER TABLE schedule_exceptions ADD COLUMN changed_by TEXT;
UPDATE schedule_exceptions SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX schedule_exceptions_uid ON schedule_exceptions (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'schedule_exceptions', uid, 'upsert', changed_at FROM schedule_exceptions;
CREATE TRIGGER schedule_exceptions_sync_insert AFTER INSERT ON schedule_exceptions
BEGIN
    UPDATE schedule_exceptions SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM schedule_exceptions WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'schedule_exceptions' AND uid = (SELECT uid FROM schedule_exceptions WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'schedule_exceptions', uid, 'upsert', changed_at FROM schedule_exceptions WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER schedule_exceptions_sync_update AFTER UPDATE OF schedule_id, date, skipped_at ON schedule_exceptions
WHEN NEW.schedule_id IS NOT OLD.schedule_id OR NEW.date IS NOT OLD.date OR NEW.skipped_at IS NOT OLD.skipped_at
BEGIN
    UPDATE schedule_exceptions SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM schedule_exceptions WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'schedule_exceptions' AND uid = (SELECT uid FROM schedule_exceptions WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'schedule_exceptions', uid, 'upsert', changed_at FROM schedule_exceptions WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER schedule_exceptions_sync_delete AFTER DELETE ON schedule_exceptions
WHEN OLD.uid IS NOT NULL
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'schedule_exceptions' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('schedule_exceptions', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

-- settings
ALTER TABLE settings ADD COLUMN uid TEXT;
ALTER TABLE settings ADD COLUMN changed_at INTEGER;
ALTER TABLE settings ADD COLUMN changed_by TEXT;
UPDATE settings SET uid = lower(hex(randomblob(16))), changed_at = max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1), changed_by = (SELECT id FROM devices WHERE self = 1);
CREATE UNIQUE INDEX settings_uid ON settings (uid);
INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'settings', uid, 'upsert', changed_at FROM settings WHERE key = 'settings';
CREATE TRIGGER settings_sync_insert AFTER INSERT ON settings WHEN NEW.key = 'settings'
BEGIN
    UPDATE settings SET uid = coalesce(NEW.uid, lower(hex(randomblob(16)))), changed_at = coalesce(NEW.changed_at, max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1)), changed_by = coalesce(NEW.changed_by, (SELECT id FROM devices WHERE self = 1)) WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM settings WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'settings' AND uid = (SELECT uid FROM settings WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'settings', uid, 'upsert', changed_at FROM settings WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER settings_sync_update AFTER UPDATE OF key, value ON settings
WHEN (NEW.key = 'settings') AND (NEW.key IS NOT OLD.key OR NEW.value IS NOT OLD.value)
BEGIN
    UPDATE settings SET
        changed_at = CASE WHEN NEW.changed_at IS NOT OLD.changed_at THEN NEW.changed_at ELSE max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1) END,
        changed_by = CASE WHEN NEW.changed_by IS NOT OLD.changed_by THEN NEW.changed_by ELSE (SELECT id FROM devices WHERE self = 1) END
    WHERE rowid = NEW.rowid;
    UPDATE sync_clock SET floor = max(floor, (SELECT changed_at FROM settings WHERE rowid = NEW.rowid));
    DELETE FROM sync_changes WHERE tbl = 'settings' AND uid = (SELECT uid FROM settings WHERE rowid = NEW.rowid);
    INSERT INTO sync_changes (tbl, uid, op, at) SELECT 'settings', uid, 'upsert', changed_at FROM settings WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER settings_sync_delete AFTER DELETE ON settings
WHEN OLD.uid IS NOT NULL AND OLD.key = 'settings'
BEGIN
    DELETE FROM sync_changes WHERE tbl = 'settings' AND uid = OLD.uid;
    INSERT INTO sync_changes (tbl, uid, op, at) VALUES ('settings', OLD.uid, 'delete', max(CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1));
END;

UPDATE sync_clock SET floor = max(0, CAST(unixepoch('subsec') * 1000 AS INTEGER), (SELECT floor FROM sync_clock) + 1);