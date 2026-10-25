package app

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"nogame/assets"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// A new user starts with the first photo No-Game comes with, and both are
// there to pick again: copies in the backgrounds folder. Forgotten, one
// stays forgotten when the app starts again.
func TestBuiltinBackgroundsForANewUser(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	dir := t.TempDir()
	s, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, b := range BuiltinBackgrounds {
		p := filepath.Join(dir, "backgrounds", b.Copy)
		got, err := os.ReadFile(p)
		want, _ := assets.Backgrounds.ReadFile("backgrounds/" + b.File)
		if err != nil || len(want) == 0 || !bytes.Equal(got, want) {
			t.Fatalf("%s: copy %v", b.File, err)
		}
		if !backgroundName.MatchString(b.Copy) {
			t.Fatalf("%s: a name the cleanup doesn't know", b.Copy)
		}
		paths = append(paths, p)
	}
	set := s.Settings()
	if s.BuiltinBackgroundName(paths[0]) != "Dusk sky" || s.BuiltinBackgroundName(filepath.Join(dir, "x.jpg")) != "" {
		t.Fatal("the photos are known by name")
	}
	if set.BackgroundImage != paths[0] || set.BackgroundShow != model.BackgroundShowImage || !slices.Equal(set.RecentBackgrounds, paths) {
		t.Fatalf("background %q, recent %v", set.BackgroundImage, set.RecentBackgrounds)
	}
	if err := s.ForgetRecentBackground(paths[1]); err != nil {
		t.Fatal(err)
	}
	again, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: dir}) // the app started again
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Settings(); slices.Contains(got.RecentBackgrounds, paths[1]) || got.BackgroundImage != paths[0] {
		t.Fatalf("after starting again: background %q, recent %v", got.BackgroundImage, got.RecentBackgrounds)
	}
	if _, err := os.Stat(paths[1]); !os.IsNotExist(err) {
		t.Fatal("a photo forgotten is deleted, and not copied again")
	}
}

// Someone who used No-Game before the photos keeps their background, and
// finds the photos among the images to pick again.
func TestBuiltinBackgroundsForAnExistingUser(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	dir := t.TempDir()
	// As an older No-Game left it: seeded, an image of theirs, no photos.
	if err := st.SetKV(kvSeeded, "1"); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "backgrounds", "background-42.jpg")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	writePNG(t, mine, 20, 10)
	set, _ := st.Settings()
	set.BackgroundImage = mine
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	got := s.Settings()
	want := []string{mine}
	for _, b := range BuiltinBackgrounds {
		want = append(want, filepath.Join(dir, "backgrounds", b.Copy))
	}
	if got.BackgroundImage != mine || !slices.Equal(got.RecentBackgrounds, want) {
		t.Fatalf("background %q, recent %v", got.BackgroundImage, got.RecentBackgrounds)
	}
}

// With no data folder known, the photos aren't copied anywhere (not into
// the working directory), and are offered once there is one.
func TestBuiltinBackgroundsWithNoDataFolder(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	s, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	noPhotos(t, s)
	st.DeleteKV(kvBuiltinBackgrounds)
	t.Chdir(t.TempDir())
	s.dataDir = "" // as when the data folder can't be found
	if err := s.offerBuiltinBackgrounds(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("backgrounds"); !os.IsNotExist(err) {
		t.Fatal("photos copied into the working directory")
	}
	if got := s.Settings(); len(got.RecentBackgrounds) != 0 {
		t.Fatalf("recent %v", got.RecentBackgrounds)
	}
	s.dataDir = t.TempDir()
	if err := s.offerBuiltinBackgrounds(false); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); len(got.RecentBackgrounds) != len(BuiltinBackgrounds) {
		t.Fatalf("offered once there is a folder: %v", got.RecentBackgrounds)
	}
}
