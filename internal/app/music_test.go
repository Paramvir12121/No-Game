package app

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"slices"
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

	res := s.ImportMusic([]string{tagged, plain, junk, apple, filepath.Join(src, "gone.mp3")}, nil)
	if len(res.Added) != 2 || len(res.Problems) != 3 {
		t.Fatalf("added %d, problems %q", len(res.Added), res.Problems)
	}
	for _, want := range []string{"notes.mp3: not an MP3", "song.m4a: M4A files can't be played; convert it to MP3 or Ogg Vorbis first", "gone.mp3: "} {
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
	if res := s.ImportMusic([]string{again}, nil); len(res.Added) != 0 || res.Already != 1 {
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
	res := s.ImportMusic([]string{dir}, nil)
	if len(res.Added) != 2 || len(res.Problems) != 0 {
		t.Fatalf("%+v", res)
	}
	empty := t.TempDir()
	if res := s.ImportMusic([]string{empty}, nil); len(res.Problems) != 1 {
		t.Fatalf("an empty folder: %+v", res)
	}
}

// writeTone writes a short WAV of a sine at freq, so each file is a
// different song.
func writeTone(t *testing.T, path string, freq float64) {
	t.Helper()
	const rate = 44100
	n := rate // 1 s, mono 16-bit
	b := make([]byte, 44+2*n)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+2*n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(2*n))
	for i := 0; i < n; i++ {
		v := int16(12000 * math.Sin(2*math.Pi*freq*float64(i)/rate))
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(v))
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Of a song given twice in one import, the earlier copy is kept, whichever
// is prepared first: a later one prepared first doesn't keep it out.
func TestImportBatchKeepsTheEarlierCopy(t *testing.T) {
	b := &importBatch{seen: map[string]int{}}
	if !b.first("h", 10) || !b.first("h", 2) {
		t.Fatal("the later copy, prepared first, keeps out the earlier one")
	}
	if b.first("h", 10) || b.first("h", 5) || !b.first("other", 5) {
		t.Fatal("after the earlier copy, the later ones are duplicates")
	}
}

// Songs are prepared several at once but added in the order given (an
// album keeps its order), progress is reported, and a song given twice in
// one go is added once.
func TestImportMusicInOrderWithProgress(t *testing.T) {
	s := musicService(t)
	dir := t.TempDir()
	var want []string
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("%02d track", i)
		writeTone(t, filepath.Join(dir, name+".wav"), 200+float64(i)*37)
		want = append(want, name)
	}
	twin := filepath.Join(t.TempDir(), "same as 03.wav")
	data, _ := os.ReadFile(filepath.Join(dir, "03 track.wav"))
	os.WriteFile(twin, data, 0o644)

	var seen [][2]int
	res := s.ImportMusic([]string{dir, twin}, func(done, total int) { seen = append(seen, [2]int{done, total}) })
	if len(res.Added) != 10 || res.Already != 1 || len(res.Problems) != 0 {
		t.Fatalf("added %d, already %d, problems %v", len(res.Added), res.Already, res.Problems)
	}
	var got []string
	for _, tr := range s.MusicTracks() {
		got = append(got, tr.Title)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("library order %v", got)
	}
	if len(seen) != 12 || seen[0] != [2]int{0, 11} || seen[11] != [2]int{11, 11} {
		t.Fatalf("progress %v", seen)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i][0] != seen[i-1][0]+1 {
			t.Fatalf("progress %v", seen)
		}
	}
	if entries, _ := os.ReadDir(s.MusicDir()); len(entries) != 10 {
		t.Fatalf("music folder holds %d files, want the 10 songs and nothing left over", len(entries))
	}
}

// Songs can be put in any order, which is kept; a new song goes at the end.
func TestMoveMusicTrack(t *testing.T) {
	s := musicService(t)
	dir := t.TempDir()
	for i, name := range []string{"a", "b", "c"} {
		writeTone(t, filepath.Join(dir, name+".wav"), 300+float64(i)*50)
	}
	if res := s.ImportMusic([]string{dir}, nil); len(res.Added) != 3 {
		t.Fatal(res)
	}
	titles := func() string {
		var out []string
		for _, tr := range s.MusicTracks() {
			out = append(out, tr.Title)
		}
		return strings.Join(out, ",")
	}
	c := s.MusicTracks()[2]
	if err := s.MoveMusicTrack(c.ID, 0); err != nil || titles() != "c,a,b" {
		t.Fatalf("to the top: %s (%v)", titles(), err)
	}
	if err := s.MoveMusicTrack(c.ID, 99); err != nil || titles() != "a,b,c" {
		t.Fatalf("past the end: %s (%v)", titles(), err)
	}
	if err := s.MoveMusicTrack(c.ID, 1); err != nil || titles() != "a,c,b" {
		t.Fatalf("to the middle: %s (%v)", titles(), err)
	}
	writeTone(t, filepath.Join(dir, "d.wav"), 777)
	s.ImportMusic([]string{filepath.Join(dir, "d.wav")}, nil)
	if titles() != "a,c,b,d" {
		t.Fatalf("a new song: %s", titles())
	}
	if err := s.MoveMusicTrack(12345, 0); err == nil {
		t.Fatal("an unknown song")
	}
}

// oggOpus is the start of an Ogg Opus file: a page holding its OpusHead
// packet.
func oggOpus() []byte {
	head := []byte("OpusHead\x01\x02\x38\x01\x80\xbb\x00\x00\x00\x00\x00")
	p := append([]byte("OggS\x00\x02"), make([]byte, 20)...)
	p = append(p, 1, byte(len(head)))
	return append(p, head...)
}

// Opus and FLAC are named and the fix is said, whether the file's name or
// only its contents tell; in a folder they are reported the same way, as
// M4A is.
func TestImportMusicNamesOpusAndFLAC(t *testing.T) {
	s := musicService(t)
	src := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(src, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	flac := append([]byte("fLaC\x00\x00\x00\x22"), make([]byte, 64)...)
	files := []string{
		write("song.opus", oggOpus()),
		write("voice.ogg", oggOpus()),
		write("album.flac", flac),
		write("track.mp3", flac),
	}
	res := s.ImportMusic(files, nil)
	want := []string{
		"song.opus: Opus files can't be played; convert it to MP3 or Ogg Vorbis first",
		"voice.ogg: this is Opus audio, which can't be played; convert it to MP3 or Ogg Vorbis first",
		"album.flac: FLAC files can't be played; convert it to MP3 or Ogg Vorbis first",
		"track.mp3: this is FLAC audio, which can't be played; convert it to MP3 or Ogg Vorbis first",
	}
	if len(res.Added) != 0 || strings.Join(res.Problems, "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems:\n%s", strings.Join(res.Problems, "\n"))
	}
	if entries, _ := os.ReadDir(s.MusicDir()); len(entries) != 0 {
		t.Fatalf("music folder: %v", entries)
	}

	// In a folder, beside a song that plays.
	copyTestSong(t, "tone-22k-mono.ogg", src, "rain.ogg")
	res = s.ImportMusic([]string{src}, nil)
	if len(res.Added) != 1 || len(res.Problems) != 4 {
		t.Fatalf("folder: added %d, problems %q", len(res.Added), res.Problems)
	}

	// The Add songs dialog offers them, so choosing one says so too.
	for _, e := range []string{".mp3", ".ogg", ".flac", ".opus", ".m4a"} {
		if !slices.Contains(AudioExts, e) {
			t.Errorf("the dialog doesn't offer %s", e)
		}
	}
	if !IsAudioFile("a.FLAC") || !IsAudioFile("b.opus") || IsMusicFile("b.opus") {
		t.Fatal("FLAC and Opus are audio that doesn't play")
	}
}

// A folder of music added comes back with its songs, in order, under the
// name its playlist would have; FolderPlaylist makes that playlist, and
// added again it gets the new songs only. The songs of the files given
// come back for the caller. Names are tidied, and refused empty, too long
// or taken.
func TestMusicPlaylistsFromFolders(t *testing.T) {
	s := musicService(t)
	src := t.TempDir()
	folder := filepath.Join(src, "Lo-fi")
	copyTestSong(t, "with-cover.mp3", folder, "1.mp3")
	copyTestSong(t, "tone-22k-mono.ogg", folder, "2.ogg")
	loose := copyTestSong(t, "tone-48k-mono.mp3", src, "loose.mp3")
	res := s.ImportMusic([]string{folder, loose}, nil)
	if len(res.Added) != 3 || len(res.Songs) != 1 || res.Songs[0] != res.Added[2].ID || len(res.Folders) != 1 {
		t.Fatalf("added %d, songs %v, folders %+v", len(res.Added), res.Songs, res.Folders)
	}
	f := res.Folders[0]
	if f.Name != "Lo-fi" || !slices.Equal(f.Songs, []int64{res.Added[0].ID, res.Added[1].ID}) || len(s.MusicPlaylists()) != 0 {
		t.Fatalf("the folder: %+v; no playlist made by itself", f)
	}
	lofiPl, err := s.FolderPlaylist(f.Name, f.Songs)
	if err != nil || lofiPl.Name != "Lo-fi" {
		t.Fatal(lofiPl, err)
	}
	pls := s.MusicPlaylists()
	if len(pls) != 1 || !slices.Equal(pls[0].Tracks, f.Songs) {
		t.Fatalf("the folder's playlist: %+v", pls)
	}
	lofi := pls[0].ID

	// Again, with the loose song now in the folder too: no song twice.
	copyTestSong(t, "tone-48k-mono.mp3", folder, "3.mp3")
	res = s.ImportMusic([]string{folder}, nil)
	if len(res.Added) != 0 || res.Already != 3 || len(res.Folders) != 1 || len(res.Folders[0].Songs) != 3 {
		t.Fatalf("again: added %d, already %d, folders %+v", len(res.Added), res.Already, res.Folders)
	}
	if again, err := s.FolderPlaylist("lo-fi", res.Folders[0].Songs); err != nil || again.ID != lofi {
		t.Fatalf("the same playlist, case aside: %+v %v", again, err)
	}
	loo := s.MusicTracks()[2].ID
	if got := s.MusicPlaylists()[0].Tracks; len(got) != 3 || got[2] != loo {
		t.Fatalf("the folder's playlist gets the song new to it: %v", got)
	}

	for name, want := range map[string]error{"   ": errPlaylistNoName, strings.Repeat("x", 41): errPlaylistLong} {
		if _, err := s.CreateMusicPlaylist(name); err != want {
			t.Errorf("%q: %v, want %v", name, err, want)
		}
	}
	if _, err := s.CreateMusicPlaylist("lo-FI"); !errors.Is(err, store.ErrPlaylistName) {
		t.Fatalf("a name taken: %v", err)
	}
	deep, err := s.CreateMusicPlaylist("  Deep   work ")
	if err != nil || deep.Name != "Deep work" {
		t.Fatalf("tidied: %q %v", deep.Name, err)
	}
	if err := s.AddToMusicPlaylist(deep.ID, loo); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveInMusicPlaylist(lofi, loo, 0); err != nil {
		t.Fatal(err)
	}
	first := s.MusicTracks()[0].ID
	if err := s.RemoveMusicTrack(first); err != nil {
		t.Fatal(err)
	}
	for _, p := range s.MusicPlaylists() {
		if p.ID == lofi && (len(p.Tracks) != 2 || p.Tracks[0] != loo) {
			t.Fatalf("moved first, a removed song gone: %v", p.Tracks)
		}
	}
	if err := s.DeleteMusicPlaylist(deep.ID); err != nil || len(s.MusicTracks()) != 2 || len(s.MusicPlaylists()) != 1 {
		t.Fatalf("deleted, its songs kept: %v", err)
	}
	if err := s.MoveInMusicPlaylist(lofi, first, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("moving a song not in it: %v", err)
	}
}

func TestMusicFolderName(t *testing.T) {
	for in, want := range map[string]string{
		filepath.Join("music", "Lo-fi") + string(filepath.Separator): "Lo-fi",
		string(filepath.Separator):                                   "Folder",
		strings.Repeat("y", 50):                                      strings.Repeat("y", 40),
	} {
		if got := MusicFolderName(in); got != want {
			t.Errorf("MusicFolderName(%q) = %q, want %q", in, got, want)
		}
	}
}
