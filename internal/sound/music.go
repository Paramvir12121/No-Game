package sound

import (
	"io"
	"sync"
)

// musicAhead is how much music is decoded ahead of the audio device (1 s):
// a slow disk or a busy moment doesn't make it skip.
const (
	musicAhead = SampleRate
	musicChunk = 4096
)

// While a timer cue sounds, the music is lowered so the start or end of a
// session or break is heard clearly: to duckGain (-14 dB) within 30 ms of
// the cue, held until duckHold after the last cue of a run (so a countdown
// and its closing chime are one dip, not a pumping), then back up over
// 0.6 s.
const (
	duckGain    = 0.2
	duckAttack  = SampleRate * 3 / 100 // frames
	duckRelease = SampleRate * 6 / 10
	duckHold    = SampleRate * 8 / 10
)

// Music plays one piece of music at a time, over the ambient sounds. A
// goroutine per song decodes ahead into a buffer, and the audio device only
// copies from it: reading and decoding the file never happen while the
// device (or the UI, which takes the same lock to change a volume) waits.
type Music struct {
	mu      sync.Mutex
	cur     *song
	out     *song   // the song before, fading out after a switch
	outGain float32 // where its fade is
	playing bool
	vol     float32 // the user's volume, squared
	gain    float32 // where the ramp is: towards vol when playing, 0 when paused
	duck    float32 // 1, or duckGain while a cue plays
	ended   chan uint64
	nextID  uint64
}

type song struct {
	id     uint64
	s      Stream
	gain   float32 // evens out loudness between songs
	ring   []float32
	r, n   int   // read position and values buffered in ring
	pos    int64 // frames played
	length int64
	eof    bool  // the decoder reached the end; done once ring is empty
	err    error // the decoder failed; treated as the end
	done   bool  // played to the end
	gen    int   // bumped by a seek: chunks decoded before it are dropped
	seekTo int64 // a seek for the decoder to do, or -1
	wake   chan struct{}
	quit   chan struct{}
	closed bool
	gone   chan struct{} // closed once the decoder has closed the file
}

func newMusic() *Music {
	return &Music{vol: 0.36, duck: 1, ended: make(chan uint64, 4)}
}

// Load makes s the song, at frame at, playing or paused, and returns its
// id. gain evens out its loudness (see Measure). A song heard before it
// fades out over 50 ms as the new one fades in, so a switch never clicks,
// and is closed once silent; one not heard (paused, ended) is closed, with
// its file, before Load returns.
func (m *Music) Load(s Stream, gain float64, at int64, play bool) uint64 {
	m.mu.Lock()
	var old []<-chan struct{}
	if cur := m.cur; cur != nil && m.gain > 0 && !cur.done {
		old = append(old, m.closeOutLocked()) // a fade still going is cut short
		m.out, m.outGain, m.cur = cur, m.gain, nil
	} else {
		old = append(old, m.closeLocked())
	}
	m.nextID++
	sg := &song{id: m.nextID, s: s, gain: float32(gain), ring: make([]float32, 2*musicAhead),
		length: s.Len(), seekTo: -1, wake: make(chan struct{}, 1), quit: make(chan struct{}), gone: make(chan struct{})}
	if at > 0 {
		sg.seekTo, sg.pos = at, at
	}
	m.cur, m.playing, m.gain = sg, play, 0 // the new song fades in
	go m.decode(sg)
	m.mu.Unlock()
	for _, c := range old {
		<-c
	}
	return sg.id
}

// Stop closes the song (and one fading out), and their files, before it
// returns: Windows can't delete a file that is still open.
func (m *Music) Stop() {
	m.mu.Lock()
	a, b := m.closeLocked(), m.closeOutLocked()
	m.playing = false
	m.mu.Unlock()
	<-a
	<-b
}

// closeLocked tells the song's decoder to stop and returns a channel
// closed once it has closed the file (m.mu held; wait without it, as the
// decoder takes it).
func (m *Music) closeLocked() <-chan struct{} {
	sg := m.cur
	m.cur = nil
	return closeSong(sg)
}

// closeOutLocked is closeLocked for the song fading out.
func (m *Music) closeOutLocked() <-chan struct{} {
	sg := m.out
	m.out, m.outGain = nil, 0
	return closeSong(sg)
}

func closeSong(sg *song) <-chan struct{} {
	if sg == nil {
		done := make(chan struct{})
		close(done)
		return done
	}
	if !sg.closed {
		sg.closed = true
		close(sg.quit)
	}
	return sg.gone
}

// SetPlaying plays or pauses the song (ramped, so it never clicks).
func (m *Music) SetPlaying(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.playing = on
}

// Playing reports whether a song is playing (not paused, not ended).
func (m *Music) Playing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.onLocked()
}

// SetVolume sets the music's volume from 0 to 1 (ramped).
func (m *Music) SetVolume(v float64) {
	v = min(max(v, 0), 1)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vol = float32(v * v) // as the ambient sliders: gain follows the square
}

// SeekTo moves the song to frame.
func (m *Music) SeekTo(frame int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sg := m.cur
	if sg == nil {
		return
	}
	if sg.length > 0 {
		frame = min(frame, sg.length)
	}
	frame = max(frame, 0)
	sg.gen++
	sg.seekTo, sg.pos = frame, frame
	sg.r, sg.n = 0, 0
	sg.eof, sg.err, sg.done = false, nil, false
	poke(sg.wake)
}

// Position returns how far the song has played and its length, in frames
// (length 0 when unknown), and the song's id (0 when there is none).
func (m *Music) Position() (id uint64, pos, length int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur == nil {
		return 0, 0, 0
	}
	return m.cur.id, m.cur.pos, m.cur.length
}

// Ended receives the id of each song that plays to its end.
func (m *Music) Ended() <-chan uint64 { return m.ended }

// onLocked reports whether music is meant to be heard.
func (m *Music) onLocked() bool { return m.cur != nil && m.playing && !m.cur.done }

func (m *Music) on() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.onLocked()
}

// active reports whether music is still heard, fading out included.
func (m *Music) active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.onLocked() || (m.cur != nil && m.gain > 0) || m.out != nil
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// decode keeps sg's buffer full until the song is closed.
func (m *Music) decode(sg *song) {
	defer close(sg.gone)
	defer sg.s.Close()
	buf := make([]float32, 2*musicChunk)
	empty := 0
	for {
		m.mu.Lock()
		if sg.closed {
			m.mu.Unlock()
			return
		}
		seek, gen := sg.seekTo, sg.gen
		sg.seekTo = -1
		idle := seek < 0 && (sg.eof || sg.err != nil || len(sg.ring)-sg.n < len(buf))
		m.mu.Unlock()
		if idle {
			select {
			case <-sg.wake:
			case <-sg.quit:
				return
			}
			continue
		}
		if seek >= 0 {
			if err := sg.s.SetPosition(seek); err != nil {
				m.mu.Lock()
				if sg.gen == gen {
					sg.err = err
				}
				m.mu.Unlock()
			}
			continue
		}
		n, err := sg.s.Read(buf)
		m.mu.Lock()
		if sg.gen == gen {
			for i := 0; i+1 < n; i += 2 {
				w := (sg.r + sg.n) % len(sg.ring)
				sg.ring[w], sg.ring[w+1] = buf[i], buf[i+1]
				sg.n += 2
			}
			switch {
			case err == io.EOF:
				sg.eof = true
			case err != nil:
				sg.err = err
			case n == 0:
				if empty++; empty > 2 {
					sg.err = io.ErrNoProgress
				}
			default:
				empty = 0
			}
		}
		m.mu.Unlock()
	}
}

// mix adds the song to out (stereo), and the one fading out, lowered
// while cue says a timer cue sounds (see duckGain).
func (m *Music) mix(out []float32, cue bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	duck := float32(1)
	if cue {
		duck = duckGain
	}
	step := float32(1) / rampFrames
	if o := m.out; o != nil {
		took := false
		for f := 0; f < len(out)/2 && m.outGain > 0; f++ {
			m.outGain = max(m.outGain-step, 0)
			if o.n == 0 {
				continue // nothing more of it: the fade goes on in silence
			}
			g := m.outGain * m.duck * o.gain
			out[2*f] += o.ring[o.r] * g
			out[2*f+1] += o.ring[o.r+1] * g
			o.r = (o.r + 2) % len(o.ring)
			o.n -= 2
			took = true
		}
		if took {
			poke(o.wake)
		}
		if m.outGain == 0 {
			closeSong(o) // silent now; its decoder closes the file
			m.out = nil
		}
	}

	sg := m.cur
	if sg == nil || sg.done || (!m.playing && m.gain == 0) {
		if sg == nil || sg.done {
			m.gain = 0
		}
		if !cue {
			m.duck = 1 // nothing heard: no dip to come back from later
		}
		return
	}
	target := float32(0)
	if m.playing {
		target = m.vol
	}
	duckDown := float32(1-duckGain) / duckAttack
	duckUp := float32(1-duckGain) / duckRelease
	took := false
	for f := 0; f < len(out)/2; f++ {
		switch {
		case m.gain < target:
			m.gain = min(m.gain+step, target)
		case m.gain > target:
			m.gain = max(m.gain-step, target)
		}
		switch {
		case m.duck < duck:
			m.duck = min(m.duck+duckUp, duck)
		case m.duck > duck:
			m.duck = max(m.duck-duckDown, duck)
		}
		if sg.n == 0 {
			if sg.eof || sg.err != nil {
				sg.done = true
				select {
				case m.ended <- sg.id:
				default:
				}
				break
			}
			continue // not decoded yet: a moment of silence, the position waits
		}
		if m.gain == 0 && target == 0 {
			break // paused; the rest stays for later
		}
		g := m.gain * m.duck * sg.gain
		out[2*f] += sg.ring[sg.r] * g
		out[2*f+1] += sg.ring[sg.r+1] * g
		sg.r = (sg.r + 2) % len(sg.ring)
		sg.n -= 2
		sg.pos++
		took = true
	}
	if took {
		poke(sg.wake)
	}
}
