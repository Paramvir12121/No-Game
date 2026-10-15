package sound

import (
	"io"
	"sync"
	"time"
)

// Player plays a Mixer on the audio device. The device is opened the first
// time a sound starts and paused while nothing plays, so an idle app uses
// no CPU for audio.
type Player struct {
	*Mixer
	mu    sync.Mutex
	open  func(io.Reader) (Device, error)
	dev   Device
	gen   int                         // bumped on every change; stale pause checks do nothing
	after func(time.Duration, func()) // a timer; tests replace it
}

// Device is an audio output that pulls samples from the mixer.
type Device interface {
	Play()
	Pause()
}

// NewPlayer returns a player for the default audio device.
func NewPlayer(load func(id string) ([]byte, error)) *Player {
	return NewPlayerWith(load, openDevice)
}

// NewPlayerWith returns a player that opens its device with open.
func NewPlayerWith(load func(id string) ([]byte, error), open func(io.Reader) (Device, error)) *Player {
	return &Player{Mixer: NewMixer(load), open: open, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
}

// Set sets a sound's volume from 0 (off) to 1, starting the device if
// needed.
func (p *Player) Set(id string, v float64) error {
	if err := p.Mixer.SetVolume(id, v); err != nil {
		return err
	}
	return p.update()
}

// Cue plays a cue once, over any ambient sounds.
func (p *Player) Cue(c Cue) error {
	p.Mixer.PlayCue(CueSamples(c))
	if err := p.update(); err != nil {
		return err
	}
	// Pause the device again once the cue has played (if nothing else is on).
	p.after(CueLength(c)+200*time.Millisecond, func() { p.update() })
	return nil
}

// StopAll fades every sound out.
func (p *Player) StopAll() {
	p.Mixer.StopAll()
	p.update()
}

// update plays the device while any sound is on and pauses it once the
// last one has faded out.
func (p *Player) update() error {
	p.mu.Lock()
	defer p.mu.Unlock()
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
	if p.dev == nil {
		dev, err := p.open(p.Mixer)
		if err != nil {
			p.Mixer.StopAll()
			p.Mixer.dropCues()
			return err
		}
		p.dev = dev
	}
	p.dev.Play()
	return nil
}
