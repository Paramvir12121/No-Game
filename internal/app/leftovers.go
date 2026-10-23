package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// leftoverMinAge is how old a file must be before it is taken for a
// leftover: one younger may belong to an import, or a background being
// set, that the database doesn't know of yet.
const leftoverMinAge = 10 * time.Minute

// The names the app gives its own files in the data folder, and only
// these are ever cleaned up.
var (
	// A song being copied in (os.CreateTemp's ".adding-*" in
	// prepareSong); renamed once ready.
	musicTempName = regexp.MustCompile(`^\.adding-[0-9]+\.(mp3|ogg|oga|wav)$`)
	// A song or its cover, named by its hash.
	musicFileName = regexp.MustCompile(`^[0-9a-f]{16}\.(mp3|ogg|oga|wav|jpg)$`)
	// A background image's copy (SetBackground), a background video's copy
	// and its still (SetBackgroundVideo).
	backgroundName = regexp.MustCompile(`^(background-[0-9]+\.jpg|video-[0-9]+\.(mp4|m4v|mov|wmv|webm|gif|jpg))$`)
)

// cleanLeftovers deletes what earlier runs left behind in the music and
// backgrounds folders: songs being copied in when the app stopped, and
// songs, covers and backgrounds nothing refers to (a delete Windows
// refused while the file was open, a save that failed after the file was
// written). It is careful: only files the app names itself, in those
// folders, none younger than leftoverMinAge, no links. While the library
// is empty its songs are left alone, and while the settings name no
// background the backgrounds are: the database may have been replaced,
// and the files are then all that is left of them. So are both while a
// damaged database is set aside (store.SetAside), which still refers to
// them: only songs being copied in go then.
func (s *Service) cleanLeftovers(ctx context.Context) {
	if s.dataDir == "" {
		return
	}
	aside := setAsideDB(s.dataDir)
	if aside != "" {
		s.log.Info("cleaning up: songs and backgrounds are kept while a damaged database is set aside", "database", aside)
	}
	tracks, err := s.st.MusicTracks()
	if err != nil {
		s.log.Warn("cleaning up: reading the music library", "err", err)
		return
	}
	songs := map[string]bool{}
	for _, t := range tracks {
		songs[t.File] = true
		if t.Cover != "" {
			songs[t.Cover] = true
		}
	}
	s.removeLeftovers(ctx, s.MusicDir(), func(name string) bool {
		return musicTempName.MatchString(name) ||
			(aside == "" && len(tracks) > 0 && musicFileName.MatchString(name) && !songs[name])
	})

	used := backgroundFiles(s.Settings())
	if aside != "" || len(used) == 0 {
		return
	}
	inUse := map[string]bool{}
	for _, p := range used {
		inUse[filepath.Base(p)] = true
	}
	s.removeLeftovers(ctx, filepath.Join(s.dataDir, "backgrounds"), func(name string) bool {
		return backgroundName.MatchString(name) && !inUse[name]
	})
}

// setAsideDB returns the name of a damaged database set aside in the data
// folder (nogame.db.damaged-…), "" if there is none.
func setAsideDB(dataDir string) string {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), backupDB+".damaged-") {
			return e.Name()
		}
	}
	return ""
}

// removeLeftovers deletes the plain files directly in dir that leftover
// says are, once they are old enough.
func (s *Service) removeLeftovers(ctx context.Context, dir string, leftover func(name string) bool) {
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return // none yet, or a link: left alone
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.log.Warn("cleaning up", "dir", dir, "err", err)
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if !e.Type().IsRegular() || !leftover(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < leftoverMinAge { // a time in the future too
			continue
		}
		p := filepath.Join(dir, e.Name())
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.log.Warn("cleaning up a leftover file", "file", p, "err", err)
			continue
		}
		s.log.Info("removed a leftover file", "file", p, "size", info.Size())
	}
}
