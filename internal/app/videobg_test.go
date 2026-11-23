package app

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

func bgService(t *testing.T) (*Service, string, *time.Time) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dir := t.TempDir()
	now := time.Date(2026, 10, 20, 9, 0, 0, 0, time.Local)
	s, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: dir, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	noPhotos(t, s)
	return s, dir, &now
}

func writeTestGIF(t *testing.T, path string, frames int) {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: 32, Height: 18}}
	for i := 0; i < frames; i++ {
		img := image.NewPaletted(image.Rect(0, 0, 32, 18), pal)
		img.Pix[0] = uint8(i % 2)
		g.Image, g.Delay = append(g.Image, img), append(g.Delay, 4)
	}
	f, _ := os.Create(path)
	if err := gif.EncodeAll(f, g); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// noPhotos puts s as it was before the photos No-Game comes with: the
// gradient, no images to pick again, and no copies.
func noPhotos(t *testing.T, s *Service) {
	t.Helper()
	st := s.Settings()
	st.BackgroundImage, st.RecentBackgrounds = "", nil
	if err := s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	for _, b := range BuiltinBackgrounds {
		os.Remove(filepath.Join(s.dataDir, "backgrounds", b.Copy))
	}
}

// Images used are kept to pick again, the newest first and no more than
// 16; one pushed off the end is deleted, the one shown never is.
func TestRecentBackgrounds(t *testing.T) {
	s, _, now := bgService(t)
	src := t.TempDir()
	var copies []string
	n := model.MaxRecentBackgrounds + 2
	for i := 0; i < n; i++ {
		p := filepath.Join(src, "photo.png")
		writePNG(t, p, 20+i, 10)
		*now = now.Add(time.Second)
		if err := s.SetBackground(p); err != nil {
			t.Fatal(err)
		}
		copies = append(copies, s.Settings().BackgroundImage)
	}
	st := s.Settings()
	var want []string
	for i := n - 1; i >= 2; i-- {
		want = append(want, copies[i])
	}
	if model.MaxRecentBackgrounds != 16 || !slices.Equal(st.RecentBackgrounds, want) {
		t.Fatalf("recent %v\nwant %v", st.RecentBackgrounds, want)
	}
	for i, p := range copies {
		_, err := os.Stat(p)
		if gone := os.IsNotExist(err); gone != (i < 2) {
			t.Fatalf("copy %d gone=%v", i, gone)
		}
	}
	// Picking one again brings it to the front; nothing is lost.
	if err := s.ApplyRecentBackground(copies[3]); err != nil {
		t.Fatal(err)
	}
	st = s.Settings()
	if st.BackgroundImage != copies[3] || st.RecentBackgrounds[0] != copies[3] || len(st.RecentBackgrounds) != model.MaxRecentBackgrounds {
		t.Fatalf("applied %+v", st.RecentBackgrounds)
	}
	if err := s.ApplyRecentBackground(copies[0]); err == nil {
		t.Fatal("an image no longer among the recent ones")
	}
	// The gradient: the image stays to pick again.
	if err := s.ClearBackground(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copies[3]); err != nil || !slices.Contains(s.Settings().RecentBackgrounds, copies[3]) {
		t.Fatal("cleared image lost")
	}
	// Forgetting one deletes it.
	if err := s.ForgetRecentBackground(copies[4]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copies[4]); !os.IsNotExist(err) || slices.Contains(s.Settings().RecentBackgrounds, copies[4]) {
		t.Fatal("forgotten image kept")
	}
}

// A background video is copied with a still of its first frame; image and
// video are both kept and either can be shown.
func TestBackgroundVideo(t *testing.T) {
	s, dir, now := bgService(t)
	img := filepath.Join(t.TempDir(), "room.png")
	writePNG(t, img, 40, 20)
	s.SetBackground(img)
	clip := filepath.Join(t.TempDir(), "rain.gif")
	writeTestGIF(t, clip, 3)
	if err := s.SetBackgroundVideo(filepath.Join(t.TempDir(), "notes.txt")); err == nil {
		t.Fatal("a text file")
	}
	junk := filepath.Join(t.TempDir(), "broken.gif")
	os.WriteFile(junk, []byte("GIF89a nope"), 0o644)
	if err := s.SetBackgroundVideo(junk); err == nil || s.Settings().BackgroundVideo != "" {
		t.Fatalf("a broken video: %v", err)
	}
	*now = now.Add(time.Second)
	if err := s.SetBackgroundVideo(clip); err != nil {
		t.Fatal(err)
	}
	st := s.Settings()
	if v, ok := s.VideoShown(); !ok || v != st.BackgroundVideo || filepath.Dir(v) != filepath.Join(dir, "backgrounds") {
		t.Fatalf("video %q %v", v, ok)
	}
	if _, err := os.Stat(VideoPoster(st.BackgroundVideo)); err != nil {
		t.Fatal("no still")
	}
	if st.BackgroundImage == "" {
		t.Fatal("the image is kept alongside the video")
	}
	if err := s.ShowBackground(model.BackgroundShowImage); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.VideoShown(); ok {
		t.Fatal("the image should show")
	}
	// A new video shows; the old one stays among the recent ones, to pick again.
	old := st.BackgroundVideo
	*now = now.Add(time.Second)
	if err := s.SetBackgroundVideo(clip); err != nil {
		t.Fatal(err)
	}
	cur := s.Settings().BackgroundVideo
	if r := s.Settings().RecentVideos; len(r) != 2 || r[0] != cur || r[1] != old {
		t.Fatalf("recent videos %v", r)
	}
	for _, p := range []string{old, VideoPoster(old)} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s gone", p)
		}
	}
	if err := s.RemoveBackgroundVideo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cur); err != nil || s.Settings().BackgroundShow != model.BackgroundShowImage {
		t.Fatal("removing it from the background should keep it to pick again")
	}
	if err := s.ShowBackground(model.BackgroundShowVideo); err == nil {
		t.Fatal("no video to show")
	}
	// Picking a recent one shows it again.
	if err := s.ApplyRecentVideo(old); err != nil {
		t.Fatal(err)
	}
	if v, ok := s.VideoShown(); !ok || v != old || s.Settings().RecentVideos[0] != old {
		t.Fatalf("applied %q %v %v", v, ok, s.Settings().RecentVideos)
	}
	if err := s.ApplyRecentVideo(filepath.Join(dir, "elsewhere.mp4")); err == nil {
		t.Fatal("not a recent video")
	}
	// Forgetting the one shown deletes it and shows the image.
	if err := s.ForgetRecentVideo(old); err != nil {
		t.Fatal(err)
	}
	st = s.Settings()
	if st.BackgroundVideo != "" || st.BackgroundShow != model.BackgroundShowImage || slices.Contains(st.RecentVideos, old) {
		t.Fatalf("forgot %+v", st.RecentVideos)
	}
	for _, p := range []string{old, VideoPoster(old)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s left", p)
		}
	}
}

// Up to 8 videos are kept; the oldest past that is deleted with its still.
// One whose file has gone is forgotten when picked.
func TestRecentVideosCap(t *testing.T) {
	s, _, now := bgService(t)
	clip := filepath.Join(t.TempDir(), "rain.gif")
	writeTestGIF(t, clip, 2)
	var made []string
	for i := 0; i < model.MaxRecentVideos+2; i++ {
		*now = now.Add(time.Second)
		if err := s.SetBackgroundVideo(clip); err != nil {
			t.Fatal(err)
		}
		made = append(made, s.Settings().BackgroundVideo)
	}
	r := s.Settings().RecentVideos
	if len(r) != model.MaxRecentVideos || r[0] != made[len(made)-1] {
		t.Fatalf("%d recent: %v", len(r), r)
	}
	for _, p := range made[:2] {
		if slices.Contains(r, p) {
			t.Fatalf("%s kept", p)
		}
		for _, q := range []string{p, VideoPoster(p)} {
			if _, err := os.Stat(q); !os.IsNotExist(err) {
				t.Fatalf("%s left", q)
			}
		}
	}
	gone := r[3]
	os.Remove(gone)
	if err := s.ApplyRecentVideo(gone); err == nil || slices.Contains(s.Settings().RecentVideos, gone) {
		t.Fatal("a missing video should be forgotten")
	}
	// The start-up clean-up and backups keep every recent video and its still.
	files := backgroundFiles(s.Settings())
	for _, p := range s.Settings().RecentVideos {
		if !slices.Contains(files, p) || !slices.Contains(files, VideoPoster(p)) {
			t.Fatalf("%s not among the files kept", p)
		}
	}
}

// The start-up clean-up keeps the recent images, the video and its still.
func TestCleanupKeepsBackgrounds(t *testing.T) {
	s, dir, _ := bgService(t)
	for i := 0; i < 2; i++ {
		img := filepath.Join(t.TempDir(), "room.png")
		writePNG(t, img, 40+i, 20)
		s.SetBackground(img)
	}
	clip := filepath.Join(t.TempDir(), "rain.gif")
	writeTestGIF(t, clip, 2)
	if err := s.SetBackgroundVideo(clip); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(dir, "backgrounds", "video-123.mp4")
	os.WriteFile(stray, []byte("x"), 0o644)
	old := time.Now().Add(-time.Hour)
	entries, _ := os.ReadDir(filepath.Join(dir, "backgrounds"))
	for _, e := range entries {
		os.Chtimes(filepath.Join(dir, "backgrounds", e.Name()), old, old)
	}
	s.cleanLeftovers(context.Background())
	for _, p := range backgroundFiles(s.Settings()) {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed", p)
		}
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatal("an unused video was kept")
	}
}

// The image shown can be forgotten: it stays while shown, and is deleted
// (not brought back among the recent ones) once another replaces it.
func TestForgetTheImageShown(t *testing.T) {
	s, _, now := bgService(t)
	var copies []string
	for i := 0; i < 2; i++ {
		p := filepath.Join(t.TempDir(), "photo.png")
		writePNG(t, p, 20+i, 10)
		*now = now.Add(time.Second)
		if err := s.SetBackground(p); err != nil {
			t.Fatal(err)
		}
		copies = append(copies, s.Settings().BackgroundImage)
	}
	shown := copies[1]
	if err := s.ForgetRecentBackground(shown); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(shown); err != nil || s.Settings().BackgroundImage != shown {
		t.Fatal("the image shown went")
	}
	if err := s.ApplyRecentBackground(copies[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(shown); !os.IsNotExist(err) || slices.Contains(s.Settings().RecentBackgrounds, shown) {
		t.Fatalf("forgotten image back: %v", s.Settings().RecentBackgrounds)
	}
}

// "Use default" for the image leaves a video showing.
func TestClearImageKeepsTheVideo(t *testing.T) {
	s, _, _ := bgService(t)
	clip := filepath.Join(t.TempDir(), "rain.gif")
	writeTestGIF(t, clip, 2)
	if err := s.SetBackgroundVideo(clip); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearBackground(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.VideoShown(); !ok {
		t.Fatal("the video stopped showing")
	}
}

// An image and a video done copying at the same time are both kept.
func TestBackgroundChangesAtOnce(t *testing.T) {
	s, _, now := bgService(t)
	img := filepath.Join(t.TempDir(), "room.png")
	writePNG(t, img, 40, 20)
	clip := filepath.Join(t.TempDir(), "rain.gif")
	writeTestGIF(t, clip, 2)
	for i := 0; i < 20; i++ {
		*now = now.Add(time.Second) // copies are named by the time
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); s.SetBackground(img) }()
		go func() { defer wg.Done(); s.SetBackgroundVideo(clip) }()
		wg.Wait()
		st := s.Settings()
		for _, p := range backgroundFiles(st) {
			if _, err := os.Stat(p); p != "" && err != nil {
				t.Fatalf("round %d: settings name a deleted file: %v", i, err)
			}
		}
		if st.BackgroundImage == "" || st.BackgroundVideo == "" {
			t.Fatalf("round %d: one change lost: %+v", i, st)
		}
	}
}
