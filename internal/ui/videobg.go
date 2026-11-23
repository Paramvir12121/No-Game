package ui

import (
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/video"
)

// A background video plays behind the panels, picture only. videoPlayer
// shows its frames on the backdrop's image; videoCtl decides when it plays
// (the button in the dock, the timer, and when playing would only waste
// power: the window hidden, another app full screen, on battery, or
// Windows' animation effects off).

// videoQuality is what a background video may take at each quality
// (Settings > Appearance > Video): the frames' size and how often one is
// shown. A background needn't be sharper or smoother, and each frame
// redraws the window.
var videoQuality = map[string]struct{ w, h, fps int }{
	model.VideoQualitySaver:    {960, 540, 24},
	model.VideoQualityBalanced: {app.VideoFrameW, app.VideoFrameH, 30},
	model.VideoQualityHigh:     {1920, 1080, 60},
}

// videoPlay is how a video plays: how it is opened, and the frame rate.
type videoPlay struct {
	open video.Options
	fps  int
}

// frameGap is the least time between frames shown. The cap leaves an
// eighth of a frame to spare: a video at the cap's rate whose frames
// come a little early isn't halved.
func (v videoPlay) frameGap() time.Duration { return time.Second / time.Duration(v.fps) * 7 / 8 }

// playFor is how a video plays with st: its quality, and the graphics card.
func playFor(st model.Settings) videoPlay {
	q, ok := videoQuality[st.VideoQuality]
	if !ok {
		q = videoQuality[model.VideoQualityBalanced]
	}
	v := videoPlay{open: video.Options{MaxW: q.w, MaxH: q.h, Hardware: st.VideoHardware}, fps: q.fps}
	v.open.MinGap = v.frameGap() // frames over the rate aren't even converted
	return v
}

// videoPlayer plays a video on img, looping, from a goroutine that decodes
// a frame ahead and shows each at its time. Paused, the frame shown stays.
type videoPlayer struct {
	img   *canvas.Image
	open  func(path string, o video.Options) (video.Decoder, error)
	plays func() videoPlay // how to play now (the settings)
	show  func(func())     // runs on the UI thread (fyne.Do)

	mu      sync.Mutex
	path    string
	gen     int // counts loads: a frame queued before one isn't shown
	dec     video.Decoder
	opened  videoPlay // how dec was opened
	playing bool
	stop    chan struct{} // closed to stop the running goroutine
	done    chan struct{} // closed when it has stopped
	shown   int           // frames shown (tests)
}

func newVideoPlayer(img *canvas.Image) *videoPlayer {
	return &videoPlayer{img: img, show: fyne.Do, open: video.OpenWith,
		plays: func() videoPlay { return playFor(model.DefaultSettings()) }}
}

// load makes path the video to play (paused); "" unloads.
func (p *videoPlayer) load(path string) {
	p.pause()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dec != nil {
		p.dec.Close()
		p.dec = nil
	}
	p.path = path
	p.gen++
}

// play plays from where it was paused.
func (p *videoPlayer) play() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing || p.path == "" {
		return
	}
	if p.dec == nil {
		v := p.plays()
		d, err := p.open(p.path, v.open)
		if err != nil {
			slog.Warn("background video", "path", p.path, "err", err)
			p.path = "" // the still stays; no retrying every few seconds
			return
		}
		p.dec, p.opened = d, v
	}
	p.playing = true
	p.stop, p.done = make(chan struct{}), make(chan struct{})
	go p.run(p.dec, p.gen, p.opened.fps, p.stop, p.done)
}

// replay opens the video again, playing on if it was, when it would now
// be opened otherwise (the quality or the graphics card setting changed).
func (p *videoPlayer) replay() {
	p.mu.Lock()
	stale := p.dec != nil && p.plays() != p.opened
	p.mu.Unlock()
	if !stale {
		return
	}
	was := p.isPlaying()
	p.pause()
	p.mu.Lock()
	if p.dec != nil {
		p.dec.Close()
		p.dec = nil
	}
	p.mu.Unlock()
	if was {
		p.play()
	}
}

// pause stops at the frame shown, and waits for the goroutine to stop.
func (p *videoPlayer) pause() {
	p.mu.Lock()
	if !p.playing {
		p.mu.Unlock()
		return
	}
	p.playing = false
	close(p.stop)
	done := p.done
	p.mu.Unlock()
	<-done
}

func (p *videoPlayer) isPlaying() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing
}

// run decodes and shows frames until stop is closed. Times are kept from
// a start set by the first frame (playing on after a pause goes on from
// that frame) and moved by each loop, so a slow frame is caught up on (by
// dropping frames) rather than slowing the video down.
func (p *videoPlayer) run(dec video.Decoder, gen, fps int, stop, done chan struct{}) {
	defer close(done)
	// Three frames take turns: the one shown, the one queued to be shown,
	// and the one being decoded.
	var bufs [3]*image.RGBA
	turn := 0
	var start, shownAt time.Time // start: when the video's 0 is, on the clock
	var last, lastShown time.Duration = 0, -time.Hour
	gap := time.Second / time.Duration(fps)
	least := videoPlay{fps: fps}.frameGap()
	wake := time.NewTimer(time.Hour) // one timer for every frame's wait
	wake.Stop()
	defer wake.Stop()
	for {
		select {
		case <-stop:
			return
		default:
		}
		img, at, err := dec.Next(bufs[turn])
		if errors.Is(err, io.EOF) {
			if err := dec.Rewind(); err != nil {
				p.failed(dec, stop, fmt.Errorf("rewinding: %w", err))
				return
			}
			if !start.IsZero() {
				start = start.Add(last + gap) // the next round starts after the last frame
			}
			last, lastShown = 0, -time.Hour
			continue
		}
		if err != nil {
			p.failed(dec, stop, err)
			return
		}
		bufs[turn] = img
		last = at
		if at-lastShown < least {
			continue // over the frame rate cap
		}
		if start.IsZero() {
			start = time.Now().Add(-at)
		}
		due := start.Add(at)
		if wait := time.Until(due); wait > 0 {
			wake.Reset(wait)
			select {
			case <-stop:
				return
			case <-wake.C:
			}
		} else if -wait > time.Second {
			// Far behind (the computer slept, or can't keep up): go on
			// from here rather than race through the frames missed.
			start = time.Now().Add(-at)
		} else if -wait > 2*gap && time.Since(shownAt) < 4*gap {
			continue // late: drop it, the next one may be on time
		}
		lastShown, shownAt = at, time.Now()
		p.show(func() {
			p.mu.Lock()
			current := p.gen == gen
			p.mu.Unlock()
			if !current { // queued before the video changed or went
				return
			}
			p.img.File, p.img.Resource, p.img.Image = "", nil, img
			p.img.Refresh()
		})
		p.mu.Lock()
		p.shown++
		p.mu.Unlock()
		turn = (turn + 1) % len(bufs)
	}
}

// failed stops playing after an error decoding dec: the next play opens
// the video again.
func (p *videoPlayer) failed(dec video.Decoder, stop chan struct{}, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	slog.Warn("background video", "path", p.path, "err", err)
	if p.stop != stop { // already paused or unloaded
		return
	}
	p.playing = false
	if p.dec == dec {
		dec.Close()
		p.dec = nil
	}
}

// videoCtl decides when the background video plays.
type videoCtl struct {
	u   *UI
	btn *navButton // in the dock, shown only with a video background

	// manual is the user's own choice (the dock button), kept until the
	// timer's wish next changes; nil: none.
	manual    *bool
	timerWish bool
	knowWish  bool
}

func newVideoCtl(u *UI) *videoCtl {
	c := &videoCtl{u: u}
	c.btn = newNavButton(theme.MediaPauseIcon(), "", c.toggle)
	c.btn.d = 36
	c.btn.tip = "Play the background video"
	c.btn.Hide()
	return c
}

// timerWants is what the timer setting wants for fs.
func timerWants(st model.Settings, fs focus.State) bool {
	focusing := fs.Phase == model.PhaseFocus && fs.Running()
	onBreak := fs.Phase.IsBreak() && fs.Running()
	switch st.VideoWhen {
	case model.VideoWhenFocus:
		return focusing
	case model.VideoWhenFocusBreaks:
		return focusing || onBreak
	}
	return !focusing // VideoWhenNotFocus
}

// wanted reports whether the video should play now. Nothing plays it with
// the window hidden or another app full screen; on battery (if set so)
// and with Windows' animation effects off it waits for the button.
func (c *videoCtl) wanted() bool {
	svc := c.u.svc
	if c.u.bg.video == "" || !c.u.visible || svc.OtherFullScreen() {
		return false
	}
	if c.manual != nil {
		return *c.manual
	}
	st := svc.Settings()
	if svc.ReduceMotion() || (!st.VideoOnBattery && svc.OnBattery()) {
		return false
	}
	return !st.VideoWithTimer || timerWants(st, svc.Focus())
}

// followTimer drops the user's own choice once the timer's wish changes,
// as the music does.
func (c *videoCtl) followTimer(fs focus.State) {
	st := c.u.svc.Settings()
	wish := timerWants(st, fs)
	if !st.VideoWithTimer {
		c.knowWish = false
		return
	}
	if c.knowWish && wish != c.timerWish {
		c.manual = nil
	}
	c.timerWish, c.knowWish = wish, true
}

// toggle is the dock button: pause, or play again.
func (c *videoCtl) toggle() {
	on := !c.u.bg.player.isPlaying()
	c.manual = &on
	c.update()
}

// update plays or pauses the video as wanted, and shows the dock button
// when the background shows a video (not when its file has gone).
func (c *videoCtl) update() {
	isVideo := c.u.bg.video != ""
	if isVideo != c.btn.Visible() {
		if isVideo {
			c.btn.Show()
		} else {
			c.btn.Hide()
			c.manual = nil
		}
		if c.u.dash != nil {
			c.u.dash.root.Refresh()
		}
	}
	p := c.u.bg.player
	p.replay() // the quality changed
	if c.wanted() {
		p.play()
	} else {
		p.pause()
	}
	icon := theme.MediaPauseIcon()
	c.btn.tip = "Pause the background video" // its name, for screen readers
	if !p.isPlaying() {
		icon = theme.MediaPlayIcon()
		c.btn.tip = "Play the background video"
	}
	if c.btn.icon != icon {
		c.btn.icon = icon
		c.btn.Refresh()
	}
}

// chooseVideo picks a background video in a file dialog.
func (u *UI) chooseVideo() {
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			showErrAt(u.w, "Open the video", err)
			return
		}
		if r == nil { // cancelled
			return
		}
		path := localPath(r.URI())
		r.Close()
		u.chooseVideoFile(path)
	}, u.w)
	fd.SetFilter(storage.NewExtensionFileFilter(app.VideoExts))
	if home, err := os.UserHomeDir(); err == nil {
		for _, dir := range []string{filepath.Join(home, "Videos"), filepath.Join(home, "OneDrive", "Videos"), home} {
			if l, err := storage.ListerForURI(storage.NewFileURI(dir)); err == nil {
				fd.SetLocation(l)
				break
			}
		}
	}
	fd.Show()
	fd.Resize(fyne.NewSize(820, 560)) // only after Show (see chooseBackground)
}

// chooseVideoFile makes a video the background: copied into the data
// folder off the UI thread, after asking first for a big one.
func (u *UI) chooseVideoFile(path string) {
	add := func() {
		u.toast.noteUntilReplaced("Adding the video…")
		u.background(func() {
			err := u.svc.SetBackgroundVideo(path)
			fyne.Do(func() {
				if err != nil {
					u.toast.hideNote()
					showErrAt(u.w, "Set the background video", err)
					return
				}
				u.toast.note("Background video set")
			})
		})
	}
	if st, err := os.Stat(path); err == nil && st.Size() > app.VideoLargeBytes {
		showConfirm("A big video", fmt.Sprintf("%s is %d MB. No-Game keeps a copy of it in its data folder (and in backups). Use it anyway?",
			filepath.Base(path), st.Size()>>20), func(ok bool) {
			if ok {
				add()
			}
		}, u.w)
		return
	}
	add()
}
