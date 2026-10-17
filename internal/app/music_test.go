package app

import (
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nogame/internal/platform"
	"nogame/internal/store"
)

func musicService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// copyTestSong copies a song from the sound package's test files into dir
// under name.
func copyTestSong(t *testing.T, from, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "sound", "testdata", from))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportMusic(t *testing.T) {
	s := musicService(t)
	src := t.TempDir()
	tagged := copyTestSong(t, "with-cover.mp3", src, "track.mp3")
	plain := copyTestSong(t, "tone-22k-mono.ogg", src, "02_rainy_window.ogg")
	junk := filepath.Join(src, "notes.mp3")
	os.WriteFile(junk, []byte("these are not the notes you're looking for"), 0o644)
	apple := filepath.Join(src, "song.m4a")
	os.WriteFile(apple, []byte("...."), 0o644)

	res := s.ImportMusic([]string{tagged, plain, junk, apple, filepath.Join(src, "gone.mp3")})
	if len(res.Added) != 2 || len(res.Problems) != 3 {
		t.Fatalf("added %d, problems %q", len(res.Added), res.Problems)
	}
	for _, want := range []string{"notes.mp3: not an MP3", "song.m4a: M4A files can't be played", "gone.mp3: "} {
		found := false
		for _, p := range res.Problems {
			found = found || strings.HasPrefix(p, want)
		}
		if !found {
			t.Errorf("no problem %q in %q", want, res.Problems)
		}
	}

	lib := s.MusicTracks()
	if len(lib) != 2 {
		t.Fatalf("library %+v", lib)
	}
	a, b := lib[0], lib[1]
	if a.Title != "Lazy Sunday" || a.Artist != "Test Artist" || a.Album != "Test Album" {
		t.Fatalf("tags %+v", a)
	}
	if a.Duration < 900*time.Millisecond || a.Duration > 1200*time.Millisecond || a.Gain <= 0 {
		t.Fatalf("measured %+v", a)
	}
	if b.Title != "02 rainy window" || b.Artist != "" || b.Cover != "" {
		t.Fatalf("a song without tags is named after its file: %+v", b)
	}
	// The cover is a small square thumbnail.
	f, err := os.Open(s.MusicCoverPath(a))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(f)
	f.Close()
	if err != nil || img.Bounds().Dx() != musicCoverPx || img.Bounds().Dy() != musicCoverPx {
		t.Fatalf("cover: %v", err)
	}
	// The songs are copies: they play on when the originals go.
	os.Remove(tagged)
	if _, err := os.Stat(s.MusicPath(a)); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(s.MusicDir()); len(entries) != 3 { // two songs and a cover, nothing left over
		t.Fatalf("music folder: %v", entries)
	}

	// The same song again, under another name, is skipped.
	again := copyTestSong(t, "tone-22k-mono.ogg", src, "copy.ogg")
	if res := s.ImportMusic([]string{again}); len(res.Added) != 0 || res.Already != 1 {
		t.Fatalf("again: %+v", res)
	}

	if err := s.SetMusicFavourite(b.ID, true); err != nil || !s.MusicTracks()[1].Favourite {
		t.Fatalf("favourite: %v", err)
	}
	if err := s.RemoveMusicTrack(a.ID); err != nil {
		t.Fatal(err)
	}
	if len(s.MusicTracks()) != 1 {
		t.Fatal("removed")
	}
	for _, p := range []string{s.MusicPath(a), filepath.Join(s.MusicDir(), a.Cover)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s is left behind", p)
		}
	}
}

// A folder adds the music in it and its subfolders, and nothing else.
func TestImportMusicFolder(t *testing.T) {
	s := musicService(t)
	dir := t.TempDir()
	copyTestSong(t, "tone-48k-mono.mp3", dir, "a.mp3")
	copyTestSong(t, "with-cover.mp3", dir, filepath.Join("sub", "b.MP3"))
	copyTestSong(t, "tone-22k-mono.ogg", dir, filepath.Join(".hidden", "c.ogg"))
	os.WriteFile(filepath.Join(dir, "cover.jpg"), []byte("x"), 0o644)
	res := s.ImportMusic([]string{dir})
	if len(res.Added) != 2 || len(res.Problems) != 0 {
		t.Fatalf("%+v", res)
	}
	empty := t.TempDir()
	if res := s.ImportMusic([]string{empty}); len(res.Problems) != 1 {
		t.Fatalf("an empty folder: %+v", res)
	}
}
