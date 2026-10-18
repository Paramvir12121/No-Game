package sound

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// wav builds a WAV file of a sine (amplitude amp) in the given format:
// bits 8/16/24/32 PCM, or float with bits 32/64.
func wav(rate, ch, bits int, float bool, freq, amp float64, secs float64) []byte {
	frames := int(float64(rate) * secs)
	var data bytes.Buffer
	for i := 0; i < frames; i++ {
		v := amp * math.Sin(2*math.Pi*freq*float64(i)/float64(rate))
		for c := 0; c < ch; c++ {
			switch {
			case float && bits == 32:
				binary.Write(&data, binary.LittleEndian, float32(v))
			case float:
				binary.Write(&data, binary.LittleEndian, v)
			case bits == 8:
				data.WriteByte(byte(int(v*127) + 128))
			case bits == 16:
				binary.Write(&data, binary.LittleEndian, int16(v*32767))
			case bits == 24:
				x := int32(v * (1<<23 - 1))
				data.Write([]byte{byte(x), byte(x >> 8), byte(x >> 16)})
			default:
				binary.Write(&data, binary.LittleEndian, int32(v*(1<<31-1)))
			}
		}
	}
	format := uint16(1)
	if float {
		format = 3
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(4+8+16+8+4+8+data.Len()))
	b.WriteString("WAVE")
	b.WriteString("LIST") // a chunk to skip
	binary.Write(&b, binary.LittleEndian, uint32(3))
	b.Write([]byte{1, 2, 3, 0}) // odd size, padded
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, format)
	binary.Write(&b, binary.LittleEndian, uint16(ch))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*ch*bits/8))
	binary.Write(&b, binary.LittleEndian, uint16(ch*bits/8))
	binary.Write(&b, binary.LittleEndian, uint16(bits))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

func readAll(t *testing.T, s Stream) []float32 {
	t.Helper()
	var out []float32
	buf := make([]float32, 3000) // not a multiple of anything in particular
	for {
		n, err := s.Read(buf)
		out = append(out, buf[:n]...)
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// freq estimates a sine's frequency from the left channel's upward zero
// crossings, skipping the edges.
func freq(x []float32) float64 {
	frames := len(x) / 2
	from, to := frames/10, frames*9/10
	n, first, last := 0, -1, -1
	for i := from + 1; i < to; i++ {
		if x[2*(i-1)] < 0 && x[2*i] >= 0 {
			if first < 0 {
				first = i
			}
			last = i
			n++
		}
	}
	if n < 2 {
		return 0
	}
	return float64(n-1) * SampleRate / float64(last-first)
}

func middleRMS(x []float32) float64 {
	frames := len(x) / 2
	return rms(x[2*(frames/10) : 2*(frames*9/10)])
}

type closingReader struct {
	*bytes.Reader
	closed atomic.Bool // set by the song's decoder goroutine, read by the test
}

func (c *closingReader) Close() error { c.closed.Store(true); return nil }

func TestDecodersGiveStereoAtTheMixRate(t *testing.T) {
	cases := []struct {
		name  string
		rate  int
		ch    int
		bits  int
		float bool
	}{
		{"16-bit 48 kHz mono", 48000, 1, 16, false},
		{"24-bit 44.1 kHz stereo", 44100, 2, 24, false},
		{"8-bit 22.05 kHz mono", 22050, 1, 8, false},
		{"32-bit 96 kHz stereo", 96000, 2, 32, false},
		{"float 32 kHz stereo", 32000, 2, 32, true},
		{"double 48 kHz 6 channels", 48000, 6, 64, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &closingReader{Reader: bytes.NewReader(wav(c.rate, c.ch, c.bits, c.float, 440, 0.5, 1.5))}
			s, err := Open(r, ".wav")
			if err != nil {
				t.Fatal(err)
			}
			want := int64(1.5 * SampleRate)
			if l := s.Len(); l < want-2 || l > want+2 {
				t.Fatalf("length %d, want %d", l, want)
			}
			x := readAll(t, s)
			if frames := len(x) / 2; frames < int(want)-2 || frames > int(want)+2 {
				t.Fatalf("%d frames, want %d", frames, want)
			}
			if f := freq(x); math.Abs(f-440) > 2 {
				t.Fatalf("frequency %.1f Hz", f)
			}
			if r := middleRMS(x); math.Abs(r-0.5/math.Sqrt2) > 0.01 {
				t.Fatalf("level %.3f", r)
			}
			if x[2*1000] != x[2*1000+1] {
				t.Fatal("both channels carry the sine")
			}
			s.Close()
			if !r.closed.Load() {
				t.Fatal("closing the stream closes the file")
			}
		})
	}
}

func TestMP3AndOggFiles(t *testing.T) {
	for _, name := range []string{"testdata/tone-48k-mono.mp3", "testdata/tone-22k-mono.ogg"} {
		t.Run(name, func(t *testing.T) {
			s, err := OpenFile(name)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			secs := float64(s.Len()) / SampleRate
			if secs < 1.95 || secs > 2.15 {
				t.Fatalf("length %.2f s", secs)
			}
			x := readAll(t, s)
			if f := freq(x); math.Abs(f-440) > 3 {
				t.Fatalf("frequency %.1f Hz", f)
			}
			if r := middleRMS(x); r < 0.05 {
				t.Fatalf("level %.3f", r)
			}
			// Seeking to 1 s leaves about 1 s.
			if err := s.SetPosition(SampleRate); err != nil {
				t.Fatal(err)
			}
			rest := float64(len(readAll(t, s))/2) / SampleRate
			if rest < 0.9 || rest > 1.15 {
				t.Fatalf("%.2f s after seeking to 1 s", rest)
			}
		})
	}
}

func TestUnsupportedFiles(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("hello, this is not music at all"),
		[]byte("RIFF\x00\x00\x00\x00WAVEjunk"),
		{},
	} {
		if _, err := Open(bytes.NewReader(data), ".wav"); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%q: %v", data, err)
		}
	}
	if _, err := Open(bytes.NewReader([]byte("not an mp3 either, really")), ".mp3"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("text called .mp3: %v", err)
	}
}

// oggPage is an Ogg page (CRC left 0: the codec is told before any
// decoder checks it) holding one packet.
func oggPage(packet []byte) []byte {
	p := []byte("OggS\x00\x02")
	p = append(p, make([]byte, 8+4+4+4)...) // granule, serial, sequence, CRC
	var segs []byte
	for n := len(packet); ; n -= 255 {
		if n < 255 {
			segs = append(segs, byte(n))
			break
		}
		segs = append(segs, 255)
	}
	p = append(p, byte(len(segs)))
	p = append(p, segs...)
	return append(p, packet...)
}

// Audio of a kind that can't be played is named, whatever the file is
// called: Opus or FLAC in Ogg, native FLAC (with an ID3 tag in front too),
// M4A.
func TestUnplayableKindsAreNamed(t *testing.T) {
	opusHead := append([]byte("OpusHead\x01\x02\x38\x01\x80\xbb\x00\x00\x00\x00\x00"), make([]byte, 40)...)
	oggFLAC := append([]byte("\x7fFLAC\x01\x00\x00\x01fLaC\x00\x00\x00\x22"), make([]byte, 34)...)
	// A first packet split over two segments still starts after the
	// segment table.
	longOpus := append(append([]byte{}, opusHead...), make([]byte, 300)...)
	id3 := append([]byte("ID3\x04\x00\x00\x00\x00\x02\x00"), make([]byte, 256)...) // a 256-byte tag
	for _, c := range []struct {
		name, ext, kind string
		data            []byte
	}{
		{"Opus", ".opus", "Opus", oggPage(opusHead)},
		{"Opus called .ogg", ".ogg", "Opus", oggPage(opusHead)},
		{"long first packet", ".oga", "Opus", oggPage(longOpus)},
		{"FLAC in Ogg", ".oga", "FLAC", oggPage(oggFLAC)},
		{"FLAC", ".flac", "FLAC", append([]byte("fLaC\x00\x00\x00\x22"), make([]byte, 64)...)},
		{"FLAC called .mp3", ".mp3", "FLAC", append([]byte("fLaC\x00\x00\x00\x22"), make([]byte, 64)...)},
		{"FLAC behind an ID3 tag", ".mp3", "FLAC", append(id3, []byte("fLaC\x00\x00\x00\x22")...)},
		{"M4A", ".m4a", "M4A", []byte("\x00\x00\x00\x20ftypM4A \x00\x00\x02\x00")},
	} {
		_, err := Open(bytes.NewReader(c.data), c.ext)
		var u *UnplayableError
		if !errors.As(err, &u) || u.Kind != c.kind || !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: %v", c.name, err)
		}
		p := filepath.Join(t.TempDir(), "song"+c.ext)
		os.WriteFile(p, c.data, 0o644)
		if _, _, err := MeasureFile(p); !errors.As(err, &u) || u.Kind != c.kind {
			t.Errorf("%s, measured: %v", c.name, err)
		}
	}
	// Ogg Vorbis and tagged MP3s still play.
	for _, name := range []string{"tone-22k-mono.ogg", "with-cover.mp3"} {
		s, err := OpenFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s.Close()
	}
}

// Going from 48 kHz down to 44.1 kHz, a tone the output can't carry (23
// kHz, above its 22.05 kHz limit) is removed rather than folded back as a
// 21.1 kHz whistle, as linear interpolation would.
func TestResamplingDoesNotAlias(t *testing.T) {
	s, err := Open(bytes.NewReader(wav(48000, 1, 32, true, 23000, 0.5, 1)), ".wav")
	if err != nil {
		t.Fatal(err)
	}
	if r := middleRMS(readAll(t, s)); r > 0.01 { // below -40 dB of the input
		t.Fatalf("23 kHz leaks through at %.4f", r)
	}
	// An audible tone near the top passes.
	s, _ = Open(bytes.NewReader(wav(48000, 1, 32, true, 16000, 0.5, 1)), ".wav")
	if r := middleRMS(readAll(t, s)); math.Abs(r-0.5/math.Sqrt2) > 0.02 {
		t.Fatalf("16 kHz at %.3f", r)
	}
}

func TestMeasure(t *testing.T) {
	gain := func(amp float64, secs float64) float64 {
		s, err := Open(bytes.NewReader(wav(44100, 2, 16, false, 440, amp, secs)), ".wav")
		if err != nil {
			t.Fatal(err)
		}
		frames, g, err := Measure(s)
		if err != nil || frames != int64(secs*SampleRate) {
			t.Fatalf("frames %d, err %v", frames, err)
		}
		return g
	}
	if g := gain(0.5, 2); math.Abs(g-MusicRMS/(0.5/math.Sqrt2)) > 0.01 {
		t.Fatalf("loud: gain %.3f", g)
	}
	if g := gain(0.001, 2); g != 1 {
		t.Fatalf("near silence isn't measured: gain %.3f", g)
	}
	if g := gain(0.02, 2); g != 2 {
		t.Fatalf("quiet: gain %.3f, at most 2", g)
	}
}

// musicMixer is a mixer playing a 1 s sine as music.
func musicMixer(t *testing.T) (*Mixer, uint64) {
	m := NewMixer(load)
	s, err := Open(bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 1)), ".wav")
	if err != nil {
		t.Fatal(err)
	}
	m.music.SetVolume(1)
	id := m.music.Load(s, 1, 0, true)
	return m, id
}

// waitDecoded waits until the decoder has buffered n values.
func waitDecoded(t *testing.T, m *Music, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		m.mu.Lock()
		got, end := m.cur.n, m.cur.eof
		m.mu.Unlock()
		if got >= n || end {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the decoder never filled the buffer")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestMusicPlaysPausesSeeksAndEnds(t *testing.T) {
	m, id := musicMixer(t)
	waitDecoded(t, m.music, 2*(musicAhead-musicChunk))
	samples(t, m, rampFrames) // fading in
	if r := rms(samples(t, m, 4410)); math.Abs(r-0.5/math.Sqrt2) > 0.01 {
		t.Fatalf("music at %.3f", r)
	}
	if !m.anyOn() {
		t.Fatal("playing music keeps the device on")
	}

	// Paused: it fades out and stops where it was.
	m.music.SetPlaying(false)
	samples(t, m, rampFrames+10)
	_, at, _ := m.music.Position()
	if r := rms(samples(t, m, 4410)); r != 0 {
		t.Fatalf("paused music at %.3f", r)
	}
	if _, now, _ := m.music.Position(); now != at {
		t.Fatalf("the position moved while paused: %d → %d", at, now)
	}
	if m.anyOn() || m.Active() {
		t.Fatal("paused music lets the device sleep")
	}

	// Seek to near the end and play it out.
	m.music.SeekTo(SampleRate - 2000)
	m.music.SetPlaying(true)
	waitDecoded(t, m.music, 3000)
	samples(t, m, 4000)
	select {
	case got := <-m.music.Ended():
		if got != id {
			t.Fatalf("ended %d, want %d", got, id)
		}
	case <-time.After(time.Second):
		t.Fatal("the end of the song is announced")
	}
	if _, pos, length := m.music.Position(); pos != length || length != SampleRate {
		t.Fatalf("at %d of %d", pos, length)
	}
	if m.anyOn() {
		t.Fatal("a song that ended lets the device sleep")
	}
}

// A cue lowers the music while it plays.
// A cue lowers the music quickly and clearly, holds it down through a
// countdown, and lets it back up smoothly afterwards.
func TestMusicDucksUnderCues(t *testing.T) {
	m := NewMixer(load)
	s, err := Open(bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 8)), ".wav")
	if err != nil {
		t.Fatal(err)
	}
	m.music.SetVolume(1)
	m.music.Load(s, 1, 0, true)
	// level reads d of output in 10 ms buffers, as the device would, and
	// returns the music's level (rms) over the last 10 ms.
	const chunk = SampleRate / 100
	level := func(d time.Duration) float64 {
		var last []float32
		for n := int(d.Seconds() * SampleRate); n > 0; n -= chunk {
			waitDecoded(t, m.music, 2*chunk)
			last = samples(t, m, chunk)
		}
		return rms(last)
	}
	full := level(100 * time.Millisecond)
	silentCue := func(d time.Duration) { m.PlayCue(make([]float32, 2*int(d.Seconds()*SampleRate))) }

	silentCue(300 * time.Millisecond) // silent, so only the music is measured
	if r := level(40*time.Millisecond) / full; math.Abs(r-duckGain) > 0.02 {
		t.Fatalf("40 ms into a cue the music is at %.2f of its level, want %.2f", r, duckGain)
	}
	if r := level(260*time.Millisecond+700*time.Millisecond) / full; math.Abs(r-duckGain) > 0.02 {
		t.Fatalf("held 0.7 s after the cue: %.2f", r)
	}
	if r := level(300*time.Millisecond) / full; r <= duckGain+0.05 || r >= 0.98 {
		t.Fatalf("on its way back up: %.2f", r)
	}
	if r := level(700*time.Millisecond) / full; math.Abs(r-1) > 0.02 {
		t.Fatalf("back up: %.2f", r)
	}

	// A countdown: a tick a second, then the end chime. The music stays
	// down from the first tick to past the chime.
	maxBetween := 0.0
	for i := 0; i < 4; i++ {
		silentCue(250 * time.Millisecond)
		level(40 * time.Millisecond) // the dip
		for j := 0; j < 96; j++ {    // the rest of the second, 10 ms at a time
			maxBetween = max(maxBetween, level(10*time.Millisecond)/full)
		}
	}
	if maxBetween > duckGain+0.02 {
		t.Fatalf("between the ticks of a countdown the music rose to %.2f", maxBetween)
	}
}

func TestPlayerStartsAndPausesTheDeviceForMusic(t *testing.T) {
	dev := &fakeDevice{}
	p := NewPlayerWith(load, func(io.Reader) (Device, error) { return dev, nil })
	var pending []func()
	p.after = func(_ time.Duration, f func()) { pending = append(pending, f) }
	s, _ := Open(bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 1)), ".wav")
	if _, err := p.PlayMusic(s, 1, 0, true); err != nil || !dev.isPlaying() {
		t.Fatalf("play: %v, device playing %v", err, dev.isPlaying())
	}
	p.SetMusicPlaying(false)
	samples(t, p.Mixer, rampFrames*2)
	for _, f := range pending {
		f()
	}
	if dev.isPlaying() {
		t.Fatal("the device pauses with the music")
	}
	p.SetMusicPlaying(true)
	if !dev.isPlaying() {
		t.Fatal("and plays again with it")
	}
	p.StopMusic()
	if p.Mixer.anyOn() {
		t.Fatal("stopped")
	}
}

// Stopping or replacing a song closes its file before returning, so it can
// be deleted at once (Windows refuses to delete an open file).
func TestMusicClosesItsFileWhenStopped(t *testing.T) {
	m := newMusic()
	open := func() *closingReader {
		r := &closingReader{Reader: bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 1))}
		s, err := Open(r, ".wav")
		if err != nil {
			t.Fatal(err)
		}
		m.Load(s, 1, 0, true)
		return r
	}
	a := open()
	b := open()
	if !a.closed.Load() {
		t.Fatal("loading another song closes the one before")
	}
	m.Stop()
	if !b.closed.Load() {
		t.Fatal("stopping closes the song")
	}
	m.Stop() // nothing loaded: returns at once
}

// Switching songs while one plays fades it out as the next fades in: no
// jump in the output (a click), and the old song's file is closed once it
// is silent.
func TestMusicSwitchCrossfades(t *testing.T) {
	m := NewMixer(load)
	m.music.SetVolume(1)
	open := func() (Stream, *closingReader) {
		r := &closingReader{Reader: bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 2))}
		s, err := Open(r, ".wav")
		if err != nil {
			t.Fatal(err)
		}
		return s, r
	}
	a, ra := open()
	m.music.Load(a, 1, 0, true)
	waitDecoded(t, m.music, 2*(musicAhead-musicChunk))
	samples(t, m, 4410+25) // stop near a peak of the sine
	last := samples(t, m, 1)[0]
	b, _ := open()
	m.music.Load(b, 1, 0, true)
	if ra.closed.Load() {
		t.Fatal("the song heard is faded out, not cut")
	}
	waitDecoded(t, m.music, 2*(musicAhead-musicChunk))
	x := samples(t, m, 2*rampFrames)
	maxStep := math.Abs(float64(x[0] - last))
	for i := 2; i < len(x); i += 2 {
		maxStep = max(maxStep, math.Abs(float64(x[i]-x[i-2])))
	}
	// A 440 Hz sine at 0.5 moves at most 0.031 from one sample to the next.
	if maxStep > 0.04 {
		t.Fatalf("a jump of %.3f at the switch", maxStep)
	}
	deadline := time.Now().Add(time.Second)
	for !ra.closed.Load() {
		if time.Now().After(deadline) {
			t.Fatal("the faded song's file is closed")
		}
		time.Sleep(time.Millisecond)
	}
	if m.music.out != nil || !m.Active() {
		t.Fatal("the new song plays on alone")
	}
}

// Stop closes a song still fading out too.
func TestMusicStopClosesAFadingSong(t *testing.T) {
	m := NewMixer(load)
	m.music.SetVolume(1)
	r := &closingReader{Reader: bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 2))}
	a, _ := Open(r, ".wav")
	m.music.Load(a, 1, 0, true)
	waitDecoded(t, m.music, 2*(musicAhead-musicChunk))
	samples(t, m, 4410)
	b, _ := Open(bytes.NewReader(wav(44100, 2, 16, false, 440, 0.5, 2)), ".wav")
	m.music.Load(b, 1, 0, true)
	m.music.Stop()
	if !r.closed.Load() || m.Active() {
		t.Fatal("stopped and closed")
	}
}

// MeasureFile, reading a long song in samples at its own rate, finds the
// same length and about the same gain as reading it all.
func TestMeasureFileMatchesAFullMeasure(t *testing.T) {
	// Two minutes at 48 kHz whose loudness drifts slowly, like music.
	const rate, secs = 48000, 120
	var data bytes.Buffer
	for i := 0; i < rate*secs; i++ {
		tm := float64(i) / rate
		v := (0.2 + 0.15*math.Sin(2*math.Pi*tm/17)) * math.Sin(2*math.Pi*330*tm)
		binary.Write(&data, binary.LittleEndian, int16(v*32767))
		binary.Write(&data, binary.LittleEndian, int16(v*0.8*32767))
	}
	raw := wav(rate, 2, 16, false, 0, 0, 0) // a header to copy
	file := append(raw[:len(raw)-4:len(raw)-4], 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(file[len(file)-4:], uint32(data.Len()))
	file = append(file, data.Bytes()...)
	binary.LittleEndian.PutUint32(file[4:], uint32(len(file)-8))
	// The format chunk says 48 kHz stereo 16-bit already (from wav above).
	p := filepath.Join(t.TempDir(), "long.wav")
	if err := os.WriteFile(p, file, 0o644); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	d, g, err := MeasureFile(p)
	fast := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := OpenFile(p)
	start = time.Now()
	frames, full, err := Measure(s)
	slow := time.Since(start)
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	if d != secs*time.Second || math.Abs(float64(frames)/SampleRate-secs) > 0.01 {
		t.Fatalf("length %v, full read %d frames", d, frames)
	}
	if db := 20 * math.Log10(g/full); math.Abs(db) > 1 {
		t.Fatalf("gain %.3f vs %.3f read whole (%.2f dB apart)", g, full, db)
	}
	t.Logf("sampled %v, whole %v", fast, slow)

	// Short songs are read whole, MP3 and Ogg too.
	for _, name := range []string{"testdata/tone-48k-mono.mp3", "testdata/tone-22k-mono.ogg", "testdata/with-cover.mp3"} {
		d, g, err := MeasureFile(name)
		s, _ := OpenFile(name)
		frames, full, _ := Measure(s)
		s.Close()
		if err != nil || math.Abs(d.Seconds()-float64(frames)/SampleRate) > 0.01 || math.Abs(20*math.Log10(g/full)) > 0.1 {
			t.Errorf("%s: %v %.3f vs %v %.3f (%v)", name, d, g, time.Duration(frames)*time.Second/SampleRate, full, err)
		}
	}
}

// A file cut short, or not audio, is refused.
func TestMeasureFileRefusesBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "x.mp3")
	os.WriteFile(bad, []byte("not music"), 0o644)
	if _, _, err := MeasureFile(bad); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("not music: %v", err)
	}
	data, _ := os.ReadFile("testdata/tone-22k-mono.ogg")
	cut := filepath.Join(dir, "cut.ogg")
	os.WriteFile(cut, data[:len(data)/2], 0o644)
	if _, _, err := MeasureFile(cut); err == nil {
		t.Fatal("an Ogg file cut in half is refused")
	}
}
