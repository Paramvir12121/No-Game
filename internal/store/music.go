package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"nogame/internal/model"
)

// ErrDuplicate is returned when adding a song that is already in the
// library.
var ErrDuplicate = errors.New("already in the library")

// MusicTracks returns the music library in its order: as the songs were
// added, unless they were put in another order.
func (s *Store) MusicTracks() ([]model.MusicTrack, error) {
	rows, err := s.db.Query(`SELECT id, title, artist, album, file, hash, duration_ms, gain, cover, favourite, added_at
		FROM music_tracks ORDER BY sort_order, id`)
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

// AddMusicTrack adds a song at the end of the library, or returns
// ErrDuplicate if one with the same hash is there.
func (s *Store) AddMusicTrack(t model.MusicTrack) (model.MusicTrack, error) {
	res, err := s.db.Exec(`INSERT INTO music_tracks (title, artist, album, file, hash, duration_ms, gain, cover, favourite, added_at, sort_order)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(sort_order), 0) + 1 FROM music_tracks))`,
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

// SetMusicOrder puts the library in the order of ids (1, 2, 3, …); songs
// not listed keep their places after them.
func (s *Store) SetMusicOrder(ids []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(`UPDATE music_tracks SET sort_order = ? WHERE id = ?`, float64(i+1), id); err != nil {
				return err
			}
		}
		return nil
	})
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

// ErrPlaylistName is returned for a playlist named as another is (case
// aside).
var ErrPlaylistName = errors.New("there is already a playlist with that name")

// MusicTrackIDByHash is the library's song with this hash.
func (s *Store) MusicTrackIDByHash(hash string) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM music_tracks WHERE hash = ?`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// MusicPlaylists returns the playlists with their songs, the most recently
// made or played first.
func (s *Store) MusicPlaylists() ([]model.MusicPlaylist, error) {
	rows, err := s.db.Query(`SELECT id, name, used_at FROM music_playlists ORDER BY used_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	var out []model.MusicPlaylist
	at := map[int64]int{}
	for rows.Next() {
		var p model.MusicPlaylist
		var used int64
		if err := rows.Scan(&p.ID, &p.Name, &used); err != nil {
			rows.Close()
			return nil, err
		}
		p.UsedAt = time.UnixMilli(used)
		at[p.ID] = len(out)
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(`SELECT playlist_id, track_id FROM music_playlist_tracks ORDER BY playlist_id, sort_order, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pl, tr int64
		if err := rows.Scan(&pl, &tr); err != nil {
			return nil, err
		}
		if i, ok := at[pl]; ok {
			out[i].Tracks = append(out[i].Tracks, tr)
		}
	}
	return out, rows.Err()
}

// AddMusicPlaylist makes an empty playlist, or returns ErrPlaylistName.
func (s *Store) AddMusicPlaylist(name string, at time.Time) (model.MusicPlaylist, error) {
	p := model.MusicPlaylist{Name: name, UsedAt: time.UnixMilli(at.UnixMilli())}
	res, err := s.db.Exec(`INSERT INTO music_playlists (name, created_at, used_at) VALUES (?, ?, ?)`, name, at.UnixMilli(), at.UnixMilli())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return p, ErrPlaylistName
		}
		return p, err
	}
	p.ID, err = res.LastInsertId()
	return p, err
}

// RenameMusicPlaylist names a playlist anew, or returns ErrPlaylistName.
func (s *Store) RenameMusicPlaylist(id int64, name string) error {
	res, err := s.db.Exec(`UPDATE music_playlists SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrPlaylistName
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMusicPlaylist deletes a playlist (not its songs).
func (s *Store) DeleteMusicPlaylist(id int64) error {
	_, err := s.db.Exec(`DELETE FROM music_playlists WHERE id = ?`, id)
	return err
}

// TouchMusicPlaylist marks a playlist used at at (played).
func (s *Store) TouchMusicPlaylist(id int64, at time.Time) error {
	_, err := s.db.Exec(`UPDATE music_playlists SET used_at = ? WHERE id = ?`, at.UnixMilli(), id)
	return err
}

// AddToMusicPlaylist puts songs at the end of a playlist, in the order
// given; those already in it stay where they are.
func (s *Store) AddToMusicPlaylist(id int64, tracks []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM music_playlists WHERE id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		for _, tr := range tracks {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO music_playlist_tracks (playlist_id, track_id, sort_order)
				VALUES (?, ?, (SELECT COALESCE(MAX(sort_order), 0) + 1 FROM music_playlist_tracks WHERE playlist_id = ?))`,
				id, tr, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveFromMusicPlaylist takes a song off a playlist (it stays in the
// library).
func (s *Store) RemoveFromMusicPlaylist(id, track int64) error {
	_, err := s.db.Exec(`DELETE FROM music_playlist_tracks WHERE playlist_id = ? AND track_id = ?`, id, track)
	return err
}

// SetMusicPlaylistOrder puts a playlist's songs in the order of tracks,
// all of them.
func (s *Store) SetMusicPlaylistOrder(id int64, tracks []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		for i, tr := range tracks {
			if _, err := tx.Exec(`UPDATE music_playlist_tracks SET sort_order = ? WHERE playlist_id = ? AND track_id = ?`,
				float64(i+1), id, tr); err != nil {
				return err
			}
		}
		return nil
	})
}
