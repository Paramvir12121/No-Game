// Package sound plays ambient sound loops (rain, fire, …) mixed together,
// each at its own volume, music (see Music), and the timer's short sound
// cues over them.
package sound

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sync"

	"github.com/jfreymuth/oggvorbis"
)

// The format of every loop and of the mixed output: interleaved stereo
// float32 samples.
const (
	SampleRate = 44100
	Channels   = 2
)

// rampFrames is how long a volume change takes (50 ms), so starting,
// stopping and dragging a slider never click.
const rampFrames = SampleRate / 20

// Mixer mixes looping Ogg Vorbis tracks. It is an io.Reader of
// little-endian float32 stereo samples for the audio device, and never
// runs out.
type Mixer struct {
	mu     sync.Mutex
	load   func(id string) ([]byte, error)
	tracks map[string]*track
	cues   []*playing // cues playing once, over the tracks
	hold   int        // frames the music stays lowered after the last cue (see duckHold)
	music  *Music
	// The levels set in Settings: each kind of sound, then all of them.
	sounds, musicBus, cueBus, master bus
	buf, mix, mus, cue               []float32
}

// bus is a level that sounds of one kind (or all) are scaled by; a change
// is ramped like a track's.
type bus struct {
	gain, target float32
}

// set sets the level from 0 to 1 (the gain follows its square, as the
// sliders' do).
func (b *bus) set(v float64) {
	v = min(max(v, 0), 1)
	b.target = float32(v * v)
}

// next is the gain for the next frame.
func (b *bus) next() float32 {
	const step = float32(1) / rampFrames
	switch {
	case b.gain < b.target:
		b.gain = min(b.gain+step, b.target)
	case b.gain > b.target:
		b.gain = max(b.gain-step, b.target)
	}
	return b.gain
}

type track struct {
	data   []byte
	dec    *oggvorbis.Reader
	gain   float32 // current
	target float32 // where gain is heading
}

// playing is a cue being played: its samples and how far it has got.
type playing struct {
	s   []float32
	pos int
}

// NewMixer returns a mixer that reads a track's Ogg data with load the
// first time it is played.
func NewMixer(load func(id string) ([]byte, error)) *Mixer {
	full := bus{1, 1}
	return &Mixer{load: load, tracks: map[string]*track{}, music: newMusic(),
		sounds: full, musicBus: full, cueBus: full, master: full}
}

// SetLevels sets the levels, each from 0 to 1: of everything (master), the
// timer's chimes, music and ambient sounds. A track's own volume and the
// music player's are within them. The changes are ramped.
func (m *Mixer) SetLevels(master, chimes, music, sounds float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.master.set(master)
	m.cueBus.set(chimes)
	m.musicBus.set(music)
	m.sounds.set(sounds)
	if !m.audibleLocked() {
		// Nothing to ramp from: the next sound starts at the new level
		// (a ramp from the old one would let a chime's attack through).
		for _, b := range []*bus{&m.master, &m.cueBus, &m.musicBus, &m.sounds} {
			b.gain = b.target
		}
	}
}

// audibleLocked reports whether anything is being heard or fading (m.mu
// held).
func (m *Mixer) audibleLocked() bool {
	if len(m.cues) > 0 || m.music.active() {
		return true
	}
	for _, t := range m.tracks {
		if t.gain > 0 || t.target > 0 {
			return true
		}
	}
	return false
}

// SetVolume sets a track's volume from 0 (off) to 1. The change is ramped.
func (m *Mixer) SetVolume(id string, v float64) error {
	v = min(max(v, 0), 1)
	m.mu.Lock()
	t := m.tracks[id]
	m.mu.Unlock()
	if t == nil {
		if v == 0 {
			return nil
		}
		// Read and start decoding the file without the lock: the audio
		// device takes it for every buffer, and would skip meanwhile.
		data, err := m.load(id)
		if err != nil {
			return err
		}
		t = &track{data: data}
		if err := t.rewind(); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur := m.tracks[id]; cur != nil {
		t = cur // loaded meanwhile by another call
	}
	m.tracks[id] = t
	t.target = float32(v * v) // sliders feel even when gain follows the square
	return nil
}

// PlayCue plays samples (interleaved stereo) once, over the tracks.
func (m *Mixer) PlayCue(s []float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cues = append(m.cues, &playing{s: s})
}

// dropCues forgets the cues not yet played.
func (m *Mixer) dropCues() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cues = nil
}

// Active reports whether any track, cue or music is playing or fading out.
func (m *Mixer) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.audibleLocked()
}

// anyOn reports whether any track, cue or music is meant to be heard.
func (m *Mixer) anyOn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cues) > 0 || m.music.on() {
		return true
	}
	for _, t := range m.tracks {
		if t.target > 0 {
			return true
		}
	}
	return false
}

// StopAll fades every ambient track out (music plays on).
func (m *Mixer) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tracks {
		t.target = 0
	}
}

// Read fills p with mixed samples (whole frames).
func (m *Mixer) Read(p []byte) (int, error) {
	frames := len(p) / (4 * Channels)
	n := frames * Channels
	m.mu.Lock()
	defer m.mu.Unlock()
	if cap(m.mix) < n {
		m.mix, m.buf, m.mus, m.cue = make([]float32, n), make([]float32, n), make([]float32, n), make([]float32, n)
	}
	mix, buf, mus, cue := m.mix[:n], m.buf[:n], m.mus[:n], m.cue[:n]
	clear(mix)
	clear(mus)
	clear(cue)
	for _, t := range m.tracks {
		if t.gain == 0 && t.target == 0 {
			continue // paused where it was
		}
		if err := t.read(buf); err != nil {
			t.gain, t.target = 0, 0 // a broken file goes quiet rather than stopping the others
			continue
		}
		step := float32(1) / rampFrames
		for f := 0; f < frames; f++ {
			switch {
			case t.gain < t.target:
				t.gain = min(t.gain+step, t.target)
			case t.gain > t.target:
				t.gain = max(t.gain-step, t.target)
			}
			mix[2*f] += buf[2*f] * t.gain
			mix[2*f+1] += buf[2*f+1] * t.gain
		}
	}
	if len(m.cues) > 0 && m.cueBus.target > 0 { // chimes turned right down don't lower the music
		m.hold = duckHold
	} else {
		m.hold = max(m.hold-frames, 0)
	}
	m.music.mix(mus, m.hold > 0)
	live := m.cues[:0]
	for _, c := range m.cues {
		k := min(n, len(c.s)-c.pos)
		for i, x := range c.s[c.pos : c.pos+k] {
			cue[i] += x
		}
		if c.pos += k; c.pos < len(c.s) {
			live = append(live, c)
		}
	}
	clear(m.cues[len(live):])
	m.cues = live
	// mix holds the ambient sounds so far: each kind at its level, then
	// all at the master level.
	for f := 0; f < frames; f++ {
		gs, gm, gc, g := m.sounds.next(), m.musicBus.next(), m.cueBus.next(), m.master.next()
		for i := 2 * f; i < 2*f+2; i++ {
			mix[i] = (mix[i]*gs + mus[i]*gm + cue[i]*gc) * g
		}
	}
	for i, x := range mix {
		binary.LittleEndian.PutUint32(p[4*i:], math.Float32bits(limit(x)))
	}
	return 4 * n, nil
}

// limit keeps the sum of several loud tracks from clipping: samples pass
// unchanged up to 0.8 and bend smoothly towards ±1 above that.
func limit(x float32) float32 {
	const knee = 0.8
	a := float32(math.Abs(float64(x)))
	if a <= knee {
		return x
	}
	y := knee + (1-knee)*float32(math.Tanh(float64((a-knee)/(1-knee))))
	return float32(math.Copysign(float64(y), float64(x)))
}

// read fills buf with the next samples, starting over at the end.
func (t *track) read(buf []float32) error {
	empty := 0 // reads in a row that gave nothing
	for len(buf) > 0 {
		n, err := t.dec.Read(buf)
		buf = buf[n:]
		if n > 0 {
			empty = 0
		} else if empty++; empty > 2 {
			return io.ErrNoProgress
		}
		if err == io.EOF {
			if err := t.rewind(); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *track) rewind() error {
	dec, err := oggvorbis.NewReader(bytes.NewReader(t.data))
	if err != nil {
		return err
	}
	if dec.SampleRate() != SampleRate || dec.Channels() != Channels {
		return fmt.Errorf("need %d Hz stereo, got %d Hz with %d channels", SampleRate, dec.SampleRate(), dec.Channels())
	}
	t.dec = dec
	return nil
}
