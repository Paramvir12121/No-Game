package ui

import (
	"fmt"
	"time"

	"fyne.io/fyne/v2"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/music"
	"nogame/internal/sound"
)

// musicPlayer plays music (sound.Player; tests use one with a silent
// device).
type musicPlayer interface {
	PlayMusic(s sound.Stream, gain float64, at int64, play bool) (uint64, error)
	SetMusicPlaying(on bool) error
	StopMusic()
	SetMusicVolume(v float64)
	SeekMusic(frame int64)
	MusicPosition() (id uint64, pos, length int64)
	MusicEnded() <-chan uint64
}

// musicPrefs is what the player remembers between runs. It never starts
// playing by itself: the song and where it was are kept, paused.
type musicPrefs struct {
	Track   int64   `json:"track"`
	PosMs   int64   `json:"pos_ms"`
	Shuffle bool    `json:"shuffle"`
	Repeat  int     `json:"repeat"`
	Source  int64   `json:"source,omitempty"`   // what it plays from (musicCtl.src)
	FavOnly bool    `json:"fav_only,omitempty"` // before playlists: Favourites as the source
	Volume  float64 `json:"volume"`
	Muted   bool    `json:"muted"`
}

// The sources the player plays from that aren't playlists (whose ids are
// above 0).
const (
	srcAll        int64 = 0  // every song
	srcFavourites int64 = -1 // the starred songs
)

const (
	musicPrefKey     = "music.state"
	musicDefaultVol  = 0.6
	musicRestartWait = 3 * time.Second // Previous after this restarts the song instead
	musicSaveEvery   = 30 * time.Second
)

// musicCtl is the music player: what is current, playing or paused, and
// the volume. The bar on Home and the tray menu show it and call it. It
// lives on the UI thread.
type musicCtl struct {
	u     *UI
	pl    musicPlayer
	q     *music.Queue
	lib   map[int64]model.MusicTrack
	ids   []int64 // library order
	lists []model.MusicPlaylist
	src   int64 // what it plays from: srcAll, srcFavourites or a playlist's id

	cur         int64  // the current song (0 for none)
	loaded      uint64 // the player's id for cur once it is loaded, else 0
	loadedTrack int64
	pending     int64 // where cur starts when it is loaded, in frames
	playing     bool
	vol         float64
	muted       bool
	heard       float64 // the last volume let go of that could be heard, or 0
	seq         int     // bumped by every load; a load that finishes late is dropped

	listeners   []func()      // redraw what shows the player
	listChanged func()        // the song list, while it is open
	stopTick    func()        // stops the ticker while playing
	stopEnds    chan struct{} // stops listening to the current player

	// every runs f on the UI thread every d until stopped (tests replace
	// it).
	every func(d time.Duration, f func()) (stop func())

	// With "Play music with the timer" on, the timer plays and pauses the
	// music when what it wants changes (timerWant); in between, Play and
	// Pause are yours.
	timerWant    bool
	timerSetting string // the setting last applied, to act when it changes
}

func newMusicCtl(u *UI) *musicCtl {
	c := &musicCtl{u: u, q: music.NewQueue(), vol: musicDefaultVol, every: everyOnUI}
	var p musicPrefs
	p.Volume = musicDefaultVol
	u.svc.LoadPref(musicPrefKey, &p)
	c.vol, c.muted = min(max(p.Volume, 0), 1), p.Muted
	c.remember()
	c.q.SetShuffle(p.Shuffle)
	c.src = p.Source
	if p.FavOnly && p.Source == srcAll { // "Play favourites only" was on
		c.src = srcFavourites
	}
	c.q.Repeat = music.Repeat(min(max(p.Repeat, 0), 2))
	c.reload()
	// The timer acts from its next change: a session already running when
	// the app starts doesn't start the music by itself.
	st := u.svc.Settings()
	c.timerWant = musicWanted(st.MusicWhen, u.svc.Focus())
	c.timerSetting = fmt.Sprint(st.MusicWithTimer, st.MusicWhen)
	if _, ok := c.lib[p.Track]; ok {
		c.cur = p.Track
		c.q.Select(p.Track)
		c.pending = p.PosMs * sound.SampleRate / 1000
	}
	return c
}

// setPlayer plays through pl (the real player, or a test's).
func (c *musicCtl) setPlayer(pl musicPlayer) {
	c.stopListening()
	c.pl = pl
	c.loaded, c.loadedTrack = 0, 0
	c.applyVolume()
	stop := make(chan struct{})
	c.stopEnds = stop
	ends := pl.MusicEnded()
	go func() {
		for {
			select {
			case id := <-ends:
				fyne.Do(func() { c.ended(id) })
			case <-stop:
				return
			}
		}
	}()
}

// musicWanted reports whether the timer, in state fs, wants music, for the
// setting when (model.MusicWhen…). With "always" only its start counts:
// the music plays on when the timer stops.
func musicWanted(when string, fs focus.State) bool {
	if when == model.MusicWhenFocus {
		return fs.Running() && fs.Phase == model.PhaseFocus
	}
	return fs.Running()
}

// followTimer plays or pauses the music as the timer setting says, when
// what the timer wants changes: a session starting, a break, a pause, the
// timer stopping.
func (c *musicCtl) followTimer(fs focus.State) {
	st := c.u.svc.Settings()
	want := musicWanted(st.MusicWhen, fs)
	if want == c.timerWant {
		return
	}
	c.timerWant = want
	if st.MusicWithTimer {
		c.applyTimer(st.MusicWhen, want)
	}
}

// timerSettingChanged applies the timer setting at once when it is
// turned on or changed (its Settings were saved).
func (c *musicCtl) timerSettingChanged() {
	st := c.u.svc.Settings()
	key := fmt.Sprint(st.MusicWithTimer, st.MusicWhen)
	if key == c.timerSetting {
		return
	}
	c.timerSetting = key
	c.timerWant = musicWanted(st.MusicWhen, c.u.svc.Focus())
	if st.MusicWithTimer {
		c.applyTimer(st.MusicWhen, c.timerWant)
	}
}

func (c *musicCtl) applyTimer(when string, want bool) {
	switch {
	case want && !c.playing:
		c.play()
	case !want && c.playing && when != model.MusicWhenAlways:
		c.pause()
	}
}

// stopListening stops following the player's songs ending (tests call
// ended themselves).
func (c *musicCtl) stopListening() {
	if c.stopEnds != nil {
		close(c.stopEnds)
		c.stopEnds = nil
	}
}

// onChange registers a redraw for any change.
func (c *musicCtl) onChange(f func()) { c.listeners = append(c.listeners, f) }

func (c *musicCtl) changed() {
	for _, f := range c.listeners {
		f()
	}
	if c.listChanged != nil {
		c.listChanged()
	}
}

// reload reads the library and the playlists again (songs added, removed
// or starred, playlists changed).
func (c *musicCtl) reload() {
	tracks := c.u.svc.MusicTracks()
	c.lib = map[int64]model.MusicTrack{}
	c.ids = c.ids[:0]
	for _, t := range tracks {
		c.lib[t.ID] = t
		c.ids = append(c.ids, t.ID)
	}
	c.lists = c.u.svc.MusicPlaylists()
	if _, ok := c.playlist(c.src); c.src > 0 && !ok {
		c.src = srcAll // deleted
	}
	c.q.SetLibrary(c.songsOf(c.src))
	if _, ok := c.lib[c.cur]; !ok && c.loadedTrack != c.cur {
		// Removed, and not playing: the queue forgets it too, or it
		// would offer it again.
		c.cur, c.pending = 0, 0
		c.q.Select(0)
	}
	if c.cur == 0 {
		c.cur = c.q.Start() // show the first song, paused
	}
}

// tracks returns the library in its order.
func (c *musicCtl) tracks() []model.MusicTrack { return c.tracksOf(srcAll) }

// songsOf are the songs of source src, in its order: the library's, the
// starred ones, or a playlist's.
func (c *musicCtl) songsOf(src int64) []int64 {
	var out []int64
	switch src {
	case srcAll:
		out = append(out, c.ids...)
	case srcFavourites:
		for _, id := range c.ids {
			if c.lib[id].Favourite {
				out = append(out, id)
			}
		}
	default:
		p, _ := c.playlist(src)
		for _, id := range p.Tracks {
			if _, ok := c.lib[id]; ok {
				out = append(out, id)
			}
		}
	}
	return out
}

// tracksOf are the songs of source src.
func (c *musicCtl) tracksOf(src int64) []model.MusicTrack {
	ids := c.songsOf(src)
	out := make([]model.MusicTrack, 0, len(ids))
	for _, id := range ids {
		out = append(out, c.lib[id])
	}
	return out
}

// playlist is the playlist with id.
func (c *musicCtl) playlist(id int64) (model.MusicPlaylist, bool) {
	for _, p := range c.lists {
		if p.ID == id {
			return p, true
		}
	}
	return model.MusicPlaylist{}, false
}

// setSource plays from src from the next song on; the song playing plays
// on. A playlist played counts as used: it comes first among the recent.
func (c *musicCtl) setSource(src int64) {
	if src > 0 {
		c.u.svc.PlayedMusicPlaylist(src)
	}
	if src == c.src {
		return
	}
	c.src = src
	c.q.SetLibrary(c.songsOf(src))
	c.save()
	c.changed()
}

// playSource plays src from its start (a random song with shuffle on);
// nothing happens when it has no songs.
func (c *musicCtl) playSource(src int64) {
	c.setSource(src)
	c.q.Select(0)
	if id := c.q.Start(); id != 0 {
		c.pick(id)
	}
}

// pickFrom plays song id, picked from source src's list: src goes on after
// it.
func (c *musicCtl) pickFrom(src, id int64) {
	c.setSource(src)
	c.pick(id)
}

// track is the current song.
func (c *musicCtl) track() (model.MusicTrack, bool) {
	t, ok := c.lib[c.cur]
	return t, ok && c.cur != 0
}

func (c *musicCtl) empty() bool { return len(c.ids) == 0 }

func (c *musicCtl) toggle() {
	if c.playing {
		c.pause()
	} else {
		c.play()
	}
}

func (c *musicCtl) play() {
	if c.empty() || c.pl == nil {
		return
	}
	if c.cur == 0 {
		c.cur = c.q.Start()
	}
	if c.cur == 0 {
		return // what it plays from has no songs
	}
	c.playing = true
	if c.loaded == 0 || c.loadedTrack != c.cur {
		c.load(c.cur, c.pending)
	} else if err := c.pl.SetMusicPlaying(true); err != nil {
		c.failed(noAudio(err))
		return
	}
	c.startTicker()
	c.changed()
}

func (c *musicCtl) pause() {
	c.playing = false
	if c.pl != nil {
		// Also the song before, if the next one is still opening (and the
		// opening one starts paused: load reads playing when it is ready).
		c.pl.SetMusicPlaying(false)
	}
	c.stopTicker()
	c.save()
	c.changed()
}

func (c *musicCtl) next() { c.switchTo(c.q.Next(false)) }

// prev restarts the song once it has played a few seconds, as players do,
// and otherwise goes to the song before.
func (c *musicCtl) prev() {
	if pos, _ := c.position(); pos > musicRestartWait {
		c.seek(0)
		return
	}
	c.switchTo(c.q.Prev())
}

// pick plays a song chosen from the list.
func (c *musicCtl) pick(id int64) {
	c.q.Select(id)
	c.playing = true
	c.switchTo(id)
	c.startTicker()
}

// switchTo makes id current, from its start, playing if music was playing.
func (c *musicCtl) switchTo(id int64) {
	c.cur, c.pending = id, 0
	switch {
	case id == 0:
		c.stop()
	case c.playing:
		c.load(id, 0)
	default:
		c.unload()
	}
	c.save()
	c.changed()
}

// unload drops the song loaded, or being opened.
func (c *musicCtl) unload() {
	c.seq++
	if c.pl != nil {
		c.pl.StopMusic() // a song still open from before too
	}
	c.loaded, c.loadedTrack = 0, 0
}

// stop ends playing; the queue starts over from the top.
func (c *musicCtl) stop() {
	c.playing = false
	c.seq++ // a load in progress is dropped
	if c.pl != nil {
		c.pl.StopMusic()
	}
	c.loaded, c.loadedTrack, c.pending = 0, 0, 0
	c.q.Select(0) // from the top
	c.cur = c.q.Start()
	c.stopTicker()
}

// ended moves on when a song plays to its end.
func (c *musicCtl) ended(id uint64) {
	if id != c.loaded || !c.playing {
		return
	}
	next := c.q.Next(true)
	if next == 0 { // the end of the list, repeat off
		c.stop()
		c.save()
		c.changed()
		return
	}
	c.cur, c.pending = next, 0
	c.load(next, 0)
	c.changed()
}

// load opens a song off the UI thread (an MP3 is read through once to
// find its frames) and hands it to the player, from at.
//
// Until it is open, no song counts as loaded: the song before plays on
// (and fades out when this one starts), but its end, its position and a
// save are not taken for this one's, and Pause pauses it. When the song is
// ready it starts from where it is meant to by then (a seek meanwhile),
// playing or paused as the player is by then.
func (c *musicCtl) load(id int64, at int64) {
	t, ok := c.lib[id]
	if !ok {
		c.stop()
		return
	}
	c.seq++
	seq := c.seq
	c.loaded, c.loadedTrack, c.pending = 0, 0, at
	path := c.u.svc.MusicPath(t)
	c.u.background(func() {
		s, err := sound.OpenFile(path)
		fyne.Do(func() {
			if seq != c.seq {
				if s != nil {
					s.Close()
				}
				return
			}
			if err != nil {
				c.failed(fmt.Errorf("can't play “%s”: %w", t.Title, err))
				return
			}
			sid, err := c.pl.PlayMusic(s, t.Gain, c.pending, c.playing)
			c.loaded, c.loadedTrack = sid, id
			if err != nil {
				c.failed(noAudio(err))
				return
			}
			c.changed()
		})
	})
}

// noAudio explains an audio device that can't be opened or stopped
// working, keeping the system's own message for whoever needs it.
func noAudio(err error) error {
	return fmt.Errorf("Music can't play: no working sound output was found. Check that speakers or headphones "+
		"are connected and turned on, then press Play again.\n\n(%v)", err)
}

// failed stops playing and says why (a missing file, no audio device).
func (c *musicCtl) failed(err error) {
	c.playing = false
	if c.pl != nil {
		c.pl.StopMusic()
	}
	c.loaded, c.loadedTrack = 0, 0
	c.stopTicker()
	c.changed()
	showErrAt(c.u.w, "Play the song", err)
}

// position is how far the current song has played, and its length.
func (c *musicCtl) position() (pos, length time.Duration) {
	t, ok := c.track()
	if !ok {
		return 0, 0
	}
	frames := c.pending
	length = t.Duration
	if c.loaded != 0 && c.pl != nil {
		if id, p, l := c.pl.MusicPosition(); id == c.loaded {
			frames = p
			if l > 0 {
				length = time.Duration(l) * time.Second / sound.SampleRate
			}
		}
	}
	return min(time.Duration(frames)*time.Second/sound.SampleRate, length), length
}

// seek moves the current song to a share (0–1) of its length.
func (c *musicCtl) seek(share float64) {
	_, length := c.position()
	frame := int64(min(max(share, 0), 1) * length.Seconds() * sound.SampleRate)
	if c.loaded != 0 {
		c.pl.SeekMusic(frame)
	} else {
		c.pending = frame
	}
	c.changed()
}

// setVolume changes the volume as a slider moves; saveVolume remembers it
// once it is let go (not at every step of a drag).
func (c *musicCtl) setVolume(v float64) {
	c.vol, c.muted = min(max(v, 0), 1), false
	c.applyVolume()
	c.changed()
}

func (c *musicCtl) saveVolume() {
	c.remember()
	c.save()
}

// musicHeardVol is the least volume unmuting goes back to; below it the
// default is taken instead (as a sound turned all the way down).
const musicHeardVol = 0.05

// remember keeps the volume to go back to when the music is unmuted from 0.
func (c *musicCtl) remember() {
	if c.vol >= musicHeardVol {
		c.heard = c.vol
	}
}

// silent reports whether the music is muted, or turned down to 0: the
// speaker shows either as muted.
func (c *musicCtl) silent() bool { return c.muted || c.vol == 0 }

// toggleMute mutes, or unmutes. Music turned down to 0 counts as muted,
// and unmuting it goes back to the last volume heard (or the default).
func (c *musicCtl) toggleMute() {
	if c.silent() {
		c.muted = false
		if c.vol == 0 {
			c.vol = musicDefaultVol
			if c.heard > 0 {
				c.vol = c.heard
			}
		}
	} else {
		c.muted = true
	}
	c.applyVolume()
	c.save()
	c.changed()
}

func (c *musicCtl) applyVolume() {
	if c.pl == nil {
		return
	}
	v := c.vol
	if c.muted {
		v = 0
	}
	c.pl.SetMusicVolume(v)
}

func (c *musicCtl) setShuffle(on bool) {
	c.q.SetShuffle(on)
	c.save()
	c.changed()
}

func (c *musicCtl) cycleRepeat() {
	c.q.Repeat = c.q.Repeat.Next()
	c.save()
	c.changed()
}

// toggleFavourite stars or unstars a song (the library event redraws).
func (c *musicCtl) toggleFavourite(id int64) {
	t, ok := c.lib[id]
	if !ok {
		return
	}
	showErr(c.u.w, c.u.svc.SetMusicFavourite(id, !t.Favourite))
}

// remove takes a song out of the library. The current song stops first
// (its file is deleted).
func (c *musicCtl) remove(id int64) {
	if id == c.cur {
		next := c.q.Next(false)
		if next == id {
			next = 0
		}
		c.switchTo(next)
	}
	c.u.background(func() {
		err := c.u.svc.RemoveMusicTrack(id)
		fyne.Do(func() { showErrAt(c.u.w, "Remove the song", err) })
	})
}

// libraryChanged follows the library (an EvMusic event).
func (c *musicCtl) libraryChanged() {
	was := c.cur
	c.reload()
	if c.cur != was && c.loadedTrack != c.cur {
		c.unload()
	}
	c.changed()
	if c.u.dash != nil {
		c.u.dash.showMusicBar() // shown once there is music, hidden with none
	}
}

// save remembers the player's state.
func (c *musicCtl) save() {
	pos, _ := c.position()
	p := musicPrefs{Track: c.cur, PosMs: pos.Milliseconds(), Shuffle: c.q.Shuffle(), Repeat: int(c.q.Repeat),
		Source: c.src, Volume: c.vol, Muted: c.muted}
	if err := c.u.svc.SavePref(musicPrefKey, p); err != nil {
		fyne.LogError("saving the music player's state", err)
	}
}

// startTicker saves where the song is now and then while it plays, so a
// crash doesn't lose it.
func (c *musicCtl) startTicker() {
	if c.stopTick != nil {
		return
	}
	c.stopTick = c.every(musicSaveEvery, c.save)
}

func (c *musicCtl) stopTicker() {
	if c.stopTick != nil {
		c.stopTick()
		c.stopTick = nil
	}
}

// everyOnUI runs f on the UI thread every d until stopped. A tick already
// on its way when it is stopped does nothing.
func everyOnUI(d time.Duration, f func()) (stop func()) {
	done := make(chan struct{})
	stopped := false // read and written on the UI thread only
	go func() {
		t := time.NewTicker(d)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				fyne.Do(func() {
					if !stopped {
						f()
					}
				})
			case <-done:
				return
			}
		}
	}()
	return func() {
		stopped = true
		close(done)
	}
}
