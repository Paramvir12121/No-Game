-- Notes: each with a title and plain text. A note in the trash has
-- deleted_at set. The single note of earlier versions (the ui.dash.notes
-- setting) becomes the first note (afterMigration).
CREATE TABLE notes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    title      TEXT    NOT NULL DEFAULT '',
    body       TEXT    NOT NULL DEFAULT '',
    pinned     INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER
);
CREATE INDEX notes_updated ON notes (updated_at);
