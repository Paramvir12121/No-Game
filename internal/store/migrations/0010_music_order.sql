-- Songs can be put in any order (dragged in the song list). Existing
-- songs keep the order they were added in.
ALTER TABLE music_tracks ADD COLUMN sort_order REAL NOT NULL DEFAULT 0;
UPDATE music_tracks SET sort_order = id;
