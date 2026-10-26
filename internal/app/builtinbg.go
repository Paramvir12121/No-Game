package app

import (
	"os"
	"path/filepath"
	"slices"

	"nogame/assets"
	"nogame/internal/model"
)

// The photos No-Game comes with (assets/backgrounds): each is copied into
// the backgrounds folder once and offered among the recent images; a new
// user starts with the first. Being copies, they are like any image picked:
// forgotten (×) they are deleted, and they go in backups.

// BuiltinBackground is a photo No-Game comes with.
type BuiltinBackground struct {
	Name string // as Settings shows it
	File string // in assets/backgrounds
	Copy string // its name in the backgrounds folder (a name SetBackground could give)
}

// BuiltinBackgrounds are the photos No-Game comes with, the default first.
var BuiltinBackgrounds = []BuiltinBackground{
	{"Dusk sky", "dusk-sky.jpg", "background-1001.jpg"},
	{"Autumn lake", "autumn-lake.jpg", "background-1002.jpg"},
}

// BuiltinBackgroundName is the name of the photo No-Game comes with at
// path (its copy), or "" for an image of the user's.
func (s *Service) BuiltinBackgroundName(path string) string {
	for _, b := range BuiltinBackgrounds {
		if path == filepath.Join(s.dataDir, "backgrounds", b.Copy) {
			return b.Name
		}
	}
	return ""
}

// BuiltinBackgroundThumb is the small copy of the photo No-Game comes with
// at path (its copy), as JPEG data; ok is false for an image of the user's.
func (s *Service) BuiltinBackgroundThumb(path string) (data []byte, ok bool) {
	for _, b := range BuiltinBackgrounds {
		if path == filepath.Join(s.dataDir, "backgrounds", b.Copy) {
			data, err := assets.Backgrounds.ReadFile("backgrounds/thumbs/" + b.File)
			return data, err == nil
		}
	}
	return nil, false
}

const kvBuiltinBackgrounds = "backgrounds.builtin"

// offerBuiltinBackgrounds copies the built-in photos into the backgrounds
// folder and adds them to the recent images, once per database (a photo
// forgotten stays forgotten). A new user's background is the first; anyone
// else keeps theirs, with the photos added after their own recent images
// while there is room.
func (s *Service) offerBuiltinBackgrounds(newUser bool) error {
	if s.dataDir == "" {
		return nil // no folder to copy them to (not the working directory's)
	}
	if _, ok, err := s.st.GetKV(kvBuiltinBackgrounds); err != nil || ok {
		return err
	}
	dir := filepath.Join(s.dataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var paths []string
	for _, b := range BuiltinBackgrounds {
		data, err := assets.Backgrounds.ReadFile("backgrounds/" + b.File)
		if err != nil {
			return err
		}
		p := filepath.Join(dir, b.Copy)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
		paths = append(paths, p)
	}
	s.bgMu.Lock()
	st := s.Settings()
	if newUser {
		st.BackgroundImage, st.BackgroundShow = paths[0], model.BackgroundShowImage
		st.RecentBackgrounds = slices.Clone(paths)
	} else {
		// An older install had no recent images: the one shown counts.
		if len(st.RecentBackgrounds) == 0 && st.BackgroundImage != "" {
			st.RecentBackgrounds = []string{st.BackgroundImage}
		}
		for _, p := range paths {
			if len(st.RecentBackgrounds) < model.MaxRecentBackgrounds && !slices.Contains(st.RecentBackgrounds, p) {
				st.RecentBackgrounds = append(st.RecentBackgrounds, p)
			}
		}
	}
	err := s.SaveSettings(st, "")
	s.bgMu.Unlock()
	if err != nil {
		return err
	}
	return s.st.SetKV(kvBuiltinBackgrounds, "1")
}
