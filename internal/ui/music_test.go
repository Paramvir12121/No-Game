package ui

import (
	"encoding/binary"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/music"
	"nogame/internal/sound"
)

// musicUI is a test UI whose music player runs on the test's thread: work
// "in the background" runs at once, the ticker doesn't run, and songs
// ending are handed over by the test.
func musicUI(t *testing.T) (*UI, *sound.Player) {
	t.Helper()
	u := newTestUI(t)
	u.background = func(f func()) { f() }
	u.toast.after = func(time.Duration, func()) {}
	pl := newSilentPlayer()
	u.music.setPlayer(pl)
	u.music.stopListening()
	u.music.every = func(time.Duration, func()) func() { return func() {} }
	// The song playing at the end is closed before the temporary folders
	// are removed (Windows can't delete an open file). Linux can, so there
	// the test checks that no song is left open.
	t.Cleanup(func() {
		pl.StopMusic()
		if open := openSongFiles(u.svc.MusicDir()); len(open) > 0 {
			t.Errorf("songs still open after stopping: %v", open)
		}
	})
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 760))
	return u, pl
}

// testSong copies one of the sound package's test songs to a temporary
// folder.
func testSong(t *testing.T, name, as string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "sound", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), as)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// addSongs adds two songs: "Lazy Sunday" (1 s) and "rain" (2 s).
func addSongs(t *testing.T, u *UI) {
	t.Helper()
	res := u.svc.ImportMusic([]string{testSong(t, "with-cover.mp3", "a.mp3"), testSong(t, "tone-22k-mono.ogg", "rain.ogg")}, nil)
	if len(res.Added) != 2 {
		t.Fatalf("%+v", res)
	}
}

func TestMusicBarFromEmptyToDroppedSongs(t *testing.T) {
	u, _ := musicUI(t)
	b := u.dash.music
	if b.titleText != "No music yet" || !b.play.disabled {
		t.Fatalf("empty: %q, play disabled %v", b.titleText, b.play.disabled)
	}
	test.Tap(b.play) // nothing to play
	if u.music.playing {
		t.Fatal("playing nothing")
	}

	// Songs dropped on the window are added; an image beside them still
	// becomes the background, and other files are left alone.
	img := filepath.Join(t.TempDir(), "room.png")
	f, _ := os.Create(img)
	png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 32, 20)))
	f.Close()
	txt := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(txt, []byte("x"), 0o644)
	u.onDropped(fyne.Position{}, []fyne.URI{
		storage.NewFileURI(testSong(t, "with-cover.mp3", "a.mp3")),
		storage.NewFileURI(img),
		storage.NewFileURI(txt),
		storage.NewFileURI(testSong(t, "tone-22k-mono.ogg", "rain.ogg")),
	})
	if n := len(u.music.tracks()); n != 2 {
		t.Fatalf("%d songs after the drop", n)
	}
	if !u.toast.noteBar.Visible() || u.toast.noteMsg.Text != "Added 2 songs" {
		t.Fatalf("notice %q", u.toast.noteMsg.Text)
	}
	if u.svc.Settings().BackgroundImage == "" {
		t.Fatal("the image became the background")
	}
	if b.titleText != "Lazy Sunday" || b.subText != "Test Artist · Test Album" || b.play.disabled || !b.cover.Visible() {
		t.Fatalf("the first song shows, paused: %q / %q", b.titleText, b.subText)
	}

	// The same songs again: nothing new, and it says so.
	u.onDropped(fyne.Position{}, []fyne.URI{storage.NewFileURI(testSong(t, "with-cover.mp3", "again.mp3"))})
	if u.toast.noteMsg.Text != "1 song already in your music" {
		t.Fatalf("notice %q", u.toast.noteMsg.Text)
	}
}

func TestMusicPlayPauseNextPrev(t *testing.T) {
	u, pl := musicUI(t)
	addSongs(t, u)
	c, b := u.music, u.dash.music
	first := c.cur
	test.Tap(b.play)
	if !c.playing || c.loaded == 0 || c.loadedTrack != first {
		t.Fatalf("playing %v, loaded %d (%d)", c.playing, c.loaded, c.loadedTrack)
	}
	if b.play.icon != theme.MediaPauseIcon() {
		t.Fatal("the button turns into Pause")
	}
	test.Tap(b.next)
	if c.cur == first || c.loadedTrack != c.cur || !c.playing {
		t.Fatal("next plays the next song")
	}
	if b.titleText != "rain" {
		t.Fatalf("title %q", b.titleText)
	}
	// Within the first seconds Previous goes back a song; later it
	// restarts the song.
	test.Tap(b.prev)
	if c.cur != first {
		t.Fatal("previous")
	}
	pl.SeekMusic(int64(1.5 * sound.SampleRate)) // pretend it played on
	test.Tap(b.next)
	pl.SeekMusic(int64(1.5 * sound.SampleRate))
	if pos, _ := c.position(); pos < time.Second {
		t.Fatalf("at %v", pos)
	}
	test.Tap(b.play)
	if c.playing {
		t.Fatal("paused")
	}

	// The state is remembered, paused where it was.
	c2 := newMusicCtl(u)
	if c2.cur != c.cur || c2.playing {
		t.Fatalf("restored %d (playing %v), want %d paused", c2.cur, c2.playing, c.cur)
	}
	if pos, _ := c2.position(); pos < 1400*time.Millisecond || pos > 1600*time.Millisecond {
		t.Fatalf("restored at %v", pos)
	}
}

// At the end of a song the next one plays; at the end of the list (repeat
// off) the music stops at the top of the list.
func TestMusicPlaysThroughTheList(t *testing.T) {
	u, pl := musicUI(t)
	addSongs(t, u)
	c := u.music
	first := c.cur
	c.play()
	buf := make([]byte, 4096)
	playOut := func() uint64 {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			pl.Read(buf)
			select {
			case id := <-pl.MusicEnded():
				return id
			default:
			}
			if time.Now().After(deadline) {
				t.Fatal("the song never ended")
			}
		}
	}
	c.ended(playOut())
	if c.cur == first || !c.playing {
		t.Fatal("the second song plays")
	}
	c.ended(playOut())
	if c.playing || c.cur != first || c.loaded != 0 {
		t.Fatalf("stopped at the top: playing %v, current %d", c.playing, c.cur)
	}

	// Repeat one plays the song again.
	c.cycleRepeat()
	c.cycleRepeat()
	if c.q.Repeat != music.RepeatOne || u.dash.music.repeat.badge != "1" {
		t.Fatal("repeat one, marked 1")
	}
	c.play()
	c.ended(playOut())
	if c.cur != first || !c.playing {
		t.Fatal("repeat one")
	}
}

func TestMusicResumeVolumeAndFavourite(t *testing.T) {
	u, pl := musicUI(t)
	addSongs(t, u)
	c, b := u.music, u.dash.music
	// A song paused halfway (a remembered position) plays on from there.
	c.seek(0.5)
	if pos, length := c.position(); pos < length*4/10 || pos > length*6/10 {
		t.Fatalf("at %v of %v", pos, length)
	}
	c.play()
	if _, at, _ := pl.MusicPosition(); at < sound.SampleRate*4/10 {
		t.Fatalf("started at frame %d", at)
	}

	b.vol.SetValue(0.3)
	if c.vol != 0.3 {
		t.Fatal("volume")
	}
	if !b.sliderShown {
		t.Fatal("a 1280 px window has room for the slider")
	}
	test.Tap(b.speaker)
	if !c.muted || b.vol.Value != 0 {
		t.Fatal("the speaker mutes")
	}
	test.Tap(b.speaker)
	if c.muted || b.vol.Value != 0.3 {
		t.Fatal("and unmutes, back to the volume")
	}

	test.Tap(b.star)
	if tr, _ := c.track(); !tr.Favourite || !b.star.lit {
		t.Fatal("the star marks the song a favourite")
	}
	c.setSource(srcFavourites)
	if c.q.Len() != 1 {
		t.Fatal("Favourites plays the starred song only")
	}
}

// Mute works the same in both layouts of the bar: the speaker (and, on a
// narrow bar, the popup's mute button) shows muted for a volume of 0 too,
// and tapping it then goes back to the last volume heard. The popup is
// made once, however often it opens.
func TestMusicMuteInBothLayouts(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	c, b := u.music, u.dash.music
	shows := func(what string, b *musicButton, muted bool) {
		t.Helper()
		icon := theme.VolumeUpIcon()
		if muted {
			icon = theme.VolumeMuteIcon()
		}
		if b.icon != icon {
			t.Errorf("%s: the icon shows muted %v, want %v", what, b.icon == theme.VolumeMuteIcon(), muted)
		}
	}

	// Wide: the slider shows, the speaker mutes.
	b.vol.SetValue(0.3)
	b.vol.OnChangeEnded(0.3)
	test.Tap(b.speaker)
	shows("wide, muted", b.speaker, true)
	if !c.muted || b.vol.Value != 0 {
		t.Fatal("wide: muted")
	}
	// Turned down to 0, the speaker shows muted, and tapping it brings the
	// last volume back.
	test.Tap(b.speaker)
	b.vol.SetValue(0)
	b.vol.OnChangeEnded(0)
	shows("wide, at 0", b.speaker, true)
	test.Tap(b.speaker)
	shows("wide, back", b.speaker, false)
	if c.muted || c.vol != 0.3 || b.vol.Value != 0.3 {
		t.Fatalf("wide, at 0, unmuted: muted %v, volume %v, slider %v", c.muted, c.vol, b.vol.Value)
	}
	test.Tap(b.speaker) // muted here, and seen in the narrow bar

	// Narrow: the speaker opens a slider and a mute button.
	u.w.Resize(fyne.NewSize(1040, 760))
	if b.sliderShown {
		t.Fatal("1040 px has no room for the slider")
	}
	test.Tap(b.speaker)
	if b.pop == nil || !b.pop.Visible() || !c.muted {
		t.Fatal("the speaker opens the volume popup, and doesn't unmute")
	}
	shows("popup, muted elsewhere", b.popMute, true)
	if !b.popMute.lit || b.popVol.Value != 0 {
		t.Fatal("the popup shows the mute set on the wide bar")
	}
	test.Tap(b.popMute)
	shows("popup, unmuted", b.popMute, false)
	shows("speaker, unmuted", b.speaker, false)
	if c.muted || b.popMute.lit || b.popVol.Value != 0.3 {
		t.Fatalf("popup, unmuted: muted %v, lit %v, slider %v", c.muted, b.popMute.lit, b.popVol.Value)
	}
	test.Tap(b.popMute)
	if !c.muted || !b.popMute.lit || b.popVol.Value != 0 {
		t.Fatal("popup: muted again")
	}
	test.Tap(b.popMute)

	// Down to 0 with the popup's slider: muted to look at, and the button
	// brings the volume back.
	b.popVol.SetValue(0)
	b.popVol.OnChangeEnded(0)
	shows("popup, at 0", b.popMute, true)
	shows("speaker, at 0", b.speaker, true)
	if c.muted || !b.popMute.lit {
		t.Fatal("at 0, the button is lit")
	}
	test.Tap(b.popMute)
	if c.muted || c.vol != 0.3 || b.popVol.Value != 0.3 || b.popMute.lit {
		t.Fatalf("popup, from 0: muted %v, volume %v", c.muted, c.vol)
	}

	// Opening it again and again doesn't make more glass.
	panels := len(glassFills) + len(glassBlurs)
	for range 5 {
		b.pop.Hide()
		test.Tap(b.speaker)
	}
	if n := len(glassFills) + len(glassBlurs); n != panels || !b.pop.Visible() {
		t.Fatalf("glass panels went from %d to %d", panels, n)
	}
	b.pop.Hide()
}

// With no volume to go back to (it was 0 when the app started), unmuting
// from 0 takes the default.
func TestMusicUnmuteFromZeroWithNothingToGoBackTo(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	if err := u.svc.SavePref(musicPrefKey, musicPrefs{Volume: 0}); err != nil {
		t.Fatal(err)
	}
	c := newMusicCtl(u)
	if !c.silent() || c.muted {
		t.Fatal("at 0, silent but not muted")
	}
	c.toggleMute()
	if c.muted || c.vol != musicDefaultVol {
		t.Fatalf("muted %v, volume %v", c.muted, c.vol)
	}
	var p musicPrefs
	u.svc.LoadPref(musicPrefKey, &p)
	if p.Volume != musicDefaultVol || p.Muted {
		t.Fatalf("saved %+v", p)
	}
}

// The bar fits the narrowest Home window: it gives up the slider, then
// shuffle and repeat, and its parts never overlap.
func TestMusicBarOnANarrowWindow(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	b := u.dash.music
	narrowest := u.w.Content().MinSize().Width
	if narrowest > 1200 {
		t.Fatalf("Home needs %v px of width", narrowest)
	}
	for _, w := range []float32{1280, 1100, narrowest} {
		u.w.Resize(fyne.NewSize(w, 760))
		size := b.box.Size()
		var parts []fyne.CanvasObject
		for _, o := range b.box.Objects {
			if o.Visible() && o != b.coverBg && o != b.note && o != b.cover {
				parts = append(parts, o)
			}
		}
		for i, a := range parts {
			if a.Position().X < 0 || a.Position().X+a.Size().Width > size.Width+0.5 {
				t.Errorf("width %v: a part sticks out of the bar (%v + %v of %v)", w, a.Position().X, a.Size().Width, size.Width)
			}
			for _, o := range parts[i+1:] {
				ap, as, op, os := a.Position(), a.Size(), o.Position(), o.Size()
				if ap.X < op.X+os.Width-0.5 && op.X < ap.X+as.Width-0.5 && ap.Y < op.Y+os.Height-0.5 && op.Y < ap.Y+as.Height-0.5 {
					t.Errorf("width %v: parts overlap at %v and %v", w, ap, op)
				}
			}
		}
	}
	// The narrowest Home (a 900 px window) keeps play and the song list;
	// previous and next come back with a little more room.
	for _, o := range []*musicButton{b.play, b.list} {
		if !o.Visible() {
			t.Fatal("the narrowest Home keeps play and the song list")
		}
	}
	u.w.Resize(fyne.NewSize(narrowest+2*(musicBtnD+musicGap)+20, 760))
	if !b.prev.Visible() || !b.next.Visible() {
		t.Fatal("previous and next come back with room for them")
	}
	// The default window has room for everything; a little narrower it
	// keeps the name, shuffle and repeat, and the speaker opens a volume
	// slider.
	u.w.Resize(fyne.NewSize(1100, 760))
	if !b.title.Visible() || !b.shuffle.Visible() || !b.repeat.Visible() || !b.vol.Visible() {
		t.Fatal("at 1100 px: everything")
	}
	u.w.Resize(fyne.NewSize(1040, 760))
	if !b.title.Visible() || !b.shuffle.Visible() || !b.repeat.Visible() || b.vol.Visible() {
		t.Fatal("at 1040 px: name, shuffle and repeat, no slider")
	}
	u.w.Resize(fyne.NewSize(1280, 760))
	if !b.vol.Visible() || !b.shuffle.Visible() {
		t.Fatal("wide: everything shows")
	}
}

func TestMusicList(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	c := u.music
	u.showMusicList()
	if c.listChanged == nil {
		t.Fatal("the list follows changes while open")
	}
	second := c.tracks()[1]
	c.pick(second.ID)
	if c.cur != second.ID || !c.playing {
		t.Fatal("picking a song plays it")
	}
	c.remove(second.ID)
	if len(c.tracks()) != 1 || c.cur == second.ID {
		t.Fatalf("removed: %d songs, current %d", len(c.tracks()), c.cur)
	}
	if _, err := os.Stat(u.svc.MusicPath(second)); !os.IsNotExist(err) {
		t.Fatal("its copy is deleted")
	}
	if !strings.Contains(u.dash.music.titleText, "Lazy Sunday") {
		t.Fatalf("the remaining song is current: %q", u.dash.music.titleText)
	}
}

// The tray menu plays and pauses the music, naming the song.
func TestMusicInTheTrayMenu(t *testing.T) {
	u, _ := musicUI(t)
	u.buildTrayMenu()
	if !u.trayMusic.Disabled || !u.trayNext.Disabled {
		t.Fatal("no music: the items are off")
	}
	addSongs(t, u)
	if u.trayMusic.Disabled || u.trayMusic.Label != "Play “Lazy Sunday”" {
		t.Fatalf("tray %q", u.trayMusic.Label)
	}
	u.trayMusic.Action()
	if !u.music.playing || u.trayMusic.Label != "Pause “Lazy Sunday”" {
		t.Fatalf("playing %v, tray %q", u.music.playing, u.trayMusic.Label)
	}
	u.trayNext.Action()
	if u.trayMusic.Label != "Pause “rain”" {
		t.Fatalf("tray %q", u.trayMusic.Label)
	}
	u.trayMusic.Action()
	if u.music.playing {
		t.Fatal("paused from the tray")
	}
}

// openSongFiles lists the files in dir this process has open (Linux only;
// elsewhere nil).
func openSongFiles(dir string) []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	fds, _ := os.ReadDir("/proc/self/fd")
	var out []string
	for _, fd := range fds {
		if target, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name())); err == nil && strings.HasPrefix(target, dir+string(filepath.Separator)) {
			out = append(out, target)
		}
	}
	return out
}

// fakeMusic records what the controller asks of the player, so tests can
// hold a song "opening" as long as they like.
type fakeMusic struct {
	playing bool
	loads   []bool // the play flag of each PlayMusic
	id      uint64
	pos     int64
	stops   int
}

func (f *fakeMusic) PlayMusic(s sound.Stream, gain float64, at int64, play bool) (uint64, error) {
	s.Close()
	f.id++
	f.loads = append(f.loads, play)
	f.playing, f.pos = play, at
	return f.id, nil
}
func (f *fakeMusic) SetMusicPlaying(on bool) error { f.playing = on; return nil }
func (f *fakeMusic) StopMusic()                    { f.playing = false; f.stops++ }
func (f *fakeMusic) SetMusicVolume(float64)        {}
func (f *fakeMusic) SeekMusic(fr int64)            { f.pos = fr }
func (f *fakeMusic) MusicPosition() (uint64, int64, int64) {
	return f.id, f.pos, 10 * sound.SampleRate
}
func (f *fakeMusic) MusicEnded() <-chan uint64 { return nil }

// slowOpenUI is a music UI whose songs open only when the test says so.
func slowOpenUI(t *testing.T) (*UI, *fakeMusic, func()) {
	t.Helper()
	u, _ := musicUI(t)
	addSongs(t, u)
	var pending []func()
	u.background = func(f func()) { pending = append(pending, f) }
	fm := &fakeMusic{}
	u.music.setPlayer(fm)
	u.music.stopListening()
	open := func() {
		for len(pending) > 0 {
			f := pending[0]
			pending = pending[1:]
			f()
		}
	}
	return u, fm, open
}

// Pressing Pause before the song has opened keeps it paused.
func TestMusicPauseWhileASongOpens(t *testing.T) {
	u, fm, open := slowOpenUI(t)
	u.music.play()
	u.music.pause()
	open()
	if u.music.playing || fm.playing || len(fm.loads) != 1 || fm.loads[0] {
		t.Fatalf("UI playing %v, player playing %v, loads %v", u.music.playing, fm.playing, fm.loads)
	}
	u.music.play() // and it plays from there when asked
	if !fm.playing {
		t.Fatal("play after")
	}
}

// The song before ending while the next one opens doesn't move the queue
// on again, and the position and what is saved are the new song's.
func TestMusicTheSongBeforeDoesntCountWhileTheNextOpens(t *testing.T) {
	u, fm, open := slowOpenUI(t)
	c := u.music
	c.play()
	open()
	first, old := c.cur, c.loaded
	fm.pos = 7 * sound.SampleRate // 7 s into the first song
	c.next()
	second := c.cur
	if pos, _ := c.position(); pos != 0 {
		t.Fatalf("the opening song is at %v", pos)
	}
	var saved musicPrefs
	u.svc.LoadPref(musicPrefKey, &saved)
	if saved.Track != second || saved.PosMs != 0 {
		t.Fatalf("saved %+v", saved)
	}
	c.ended(old) // the first song reaches its end meanwhile
	if c.cur != second || !c.playing {
		t.Fatalf("current %d (first %d, second %d), playing %v", c.cur, first, second, c.playing)
	}
	// Previous, pressed while it opens, goes back a song (it doesn't
	// restart the song before).
	c.prev()
	if c.cur != first {
		t.Fatal("previous while opening")
	}
	open()
	if c.loadedTrack != first || !fm.playing {
		t.Fatal("the song picked last is the one that plays")
	}
}

// Removing every song, then adding songs again, leaves a working player.
func TestMusicAfterRemovingTheLastSong(t *testing.T) {
	u, _ := musicUI(t)
	c, b := u.music, u.dash.music
	if res := u.svc.ImportMusic([]string{testSong(t, "with-cover.mp3", "a.mp3")}, nil); len(res.Added) != 1 {
		t.Fatal(res)
	}
	c.play()
	c.remove(c.cur)
	if !c.empty() || b.titleText != "No music yet" {
		t.Fatalf("empty %v, title %q", c.empty(), b.titleText)
	}
	addSongs(t, u)
	if tr, ok := c.track(); !ok || b.titleText != tr.Title || b.titleText == "" {
		t.Fatalf("after adding songs: current %d, title %q", c.cur, b.titleText)
	}
	c.play()
	if !c.playing || c.loaded == 0 {
		t.Fatal("Play plays")
	}
}

// The volume is saved once the slider is let go, not at every step.
func TestMusicVolumeSavedWhenLetGo(t *testing.T) {
	u, _ := musicUI(t)
	b := u.dash.music
	saved := func() float64 {
		var p musicPrefs
		u.svc.LoadPref(musicPrefKey, &p)
		return p.Volume
	}
	before := saved()
	w := b.vol.Size().Width
	for x := float32(0.1); x <= 0.5; x += 0.1 { // dragging along the slider
		b.vol.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(w*x, 5)}})
	}
	if saved() != before || u.music.vol == before {
		t.Fatalf("while dragging: volume %v, saved %v (was %v)", u.music.vol, saved(), before)
	}
	b.vol.DragEnd()
	if math.Abs(saved()-u.music.vol) > 1e-9 {
		t.Fatalf("saved %v, volume %v", saved(), u.music.vol)
	}
}

// An import that adds nothing takes its "Adding…" notice away and says
// what went wrong.
func TestMusicImportWithOnlyProblems(t *testing.T) {
	u, _ := musicUI(t)
	junk := filepath.Join(t.TempDir(), "notes.mp3")
	os.WriteFile(junk, []byte("not music"), 0o644)
	u.importMusic([]string{junk}, 0)
	if u.toast.noteBar.Visible() {
		t.Fatalf("notice %q left showing", u.toast.noteMsg.Text)
	}
	if u.w.Canvas().Overlays().Top() == nil {
		t.Fatal("a dialog lists the problem")
	}
}

// Songs are put in another order by dragging them in the song list, and
// the player follows that order; clicking a song plays it.
func TestMusicListReorderByDragging(t *testing.T) {
	u, _ := musicUI(t)
	dir := t.TempDir()
	for i, name := range []string{"one", "two", "three"} {
		writeTestTone(t, filepath.Join(dir, name+".wav"), 300+float64(i)*60)
	}
	if res := u.svc.ImportMusic([]string{dir}, nil); len(res.Added) != 3 {
		t.Fatal(res)
	}
	c := u.music
	u.showMusicList()
	l := u.songList
	titles := func() string {
		var out []string
		for _, tr := range c.tracks() {
			out = append(out, tr.Title)
		}
		return strings.Join(out, ",")
	}
	if titles() != "one,three,two" && titles() != "one,two,three" {
		t.Fatalf("start %s", titles())
	}
	start := titles()
	if n := len(findAll[*rowGrip](l.sort.rows.Objects[0])); n != 0 {
		t.Fatal("song rows have no grip dots: the whole row is dragged")
	}
	surface := func(i int) *sortSurface { return findAll[*sortSurface](l.sort.rows.Objects[i])[0] }
	first := surface(0)
	rowH := l.sort.rows.Objects[0].Size().Height
	first.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, rowH/2)}})
	first.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, 2*(rowH+8))})
	first.DragEnd()
	parts := strings.Split(start, ",")
	want := parts[1] + "," + parts[2] + "," + parts[0]
	if titles() != want {
		t.Fatalf("after dragging the first song to the end: %s, want %s", titles(), want)
	}
	if got := findAll[*widget.Label](l.sort.rows.Objects[2])[0].Text; got != parts[0] {
		t.Fatalf("the list shows %q last", got)
	}
	// The player plays in the new order.
	c.q.Select(0)
	c.cur = c.q.Start()
	if tr, _ := c.track(); tr.Title != parts[1] {
		t.Fatalf("first in the queue: %q", tr.Title)
	}
	// Clicking a song plays it.
	surface(1).Tapped(&fyne.PointEvent{})
	if tr, _ := c.track(); tr.Title != parts[2] || !c.playing {
		t.Fatalf("clicked: %q, playing %v", tr.Title, c.playing)
	}
}

// writeTestTone writes a 1 s WAV of a sine at freq.
func writeTestTone(t *testing.T, path string, freq float64) {
	t.Helper()
	const rate = 44100
	n := rate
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
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(int16(12000*math.Sin(2*math.Pi*freq*float64(i)/rate))))
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// setMusicTimer saves the "Play music with the timer" setting.
func setMusicTimer(t *testing.T, u *UI, on bool, when string) {
	t.Helper()
	st := u.svc.Settings()
	st.MusicWithTimer, st.MusicWhen = on, when
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

// The timer plays and pauses the music as the setting says: only while
// focusing, while focusing and on breaks, or (started by the timer) all
// the time. Off, it leaves the music alone.
func TestMusicFollowsTheTimer(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	c := u.music
	t.Cleanup(func() { u.svc.FocusStop("", "") })

	u.svc.FocusStart(0)
	if c.playing {
		t.Fatal("off: the timer leaves the music alone")
	}
	u.svc.FocusStop("", "")

	setMusicTimer(t, u, true, model.MusicWhenFocus)
	if c.playing {
		t.Fatal("turning it on with the timer stopped plays nothing")
	}
	u.svc.FocusStart(0)
	if !c.playing || c.loaded == 0 {
		t.Fatal("focus only: a focus session starts the music")
	}
	u.svc.FocusPause()
	if c.playing {
		t.Fatal("pausing the timer pauses the music")
	}
	u.svc.FocusResume()
	if !c.playing {
		t.Fatal("…and resuming plays it again")
	}
	u.svc.FocusSkip("") // on to the break
	if c.playing {
		t.Fatal("focus only: a break pauses the music")
	}
	u.svc.FocusSkip("") // the break ends (the next session doesn't start by itself)
	if c.playing {
		t.Fatal("not between sessions")
	}
	u.svc.FocusStart(0)
	if !c.playing {
		t.Fatal("the next focus session plays it again")
	}
	u.svc.FocusStop("", "")
	if c.playing {
		t.Fatal("stopping the timer pauses the music")
	}

	setMusicTimer(t, u, true, model.MusicWhenFocusBreaks)
	u.svc.FocusStart(0)
	u.svc.FocusSkip("")
	if !c.playing {
		t.Fatal("focus and breaks: the music plays on through the break")
	}
	u.svc.FocusStop("", "")
	if c.playing {
		t.Fatal("…and stops with the timer")
	}

	setMusicTimer(t, u, true, model.MusicWhenAlways)
	u.svc.FocusStart(0)
	u.svc.FocusSkip("")
	u.svc.FocusStop("", "")
	if !c.playing {
		t.Fatal("all the time: the timer starts the music and it plays on")
	}
	c.pause()
}

// In between the timer's changes, Play and Pause are yours; the timer acts
// again at its next change.
func TestMusicWithTheTimerYouCanStillPause(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	c := u.music
	t.Cleanup(func() { u.svc.FocusStop("", "") })
	setMusicTimer(t, u, true, model.MusicWhenFocus)
	u.svc.FocusStart(0)
	c.pause()                                    // you pause it during focus
	u.serviceEvent(app.Event{Kind: app.EvFocus}) // the timer ticks on
	if c.playing {
		t.Fatal("the timer doesn't undo your pause")
	}
	u.svc.FocusSkip("")
	c.play() // you play it on the break
	u.serviceEvent(app.Event{Kind: app.EvFocus})
	if !c.playing {
		t.Fatal("…nor your play")
	}
	u.svc.FocusSkip("") // the break ends: no music was wanted then either, so yours plays on
	if !c.playing {
		t.Fatal("the end of the break leaves your music alone")
	}
	u.svc.FocusStart(0) // focus again: it plays
	if !c.playing {
		t.Fatal("playing")
	}
	u.svc.FocusSkip("") // the next break pauses it
	if c.playing {
		t.Fatal("the next change acts again")
	}
}

// Turning the setting on while a session runs starts the music; a session
// already running when the app starts doesn't (music never starts by
// itself on launch).
func TestMusicTimerSettingAppliesAtOnce(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	t.Cleanup(func() { u.svc.FocusStop("", "") })
	u.svc.FocusStart(0)
	setMusicTimer(t, u, true, model.MusicWhenFocus)
	if !u.music.playing {
		t.Fatal("turned on during focus: the music starts")
	}
	c2 := newMusicCtl(u) // as when the app starts with the session running
	if c2.playing {
		t.Fatal("a new player doesn't start by itself")
	}
}

// The Settings page saves "Play music with the timer" and when; the choice
// is greyed out while the box is unticked.
func TestMusicTimerInSettings(t *testing.T) {
	u, _ := musicUI(t)
	u.showPage(pageSettings)
	p := u.settings
	if p.musicTimer.Checked || !p.musicWhen.Disabled() || p.musicWhen.Selected != "Only while focusing" {
		t.Fatalf("defaults: on %v, disabled %v, %q", p.musicTimer.Checked, p.musicWhen.Disabled(), p.musicWhen.Selected)
	}
	p.musicTimer.SetChecked(true)
	if p.musicWhen.Disabled() || !p.unsaved() {
		t.Fatal("ticking it enables the choice and is a change to save")
	}
	p.musicWhen.SetSelected("While focusing and on breaks")
	p.save()
	if st := u.svc.Settings(); !st.MusicWithTimer || st.MusicWhen != model.MusicWhenFocusBreaks || p.unsaved() {
		t.Fatalf("saved %v %q", st.MusicWithTimer, st.MusicWhen)
	}
	p.reload()
	if !p.musicTimer.Checked || p.musicWhen.Selected != "While focusing and on breaks" {
		t.Fatal("shown again from the saved settings")
	}
}
