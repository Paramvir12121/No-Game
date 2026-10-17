package sound

import (
	"io"
	"sync"
	"time"
)

// Player plays a Mixer on the audio device. The device is opened the first
// time a sound starts and paused while nothing plays, so an idle app uses
// no CPU for audio.
//
// Opening the device can take a moment, so it is opened in the background
// without holding the lock: Set, called on the UI thread, waits for it only
// briefly (a sound that starts later just starts a little late), while Cue,
// called off the UI thread, waits for it so a failure is reported and the
// caller can beep instead.
type Player struct {
	*Mixer
	mu      sync.Mutex
	open    func(io.Reader) (Device, error)
	dev     Device
	opening chan struct{}               // closed once the device being opened is ready or failed; nil when not opening
	openErr error                       // why the last attempt to open the device failed
	gen     int                         // bumped on every change; stale pause checks do nothing
	after   func(time.Duration, func()) // a timer; tests replace it
	setWait time.Duration               // how long Set waits for the device
}

// Device is an audio output that pulls samples from the mixer.
type Device interface {
	Play() error // fails if the device stopped working
	Pause()
}

// NewPlayer returns a player for the default audio device.
func NewPlayer(load func(id string) ([]byte, error)) *Player {
	return NewPlayerWith(load, openDevice)
}

// NewPlayerWith returns a player that opens its device with open.
func NewPlayerWith(load func(id string) ([]byte, error), open func(io.Reader) (Device, error)) *Player {
	return &Player{Mixer: NewMixer(load), open: open, setWait: 150 * time.Millisecond,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
}

// Set sets a sound's volume from 0 (off) to 1, starting the device if
// needed. It reports a device that failed to open, if it knows by then.
func (p *Player) Set(id string, v float64) error {
	if err := p.Mixer.SetVolume(id, v); err != nil {
		return err
	}
	return p.update(p.setWait)
}

// Cue plays a cue once, over any ambient sounds. It returns an error if
// the device can't play it.
func (p *Player) Cue(c Cue) error {
	p.Mixer.PlayCue(CueSamples(c))
	if err := p.update(10 * time.Second); err != nil {
		return err
	}
	// Pause the device again once the cue has played (if nothing else is on).
	p.after(CueLength(c)+200*time.Millisecond, func() { p.update(0) })
	return nil
}

// StopAll fades every ambient sound out.
func (p *Player) StopAll() {
	p.Mixer.StopAll()
	p.update(0)
}

// PlayMusic makes s the song (see Music.Load) and starts the device if it
// plays.
func (p *Player) PlayMusic(s Stream, gain float64, at int64, play bool) (uint64, error) {
	id := p.Mixer.music.Load(s, gain, at, play)
	return id, p.update(p.setWait)
}

// SetMusicPlaying plays or pauses the music.
func (p *Player) SetMusicPlaying(on bool) error {
	p.Mixer.music.SetPlaying(on)
	return p.update(p.setWait)
}

// StopMusic closes the song.
func (p *Player) StopMusic() {
	p.Mixer.music.Stop()
	p.update(0)
}

// SetMusicVolume sets the music's volume from 0 to 1.
func (p *Player) SetMusicVolume(v float64) { p.Mixer.music.SetVolume(v) }

// SeekMusic moves the song to frame.
func (p *Player) SeekMusic(frame int64) { p.Mixer.music.SeekTo(frame) }

// MusicPosition is the song's id, position and length (see Music.Position).
func (p *Player) MusicPosition() (id uint64, pos, length int64) { return p.Mixer.music.Position() }

// MusicEnded receives the id of each song that plays to its end.
func (p *Player) MusicEnded() <-chan uint64 { return p.Mixer.music.Ended() }

// update plays the device while any sound is on and pauses it once the
// last one has faded out. If the device must be opened first, it waits at
// most wait for that and returns why it failed.
func (p *Player) update(wait time.Duration) error {
	p.mu.Lock()
	ready := p.apply()
	if ready == nil {
		err := p.openErr
		p.openErr = nil
		p.mu.Unlock()
		return err
	}
	p.mu.Unlock()
	select {
	case <-ready:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.openErr
	case <-time.After(wait):
		return nil // it plays once the device is ready
	}
}

// apply brings the device in line with the mixer (p.mu held). If the
// device is being opened it returns a channel closed when that is done.
func (p *Player) apply() chan struct{} {
	p.gen++
	if !p.Mixer.anyOn() {
		if p.dev != nil {
			gen := p.gen
			p.after(4*rampFrames*time.Second/SampleRate, func() { // after the fade
				p.mu.Lock()
				defer p.mu.Unlock()
				if p.gen == gen && !p.Mixer.Active() {
					p.dev.Pause()
				}
			})
		}
		return nil
	}
	if p.dev != nil {
		if err := p.dev.Play(); err != nil {
			p.silence(err)
		}
		return nil
	}
	if p.opening == nil {
		p.opening = make(chan struct{})
		go p.openDevice(p.opening)
	}
	return p.opening
}

// openDevice opens the device without holding the lock, then plays it if
// a sound is still on.
func (p *Player) openDevice(done chan struct{}) {
	dev, err := p.open(p.Mixer)
	p.mu.Lock()
	defer p.mu.Unlock()
	defer close(done)
	p.opening, p.openErr = nil, nil
	if err != nil {
		p.silence(err)
		return
	}
	p.dev = dev
	if p.Mixer.anyOn() {
		if err := dev.Play(); err != nil {
			p.silence(err)
		}
	} else {
		dev.Pause()
	}
}

// silence drops what was meant to play on a device that can't play it,
// and keeps the error for the caller (p.mu held).
func (p *Player) silence(err error) {
	p.Mixer.StopAll()
	p.Mixer.music.SetPlaying(false)
	p.Mixer.dropCues()
	p.openErr = err
}
