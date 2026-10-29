-- Playlists: named lists of songs from the library, each in its own
-- order. A song is in a playlist once, and leaves every playlist when it
-- leaves the library; deleting a playlist keeps its songs. used_at (made
-- or last played) puts the most recent first; times are in milliseconds,
-- as a playlist is often made and played within a second.
CREATE TABLE music_playlists (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    used_at    INTEGER NOT NULL
);
CREATE UNIQUE INDEX music_playlists_name ON music_playlists (name COLLATE NOCASE);
CREATE TABLE music_playlist_tracks (
    playlist_id INTEGER NOT NULL REFERENCES music_playlists (id) ON DELETE CASCADE,
    track_id    INTEGER NOT NULL REFERENCES music_tracks (id) ON DELETE CASCADE,
    sort_order  REAL    NOT NULL,
    PRIMARY KEY (playlist_id, track_id)
);
