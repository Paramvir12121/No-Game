package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"nogame/internal/model"
	"nogame/internal/store"
)

// Playlists are named lists of songs from the library, each in its own
// order; a song can be in several. A folder of music added can become a
// playlist named after it (FolderPlaylist; added again, the playlist gets
// the new songs).

// playlistNameMax is the longest a playlist's name may be, in characters.
const playlistNameMax = 40

var (
	errPlaylistNoName = errors.New("a playlist needs a name")
	errPlaylistLong   = fmt.Errorf("a playlist's name can be at most %d characters", playlistNameMax)
)

// MusicPlaylists returns the playlists, the most recently made or played
// first.
func (s *Service) MusicPlaylists() []model.MusicPlaylist {
	ps, err := s.st.MusicPlaylists()
	if err != nil {
		s.log.Error("music playlists", "err", err)
	}
	return ps
}

// playlistName is name tidied (spaces), or why it can't be one.
func playlistName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", errPlaylistNoName
	case utf8.RuneCountInString(name) > playlistNameMax:
		return "", errPlaylistLong
	}
	return name, nil
}

// CreateMusicPlaylist makes an empty playlist.
func (s *Service) CreateMusicPlaylist(name string) (model.MusicPlaylist, error) {
	name, err := playlistName(name)
	if err != nil {
		return model.MusicPlaylist{}, err
	}
	p, err := s.st.AddMusicPlaylist(name, s.now())
	if err != nil {
		return p, err
	}
	s.emit(Event{Kind: EvMusic})
	return p, nil
}

// RenameMusicPlaylist names a playlist anew.
func (s *Service) RenameMusicPlaylist(id int64, name string) error {
	name, err := playlistName(name)
	if err != nil {
		return err
	}
	if err := s.st.RenameMusicPlaylist(id, name); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}

// DeleteMusicPlaylist deletes a playlist; its songs stay in the library.
func (s *Service) DeleteMusicPlaylist(id int64) error {
	if err := s.st.DeleteMusicPlaylist(id); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}

// AddToMusicPlaylist puts songs at the end of a playlist; those already
// in it stay where they are.
func (s *Service) AddToMusicPlaylist(id int64, tracks ...int64) error {
	if err := s.st.AddToMusicPlaylist(id, tracks); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}

// RemoveFromMusicPlaylist takes a song off a playlist; it stays in the
// library.
func (s *Service) RemoveFromMusicPlaylist(id, track int64) error {
	if err := s.st.RemoveFromMusicPlaylist(id, track); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}

// MoveInMusicPlaylist moves a song to place to (from 0) in a playlist, as
// when it is dragged in the song list.
func (s *Service) MoveInMusicPlaylist(id, track int64, to int) error {
	var tracks []int64
	found := false
	for _, p := range s.MusicPlaylists() {
		if p.ID != id {
			continue
		}
		for _, tr := range p.Tracks {
			if tr == track {
				found = true
			} else {
				tracks = append(tracks, tr)
			}
		}
	}
	if !found {
		return store.ErrNotFound
	}
	to = min(max(to, 0), len(tracks))
	tracks = append(tracks[:to], append([]int64{track}, tracks[to:]...)...)
	if err := s.st.SetMusicPlaylistOrder(id, tracks); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}

// PlayedMusicPlaylist marks a playlist played now: it comes first among
// the recent ones.
func (s *Service) PlayedMusicPlaylist(id int64) {
	if err := s.st.TouchMusicPlaylist(id, s.now()); err != nil {
		s.log.Warn("marking a playlist played", "err", err)
	}
}

// FolderPlaylist puts a folder's songs in the playlist called name (the
// folder's), made if there is none, and returns the playlist.
func (s *Service) FolderPlaylist(name string, songs []int64) (model.MusicPlaylist, error) {
	name, err := playlistName(name)
	if err != nil {
		return model.MusicPlaylist{}, err
	}
	var p model.MusicPlaylist
	for _, x := range s.MusicPlaylists() {
		if strings.EqualFold(x.Name, name) {
			p = x
		}
	}
	if p.ID == 0 {
		if p, err = s.st.AddMusicPlaylist(name, s.now()); err != nil {
			return p, err
		}
	}
	if err := s.st.AddToMusicPlaylist(p.ID, songs); err != nil {
		return p, err
	}
	s.emit(Event{Kind: EvMusic})
	return p, nil
}

// MusicFolderName is the name a folder's playlist gets: the folder's own, cut
// to fit; "Folder" for a drive's top.
func MusicFolderName(path string) string {
	name := strings.Trim(filepath.Base(filepath.Clean(path)), `\/:. `)
	if name == "" {
		return "Folder"
	}
	if r := []rune(name); len(r) > playlistNameMax {
		name = strings.TrimSpace(string(r[:playlistNameMax]))
	}
	return name
}
