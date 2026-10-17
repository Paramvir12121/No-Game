-- The music player's library: songs added from the computer, copied into
-- the data folder's music folder (file, cover). hash skips a song added
-- twice; gain evens out loudness between songs.
CREATE TABLE music_tracks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    title       TEXT NOT NULL,
    artist      TEXT NOT NULL DEFAULT '',
    album       TEXT NOT NULL DEFAULT '',
    file        TEXT NOT NULL,
    hash        TEXT NOT NULL UNIQUE,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    gain        REAL NOT NULL DEFAULT 1,
    cover       TEXT NOT NULL DEFAULT '',
    favourite   INTEGER NOT NULL DEFAULT 0,
    added_at    INTEGER NOT NULL
);
