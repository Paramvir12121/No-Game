package app

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
)

// Leftovers of earlier runs go at start: temporary songs, and songs,
// covers and backgrounds nothing refers to. What is referred to, anything
// recent, other people's files and links stay.
func TestCleanLeftovers(t *testing.T) {
	s := musicService(t)
	noPhotos(t, s)
	src := t.TempDir()
	res := s.ImportMusic([]string{copyTestSong(t, "with-cover.mp3", src, "a.mp3")}, nil)
	if len(res.Added) != 1 || res.Added[0].Cover == "" {
		t.Fatalf("%+v", res)
	}
	song := res.Added[0]
	img := filepath.Join(src, "room.png")
	f, _ := os.Create(img)
	png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 8, 8)))
	f.Close()
	if err := s.SetBackground(img); err != nil {
		t.Fatal(err)
	}
	bg := filepath.Base(s.Settings().BackgroundImage)

	music, bgs := s.MusicDir(), filepath.Join(s.dataDir, "backgrounds")
	old := time.Now().Add(-time.Hour)
	put := func(dir, name string, when time.Time) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	age := func(dir, name string) {
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	age(music, song.File)
	age(music, song.Cover)
	age(bgs, bg)
	put(music, ".adding-123456.mp3", old)          // a crash during an import
	put(music, "0123456789abcdef.ogg", old)        // a song whose delete failed
	put(music, "0123456789abcdef.jpg", old)        // and its cover
	put(music, ".adding-999.ogg", time.Now())      // an import going on now
	put(music, "fedcba9876543210.wav", time.Now()) // copied in, not in the library yet
	put(music, "notes.txt", old)                   // not the app's
	put(music, "0123456789ABCDEF.mp3", old)        // not a name the app gives
	put(bgs, "background-1.jpg", old)              // replaced, not deleted
	put(bgs, "background-2.jpg", time.Now())       // being set now
	put(bgs, "holiday.jpg", old)
	os.Mkdir(filepath.Join(music, "aaaaaaaaaaaaaaaa.mp3"), 0o755)
	outside := filepath.Join(t.TempDir(), "elsewhere.mp3")
	os.WriteFile(outside, []byte("x"), 0o644)
	linked := runtime.GOOS != "windows" && os.Symlink(outside, filepath.Join(music, "bbbbbbbbbbbbbbbb.mp3")) == nil

	s.cleanLeftovers(context.Background())

	list := func(dir string) string {
		entries, _ := os.ReadDir(dir)
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		return strings.Join(names, " ")
	}
	want := []string{".adding-999.ogg", "0123456789ABCDEF.mp3", "aaaaaaaaaaaaaaaa.mp3", "fedcba9876543210.wav", "notes.txt", song.File, song.Cover}
	if linked {
		want = append(want, "bbbbbbbbbbbbbbbb.mp3")
	}
	sort.Strings(want)
	if got := list(music); got != strings.Join(want, " ") {
		t.Errorf("music folder:\n got %s\nwant %s", got, strings.Join(want, " "))
	}
	want = []string{"background-2.jpg", bg, "holiday.jpg"}
	sort.Strings(want)
	if got := list(bgs); got != strings.Join(want, " ") {
		t.Errorf("backgrounds:\n got %s\nwant %s", got, strings.Join(want, " "))
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("a link's target is left alone")
	}

	// With the library empty, its songs are kept (the database may have
	// been replaced); temporary files still go.
	empty := musicService(t)
	music = empty.MusicDir()
	os.MkdirAll(music, 0o755)
	put(music, "0123456789abcdef.mp3", old)
	put(music, ".adding-1.wav", old)
	empty.cleanLeftovers(context.Background())
	if got := list(music); got != "0123456789abcdef.mp3" {
		t.Errorf("empty library: %s", got)
	}
}

// While a damaged database is set aside (it may be recovered, and still
// refers to them), songs and backgrounds nothing in the new one refers to
// are kept; temporary songs still go. Once it is gone, they go too.
func TestCleanLeftoversKeepsWhatASetAsideDatabaseUses(t *testing.T) {
	s := musicService(t)
	if _, err := s.st.AddMusicTrack(model.MusicTrack{Title: "New", File: "aaaaaaaaaaaaaaaa.mp3", Hash: "a"}); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(t.TempDir(), "room.png")
	f, _ := os.Create(img)
	png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 8, 8)))
	f.Close()
	if err := s.SetBackground(img); err != nil {
		t.Fatal(err)
	}
	music, bgs := s.MusicDir(), filepath.Join(s.dataDir, "backgrounds")
	os.MkdirAll(music, 0o755)
	old := time.Now().Add(-time.Hour)
	put := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, old, old)
	}
	song, cover := filepath.Join(music, "0123456789abcdef.mp3"), filepath.Join(music, "0123456789abcdef.jpg")
	bg, temp := filepath.Join(bgs, "background-1.jpg"), filepath.Join(music, ".adding-1.wav")
	for _, p := range []string{song, cover, bg, temp} {
		put(p)
	}
	aside := filepath.Join(s.dataDir, "nogame.db.damaged-20261021-153000")
	put(aside)

	s.cleanLeftovers(context.Background())
	for _, p := range []string{song, cover, bg} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s removed while a damaged database is set aside", filepath.Base(p))
		}
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Error("a temporary song is never in a database: it goes")
	}

	os.Remove(aside)
	s.cleanLeftovers(context.Background())
	for _, p := range []string{song, cover, bg} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s kept once the damaged database is gone", filepath.Base(p))
		}
	}
}

// With no background in the settings, the backgrounds are left alone, as
// the songs of an empty library are: the database may have been replaced.
func TestCleanLeftoversWithNoBackgroundSet(t *testing.T) {
	s := musicService(t)
	noPhotos(t, s)
	bgs := filepath.Join(s.dataDir, "backgrounds")
	os.MkdirAll(bgs, 0o755)
	old := time.Now().Add(-time.Hour)
	var files []string
	for _, name := range []string{"background-1.jpg", "video-2.mp4", "video-2.jpg"} {
		p := filepath.Join(bgs, name)
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, old, old)
		files = append(files, p)
	}
	s.cleanLeftovers(context.Background())
	for _, p := range files {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s removed with no background set", filepath.Base(p))
		}
	}
}
