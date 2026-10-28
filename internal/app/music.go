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
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dhowden/tag"
	"golang.org/x/image/draw"

	"nogame/internal/model"
	"nogame/internal/sound"
	"nogame/internal/store"
)

// MusicExts are the file types the music player plays.
var MusicExts = []string{".mp3", ".ogg", ".oga", ".wav"}

// otherAudio are audio types that can't be played, so dropping one (or
// choosing it, or finding it in a folder) says so instead of ignoring it.
var otherAudio = map[string]string{
	".m4a": "M4A", ".aac": "AAC", ".flac": "FLAC", ".wma": "WMA", ".opus": "Opus",
	".aif": "AIFF", ".aiff": "AIFF", ".alac": "ALAC", ".ape": "APE",
}

// AudioExts are the file types the Add songs dialog offers: those that
// play, and those that are then said to need converting.
var AudioExts = func() []string {
	exts := append([]string{}, MusicExts...)
	for e := range otherAudio {
		exts = append(exts, e)
	}
	slices.Sort(exts[len(MusicExts):])
	return exts
}()

// cantPlay explains a song of a kind that can't be played. kind is what
// the file holds; ext is its name's type, which may say otherwise (an .ogg
// file holding Opus).
func cantPlay(kind, ext string) error {
	if otherAudio[ext] == kind {
		return fmt.Errorf("%s files can't be played; convert it to MP3 or Ogg Vorbis first", kind)
	}
	return fmt.Errorf("this is %s audio, which can't be played; convert it to MP3 or Ogg Vorbis first", kind)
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
	Added     []model.MusicTrack
	Already   int      // songs already in the library
	Problems  []string // one line per file that wasn't added
	Songs     []int64  // the songs of the files given (not in folders), added or already there
	Playlists []string // the playlists the folders given went into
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
// it off the UI thread. progress, if not nil, is told how many of the
// songs found are done, as they are (from that goroutine).
func (s *Service) ImportMusic(paths []string, progress func(done, total int)) MusicImport {
	var res MusicImport
	var files []string
	var from []int // for each file, the folder given it was found in (its place in paths), or -1
	for pi, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			res.Problems = append(res.Problems, fmt.Sprintf("%s: %v", filepath.Base(p), errors.Unwrap(err)))
			continue
		}
		if !st.IsDir() {
			files, from = append(files, p), append(from, -1)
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
				files, from = append(files, path), append(from, pi)
			}
			return nil
		})
		if found == 0 {
			res.Problems = append(res.Problems, filepath.Base(p)+": no music in this folder")
		}
	}
	if progress != nil {
		progress(0, len(files))
	}

	// Songs are copied, checked and measured several at once, and added to
	// the library in the order given (an album keeps its order).
	type result struct {
		i   int
		t   model.MusicTrack
		err error
	}
	results := make([]*result, len(files)) // filled in here only, as they come
	ready := make(chan *result)
	jobs := make(chan int)
	b := &importBatch{seen: map[string]int{}}
	workers := min(max(runtime.NumCPU()-1, 1), musicImportWorkers, max(len(files), 1))
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				t, err := s.prepareSong(files[i], i, b)
				ready <- &result{i, t, err}
			}
		}()
	}
	go func() {
		for i := range files {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		close(ready)
	}()
	next, done, lastEmit := 0, 0, time.Now()
	songs := make([]int64, len(files)) // each file's song in the library, 0 for none
	for r := range ready {
		done++
		results[r.i] = r
		// Everything up to the first song not ready yet goes in now.
		for next < len(files) && results[next] != nil {
			r := results[next]
			if r.err == nil {
				r.t, r.err = s.addSong(r.t)
			}
			switch {
			case errors.Is(r.err, store.ErrDuplicate):
				res.Already++
				songs[next], _ = s.st.MusicTrackIDByHash(r.t.Hash) // the earlier copy's
			case r.err != nil:
				res.Problems = append(res.Problems, filepath.Base(files[next])+": "+r.err.Error())
			default:
				res.Added = append(res.Added, r.t)
				songs[next] = r.t.ID
			}
			next++
		}
		if progress != nil {
			progress(done, len(files))
		}
		// A long import shows its songs as they come.
		if len(res.Added) > 0 && time.Since(lastEmit) > 2*time.Second {
			s.emit(Event{Kind: EvMusic})
			lastEmit = time.Now()
		}
	}
	// The files' songs go back to the caller; each folder's go into a
	// playlist named after it.
	group := func(folder int) []int64 {
		var ids []int64
		seen := map[int64]bool{}
		for i, id := range songs {
			if from[i] == folder && id != 0 && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		return ids
	}
	res.Songs = group(-1)
	for pi, p := range paths {
		ids := group(pi)
		if len(ids) == 0 {
			continue
		}
		name, err := s.folderPlaylist(folderName(p), ids)
		if err != nil {
			res.Problems = append(res.Problems, filepath.Base(p)+": no playlist made: "+err.Error())
		} else if !slices.Contains(res.Playlists, name) {
			res.Playlists = append(res.Playlists, name)
		}
	}
	if len(res.Added) > 0 {
		s.log.Info("music added", "songs", len(res.Added), "already", res.Already, "problems", len(res.Problems))
	}
	if len(res.Added) > 0 || len(res.Playlists) > 0 {
		s.emit(Event{Kind: EvMusic})
	}
	return res
}

// musicImportWorkers is how many songs are prepared at once, at most (and
// one CPU is left for the app).
const musicImportWorkers = 4

// importBatch is what the songs of one import share: the hashes seen, so a
// song given twice is added once.
type importBatch struct {
	mu   sync.Mutex
	seen map[string]int // the earliest of the files given with that hash
}

// first reports whether the file given at i is the earliest of the batch
// with hash so far, and marks it. Songs are prepared several at once: a
// later copy prepared first doesn't keep out the earlier one, which is
// added (in order) while the later one is found a duplicate.
func (b *importBatch) first(hash string, i int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if j, ok := b.seen[hash]; ok && j < i {
		return false
	}
	b.seen[hash] = i
	return true
}

// song is a song being added, with its cover picture, if any.
type song struct {
	model.MusicTrack
	cover []byte
}

// prepareSong copies one file (the i-th given) into the music folder,
// checks it and reads its details, ready for addSong. It returns store.ErrDuplicate for a song
// already in the library or in the batch.
func (s *Service) prepareSong(src string, i int, b *importBatch) (model.MusicTrack, error) {
	var t song
	ext := strings.ToLower(filepath.Ext(src))
	if kind, ok := otherAudio[ext]; ok {
		return t.MusicTrack, cantPlay(kind, ext)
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
	if !b.first(t.Hash, i) {
		return t.MusicTrack, store.ErrDuplicate
	}
	if have, err := s.st.HasMusicHash(t.Hash); err != nil {
		return t.MusicTrack, err
	} else if have {
		return t.MusicTrack, store.ErrDuplicate
	}

	// It must play to its end; measuring its loudness checks that.
	d, gain, err := sound.MeasureFile(tmp.Name())
	if u := (*sound.UnplayableError)(nil); errors.As(err, &u) {
		return t.MusicTrack, cantPlay(u.Kind, ext)
	}
	if err != nil {
		return t.MusicTrack, err
	}
	if d < 500*time.Millisecond {
		return t.MusicTrack, errors.New("shorter than half a second")
	}
	t.Duration, t.Gain = d, gain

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
	return t.MusicTrack, nil
}

// addSong puts a prepared song in the library.
func (s *Service) addSong(t model.MusicTrack) (model.MusicTrack, error) {
	t.AddedAt = s.now()
	added, err := s.st.AddMusicTrack(t)
	if errors.Is(err, store.ErrDuplicate) {
		return added, err // added meanwhile by another import: the files are the same as its
	}
	if err != nil {
		s.removeSongFiles(t)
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

// MoveMusicTrack moves a song to place to (from 0) in the library's order,
// as when it is dragged in the song list.
func (s *Service) MoveMusicTrack(id int64, to int) error {
	var ids []int64
	found := false
	for _, t := range s.MusicTracks() {
		if t.ID == id {
			found = true
			continue
		}
		ids = append(ids, t.ID)
	}
	if !found {
		return store.ErrNotFound
	}
	to = min(max(to, 0), len(ids))
	ids = append(ids[:to], append([]int64{id}, ids[to:]...)...)
	if err := s.st.SetMusicOrder(ids); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}

// SetMusicFavourite marks or unmarks a song as a favourite.
func (s *Service) SetMusicFavourite(id int64, on bool) error {
	if err := s.st.SetMusicFavourite(id, on); err != nil {
		return err
	}
	s.emit(Event{Kind: EvMusic})
	return nil
}
