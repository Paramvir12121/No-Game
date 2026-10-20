-- Changes that weaken blocking wait (a cooling-off period) and can be
-- cancelled until they apply; every unlock is kept with its reason.
CREATE TABLE pending_changes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT    NOT NULL,
    target     INTEGER NOT NULL DEFAULT 0,
    key        TEXT    NOT NULL DEFAULT '',
    label      TEXT    NOT NULL,
    payload    TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    due_at     INTEGER NOT NULL
);
CREATE TABLE unlocks (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    at     INTEGER NOT NULL,
    action TEXT    NOT NULL,
    label  TEXT    NOT NULL DEFAULT '',
    reason TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX unlocks_at ON unlocks (at);
