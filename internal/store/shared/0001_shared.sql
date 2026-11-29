-- compatible: yes
-- The first step of the database No-Game shares with Voxel Study (see
-- docs/shared-database.md). Additive only: new tables, and new columns with
-- defaults. No existing row is changed, moved or removed.

-- Voxel Study's villager activity for a task ("@mining").
ALTER TABLE tasks ADD COLUMN activity TEXT NOT NULL DEFAULT '';

-- What a focus phase was for, how it went, what the villager did, and
-- which app was showing when it started ('nogame' or 'voxel').
ALTER TABLE focus_sessions ADD COLUMN intent TEXT NOT NULL DEFAULT '';
ALTER TABLE focus_sessions ADD COLUMN outcome TEXT NOT NULL DEFAULT '';
ALTER TABLE focus_sessions ADD COLUMN activity TEXT NOT NULL DEFAULT '';
ALTER TABLE focus_sessions ADD COLUMN app TEXT NOT NULL DEFAULT '';

-- Counters bumped with each change to a shared table, so the other app can
-- tell what changed without reading everything.
CREATE TABLE IF NOT EXISTS revs (
    name TEXT PRIMARY KEY,
    rev  INTEGER NOT NULL DEFAULT 0
);

-- Each app's heartbeat while it runs: restore and repair check that the
-- other app is closed first.
CREATE TABLE IF NOT EXISTS apps_open (
    app        TEXT PRIMARY KEY,
    pid        INTEGER NOT NULL,
    started_at INTEGER NOT NULL,
    beat_at    INTEGER NOT NULL
);
