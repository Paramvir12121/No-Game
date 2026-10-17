package store

import (
	"errors"
	"strings"
	"time"

	"nogame/internal/model"
)

// ErrDuplicate is returned when adding a song that is already in the
// library.
var ErrDuplicate = errors.New("already in the library")

// MusicTracks returns the music library in the order songs were added.
func (s *Store) MusicTracks() ([]model.MusicTrack, error) {
	rows, err := s.db.Query(`SELECT id, title, artist, album, file, hash, duration_ms, gain, cover, favourite, added_at
		FROM music_tracks ORDER BY added_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.MusicTrack
	for rows.Next() {
		var t model.MusicTrack
		var ms, added int64
		var fav int
		if err := rows.Scan(&t.ID, &t.Title, &t.Artist, &t.Album, &t.File, &t.Hash, &ms, &t.Gain, &t.Cover, &fav, &added); err != nil {
			return nil, err
		}
		t.Duration, t.Favourite, t.AddedAt = time.Duration(ms)*time.Millisecond, fav != 0, time.Unix(added, 0)
		out = append(out, t)
	}
	return out, rows.Err()
}

// HasMusicHash reports whether a song with this hash is in the library.
func (s *Store) HasMusicHash(hash string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM music_tracks WHERE hash = ?`, hash).Scan(&n)
	return n > 0, err
}

// AddMusicTrack adds a song, or returns ErrDuplicate if one with the same
// hash is there.
func (s *Store) AddMusicTrack(t model.MusicTrack) (model.MusicTrack, error) {
	res, err := s.db.Exec(`INSERT INTO music_tracks (title, artist, album, file, hash, duration_ms, gain, cover, favourite, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Title, t.Artist, t.Album, t.File, t.Hash, t.Duration.Milliseconds(), t.Gain, t.Cover, b2i(t.Favourite), t.AddedAt.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return t, ErrDuplicate
		}
		return t, err
	}
	t.ID, err = res.LastInsertId()
	return t, err
}

// SetMusicFavourite marks or unmarks a song as a favourite.
func (s *Store) SetMusicFavourite(id int64, on bool) error {
	res, err := s.db.Exec(`UPDATE music_tracks SET favourite = ? WHERE id = ?`, b2i(on), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMusicTrack removes a song from the library (not its files).
func (s *Store) DeleteMusicTrack(id int64) error {
	_, err := s.db.Exec(`DELETE FROM music_tracks WHERE id = ?`, id)
	return err
}
