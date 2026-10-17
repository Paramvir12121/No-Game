package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dhowden/tag"
	"golang.org/x/image/draw"

	"nogame/internal/model"
	"nogame/internal/sound"
	"nogame/internal/store"
)

// MusicExts are the file types the music player plays.
var MusicExts = []string{".mp3", ".ogg", ".oga", ".wav"}

// otherAudio are audio types that can't be played, so dropping one says
// so instead of ignoring it.
var otherAudio = map[string]string{
	".m4a": "M4A", ".aac": "AAC", ".flac": "FLAC", ".wma": "WMA", ".opus": "Opus",
	".aif": "AIFF", ".aiff": "AIFF", ".alac": "ALAC", ".ape": "APE",
}

const (
	musicMaxSize  = 500 << 20 // bytes; anything bigger isn't a song
	musicMaxFiles = 1000      // from one folder
	musicCoverPx  = 96
)

// IsMusicFile reports whether a file name has a type the player plays.
func IsMusicFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range MusicExts {
		if e == ext {
			return true
		}
	}
	return false
}

// IsAudioFile reports whether a file name looks like audio, playable or
// not.
func IsAudioFile(name string) bool {
	_, other := otherAudio[strings.ToLower(filepath.Ext(name))]
	return other || IsMusicFile(name)
}

// MusicImport is what ImportMusic did.
type MusicImport struct {
	Added    []model.MusicTrack
	Already  int      // songs already in the library
	Problems []string // one line per file that wasn't added
}

// MusicDir is where the library's songs and covers are kept.
func (s *Service) MusicDir() string { return filepath.Join(s.dataDir, "music") }

// MusicPath is a song's file.
func (s *Service) MusicPath(t model.MusicTrack) string { return filepath.Join(s.MusicDir(), t.File) }

// MusicCoverPath is a song's cover thumbnail, "" when it has none.
func (s *Service) MusicCoverPath(t model.MusicTrack) string {
	if t.Cover == "" {
		return ""
	}
	return filepath.Join(s.MusicDir(), t.Cover)
}

// MusicTracks returns the music library.
func (s *Service) MusicTracks() []model.MusicTrack {
	ts, err := s.st.MusicTracks()
	if err != nil {
		s.log.Error("music library", "err", err)
	}
	return ts
}

// ImportMusic adds songs to the library: files, and the music in folders
// (with their subfolders). Each is copied into the music folder, so it
// keeps playing when the original moves. It can take a while (every song
// is decoded once, to check it plays and to measure its loudness), so call
// it off the UI thread.
func (s *Service) ImportMusic(paths []string) MusicImport {
	var res MusicImport
	var files []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			res.Problems = append(res.Problems, fmt.Sprintf("%s: %v", filepath.Base(p), errors.Unwrap(err)))
			continue
		}
		if !st.IsDir() {
			files = append(files, p)
			continue
		}
		found := 0
		filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil || (d.IsDir() && path != p && strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if !d.IsDir() && IsAudioFile(path) {
				if found++; found > musicMaxFiles {
					res.Problems = append(res.Problems, fmt.Sprintf("%s: only the first %d songs were added", filepath.Base(p), musicMaxFiles))
					return filepath.SkipAll
				}
				files = append(files, path)
			}
			return nil
		})
		if found == 0 {
			res.Problems = append(res.Problems, filepath.Base(p)+": no music in this folder")
		}
	}
	for _, f := range files {
		t, err := s.importSong(f)
		switch {
		case errors.Is(err, store.ErrDuplicate):
			res.Already++
		case err != nil:
			res.Problems = append(res.Problems, filepath.Base(f)+": "+err.Error())
		default:
			res.Added = append(res.Added, t)
		}
	}
	if len(res.Added) > 0 {
		s.log.Info("music added", "songs", len(res.Added), "already", res.Already, "problems", len(res.Problems))
		s.emit(Event{Kind: EvMusic})
	}
	return res
}

// song is a song being added, with its cover picture, if any.
type song struct {
	model.MusicTrack
	cover []byte
}

// importSong copies one file into the library.
func (s *Service) importSong(src string) (model.MusicTrack, error) {
	var t song
	ext := strings.ToLower(filepath.Ext(src))
	if name, ok := otherAudio[ext]; ok {
		return t.MusicTrack, fmt.Errorf("%s files can't be played; convert it to MP3, Ogg or WAV", name)
	}
	if !IsMusicFile(src) {
		return t.MusicTrack, errors.New("not a music file (MP3, Ogg or WAV)")
	}
	in, err := os.Open(src)
	if err != nil {
		return t.MusicTrack, errors.Unwrap(err)
	}
	defer in.Close()
	if st, err := in.Stat(); err == nil && st.Size() > musicMaxSize {
		return t.MusicTrack, fmt.Errorf("too big (%d MB)", st.Size()>>20)
	}
	if s.dataDir == "" {
		return t.MusicTrack, errors.New("no data folder to keep music in")
	}
	dir := s.MusicDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return t.MusicTrack, err
	}

	// Copy it in, hashing on the way, under a temporary name (gone once
	// renamed).
	tmp, err := os.CreateTemp(dir, ".adding-*"+ext)
	if err != nil {
		return t.MusicTrack, err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, err = io.Copy(tmp, io.TeeReader(in, h))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return t.MusicTrack, fmt.Errorf("copying: %w", err)
	}
	t.Hash = hex.EncodeToString(h.Sum(nil))
	if have, err := s.st.HasMusicHash(t.Hash); err != nil {
		return t.MusicTrack, err
	} else if have {
		return t.MusicTrack, store.ErrDuplicate
	}

	// It must play to its end; measuring its loudness checks that.
	st, err := sound.OpenFile(tmp.Name())
	if err != nil {
		return t.MusicTrack, err
	}
	frames, gain, err := sound.Measure(st)
	st.Close()
	if err != nil {
		return t.MusicTrack, fmt.Errorf("can't be played to its end: %w", err)
	}
	if frames < sound.SampleRate/2 {
		return t.MusicTrack, errors.New("shorter than half a second")
	}
	t.Duration = time.Duration(frames) * time.Second / sound.SampleRate
	t.Gain = gain

	readTags(&t, tmp.Name())
	if t.Title == "" {
		t.Title = titleFromName(src)
	}
	// Files are named by their hash, so the same song is the same file.
	base := t.Hash[:16]
	t.File = base + ext
	if t.cover != nil {
		if err := writeCover(filepath.Join(dir, base+".jpg"), t.cover); err == nil {
			t.Cover = base + ".jpg"
		}
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, t.File)); err != nil {
		return t.MusicTrack, err
	}
	t.AddedAt = s.now()
	added, err := s.st.AddMusicTrack(t.MusicTrack)
	if errors.Is(err, store.ErrDuplicate) {
		return added, err // added meanwhile: the files are the same as its
	}
	if err != nil {
		s.removeSongFiles(t.MusicTrack)
		return added, err
	}
	return added, nil
}

// readTags fills in the title, artist, album and cover from the file's
// tags (ID3, Vorbis comments), where it has them.
func readTags(t *song, path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	m, err := tag.ReadFrom(f)
	if err != nil {
		return
	}
	clean := func(s string) string { return strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ") }
	t.Title, t.Artist, t.Album = clean(m.Title()), clean(m.Artist()), clean(m.Album())
	if t.Artist == "" {
		t.Artist = clean(m.AlbumArtist())
	}
	if p := m.Picture(); p != nil && len(p.Data) > 0 {
		t.cover = p.Data
	}
}

// titleFromName makes a title of a file name: "02_lazy-sunday.mp3" →
// "02 lazy sunday".
func titleFromName(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	name = strings.NewReplacer("_", " ").Replace(name)
	if t := strings.Join(strings.Fields(name), " "); t != "" {
		return t
	}
	return "Untitled"
}

// writeCover saves a square thumbnail of a cover picture, cropped to its
// middle.
func writeCover(path string, data []byte) error {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	if side < 1 {
		return errors.New("empty cover")
	}
	src := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, musicCoverPx, musicCoverPx))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, src, draw.Src, nil)
	return writeJPEG(path, dst)
}

// RemoveMusicTrack takes a song out of the library and deletes its copy.
// It may wait up to a second for the file to be closed: call it off the
// UI thread.
func (s *Service) RemoveMusicTrack(id int64) error {
	for _, t := range s.MusicTracks() {
		if t.ID != id {
			continue
		}
		if err := s.st.DeleteMusicTrack(id); err != nil {
			return err
		}
		s.removeSongFiles(t)
		s.emit(Event{Kind: EvMusic})
		return nil
	}
	return store.ErrNotFound
}

// removeSongFiles deletes a song's copy and cover. Windows can't delete a
// file that is open, and a song that was just playing may take a moment
// to be closed, so it tries a few times.
func (s *Service) removeSongFiles(t model.MusicTrack) {
	for _, name := range []string{t.File, t.Cover} {
		if name == "" || filepath.Base(name) != name { // only ever inside the music folder
			continue
		}
		p := filepath.Join(s.MusicDir(), name)
		for try := 0; ; try++ {
			err := os.Remove(p)
			if err == nil || errors.Is(err, fs.ErrNotExist) || try == 10 {
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					s.log.Warn("removing a song's file", "file", p, "err", err)
				}
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// SetMusicFavourite marks or unmarks a song as a favourite.
func (s *Service) SetMusicFavourite(id int64, on bool) error {
	if err := s.st.SetMusicFavourite(id, on); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}
