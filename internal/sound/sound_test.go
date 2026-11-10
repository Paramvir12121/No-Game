package sound

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sync"
	"testing"
	"time"

	"nogame/assets"
)

func load(id string) ([]byte, error) { return assets.Sounds.ReadFile("sounds/" + id + ".ogg") }

// samples reads n frames from the mixer as floats.
func samples(t *testing.T, m *Mixer, frames int) []float32 {
	t.Helper()
	p := make([]byte, frames*Channels*4)
	if n, err := m.Read(p); err != nil || n != len(p) {
		t.Fatalf("read %d of %d: %v", n, len(p), err)
	}
	out := make([]float32, frames*Channels)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(p[4*i:]))
	}
	return out
}

func rms(x []float32) float64 {
	var s float64
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(x)))
}

func TestEverySoundDecodesAndLoops(t *testing.T) {
	for _, s := range Catalog {
		t.Run(s.ID, func(t *testing.T) {
			m := NewMixer(load)
			if err := m.SetVolume(s.ID, 1); err != nil {
				t.Fatal(err)
			}
			// Past the end of the loop: it starts over without a gap.
			tr := m.tracks[s.ID]
			total := 0
			buf := make([]float32, 4096)
			for {
				n, err := tr.dec.Read(buf)
				total += n
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if secs := float64(total/Channels) / SampleRate; secs < 10 {
				t.Fatalf("loop is only %.1f s", secs)
			}
			if err := tr.rewind(); err != nil {
				t.Fatal(err)
			}
			x := samples(t, m, total/Channels+SampleRate) // one loop and a second
			if s.ID != "thunder" {                        // thunder is quiet between rolls
				for sec := 0; sec+1 <= len(x)/(Channels*SampleRate); sec++ {
					if r := rms(x[sec*Channels*SampleRate : (sec+1)*Channels*SampleRate]); r < 0.001 {
						t.Fatalf("silent second %d (rms %g)", sec, r)
					}
				}
			} else if rms(x) < 0.005 {
				t.Fatalf("thunder too quiet: rms %g", rms(x))
			}
		})
	}
}

func TestMixerVolumesAndFades(t *testing.T) {
	m := NewMixer(load)
	if r := rms(samples(t, m, 4096)); r != 0 {
		t.Fatalf("silence expected, rms %g", r)
	}
	if m.Active() {
		t.Fatal("nothing should be active")
	}
	m.SetVolume("brown-noise", 1)
	full := rms(samples(t, m, SampleRate))
	m.SetVolume("brown-noise", 0.5)
	samples(t, m, rampFrames) // let the ramp finish
	half := rms(samples(t, m, SampleRate))
	if ratio := half / full; ratio < 0.2 || ratio > 0.32 {
		t.Fatalf("half volume should be about a quarter as loud (gain follows the square), got %.2f", ratio)
	}

	// A change is ramped: no jump from one sample to the next.
	m.SetVolume("brown-noise", 1)
	x := samples(t, m, rampFrames)
	if r1, r2 := rms(x[:200]), rms(x[len(x)-200:]); r1 > r2 {
		t.Fatalf("volume should rise over the ramp: %g then %g", r1, r2)
	}

	m.StopAll()
	samples(t, m, rampFrames+10)
	if r := rms(samples(t, m, 4096)); r != 0 || m.Active() {
		t.Fatalf("stopped mixer should be silent, rms %g", r)
	}
}

func TestMixerNeverClips(t *testing.T) {
	m := NewMixer(load)
	for _, s := range Catalog {
		m.SetVolume(s.ID, 1)
	}
	for _, v := range samples(t, m, 5*SampleRate) {
		if v > 1 || v < -1 {
			t.Fatalf("sample %g out of range", v)
		}
	}
	if limit(0.5) != 0.5 || limit(-0.5) != -0.5 || limit(5) > 1 || limit(-5) < -1 || limit(0.9) >= 0.9 {
		t.Fatal("limit should pass quiet samples and bend loud ones under 1")
	}
}

func TestBadSoundIsReported(t *testing.T) {
	m := NewMixer(func(string) ([]byte, error) { return []byte("not ogg"), nil })
	if err := m.SetVolume("x", 1); err == nil {
		t.Fatal("bad data must be reported")
	}
	m = NewMixer(func(string) ([]byte, error) { return nil, errors.New("missing") })
	if err := m.SetVolume("x", 1); err == nil {
		t.Fatal("missing file must be reported")
	}
}

type fakeDevice struct {
	mu      sync.Mutex
	playing bool
	err     error // Play fails with it
}

func (d *fakeDevice) Play() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.playing = true
	return nil
}

func (d *fakeDevice) Pause() { d.mu.Lock(); d.playing = false; d.mu.Unlock() }

func (d *fakeDevice) isPlaying() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.playing }

func TestPlayerOpensAndPausesTheDevice(t *testing.T) {
	dev := &fakeDevice{}
	opened := 0
	p := NewPlayerWith(load, func(io.Reader) (Device, error) { opened++; return dev, nil })
	var pending []func()
	p.after = func(_ time.Duration, f func()) { pending = append(pending, f) }

	if err := p.Set("rain", 0); err != nil || opened != 0 {
		t.Fatal("a silent sound shouldn't open the device")
	}
	p.Set("rain", 0.7)
	p.Set("fire", 0.4)
	if opened != 1 || !dev.isPlaying() {
		t.Fatalf("device opened %d times, playing %v", opened, dev.isPlaying())
	}
	p.Set("rain", 0)
	if len(pending) != 0 || !dev.isPlaying() {
		t.Fatal("fire is still on")
	}
	p.Set("fire", 0)
	samples(t, p.Mixer, rampFrames+10) // the device pulls the fade-out
	for _, f := range pending {
		f()
	}
	if dev.isPlaying() {
		t.Fatal("the device pauses once everything has faded out")
	}

	// Turned back on before the pause check runs: it keeps playing.
	pending = nil
	p.Set("wind", 1)
	p.Set("wind", 0)
	p.Set("wind", 1)
	for _, f := range pending {
		f()
	}
	if !dev.isPlaying() {
		t.Fatal("a stale pause check must not pause a playing sound")
	}

	bad := NewPlayerWith(load, func(io.Reader) (Device, error) { return nil, errors.New("no audio device") })
	if err := bad.Set("rain", 1); err == nil || bad.Mixer.anyOn() {
		t.Fatal("a missing device is reported and nothing stays on")
	}
}

func TestCuesPlayOnceOverTheSounds(t *testing.T) {
	for c := range recipes {
		s := CueSamples(c)
		if l := CueLength(c); l < 300*time.Millisecond || l > 6*time.Second {
			t.Errorf("cue %d lasts %v", c, l)
		}
		var peak float64
		for _, x := range s {
			peak = max(peak, math.Abs(float64(x)))
		}
		// Clear but unobtrusive: well under full scale.
		if peak < 0.1 || peak > 0.45 {
			t.Errorf("cue %d peaks at %.2f", c, peak)
		}
		if s[0] != 0 || s[len(s)-1] != 0 || s[len(s)-2] != 0 {
			t.Errorf("cue %d must start and end silent so it never clicks", c)
		}
	}

	m := NewMixer(load)
	m.PlayCue(CueSamples(CueFocusEnd))
	n := len(CueSamples(CueFocusEnd)) / Channels
	if got := rms(samples(t, m, SampleRate/4)); got < 0.02 {
		t.Fatalf("the cue isn't heard (rms %.3f)", got)
	}
	samples(t, m, n) // the rest of it
	if m.Active() {
		t.Fatal("a cue plays once")
	}
	if got := rms(samples(t, m, 1000)); got != 0 {
		t.Fatalf("silence after the cue, got rms %.3f", got)
	}

	// The player opens the device for a cue and pauses it once it has played.
	dev := &fakeDevice{}
	p := NewPlayerWith(load, func(io.Reader) (Device, error) { return dev, nil })
	var pending []func()
	p.after = func(_ time.Duration, f func()) { pending = append(pending, f) }
	if err := p.Cue(CueFocusTick); err != nil || !dev.isPlaying() {
		t.Fatalf("cue: %v, playing %v", err, dev.isPlaying())
	}
	samples(t, p.Mixer, len(CueSamples(CueFocusTick))/Channels+10)
	for len(pending) > 0 {
		f := pending[0]
		pending = pending[1:]
		f()
	}
	if dev.isPlaying() {
		t.Fatal("the device pauses after the cue")
	}
	bad := NewPlayerWith(load, func(io.Reader) (Device, error) { return nil, errors.New("no audio device") })
	if err := bad.Cue(CueStart); err == nil || bad.Mixer.Active() {
		t.Fatal("a missing device is reported and the cue is dropped")
	}
}

// Opening the audio device can take a while: the UI thread's Set doesn't
// wait for it (nor does anything else wait on the player's lock), and the
// sound starts once the device is ready.
func TestPlayerOpensASlowDeviceInTheBackground(t *testing.T) {
	dev := &fakeDevice{}
	release := make(chan struct{})
	var opened sync.WaitGroup
	opened.Add(1)
	calls := 0
	p := NewPlayerWith(load, func(io.Reader) (Device, error) {
		calls++
		opened.Done()
		<-release
		return dev, nil
	})
	p.setWait = 20 * time.Millisecond
	start := time.Now()
	if err := p.Set("rain", 1); err != nil {
		t.Fatal(err)
	}
	opened.Wait()
	if err := p.Set("fire", 1); err != nil { // the lock isn't held while opening
		t.Fatal(err)
	}
	p.StopAll()
	p.Set("rain", 1)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Set waited %v for the device", d)
	}
	if dev.isPlaying() {
		t.Fatal("not open yet")
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for !dev.isPlaying() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !dev.isPlaying() || calls != 1 {
		t.Fatalf("playing %v once the device is open, opened %d times", dev.isPlaying(), calls)
	}
}

// A device that fails to open after a while, or stops working, is reported
// to Cue (whose caller then beeps) and nothing stays on.
func TestPlayerReportsDeviceErrors(t *testing.T) {
	release := make(chan struct{})
	p := NewPlayerWith(load, func(io.Reader) (Device, error) {
		<-release
		return nil, errors.New("audio initialization failed")
	})
	p.after = func(time.Duration, func()) {}
	go func() { time.Sleep(50 * time.Millisecond); close(release) }()
	if err := p.Cue(CueFocusEnd); err == nil || p.Mixer.Active() {
		t.Fatal("a device failing to open is reported to Cue, and the cue dropped")
	}

	dev := &fakeDevice{}
	p = NewPlayerWith(load, func(io.Reader) (Device, error) { return dev, nil })
	p.after = func(time.Duration, func()) {}
	if err := p.Cue(CueFocusEnd); err != nil {
		t.Fatal(err)
	}
	dev.mu.Lock()
	dev.err = errors.New("device lost")
	dev.mu.Unlock()
	if err := p.Cue(CueFocusEnd); err == nil || p.Mixer.Active() {
		t.Fatal("a device that stopped working is reported, and the cue dropped")
	}
}

// The levels scale each kind of sound, then all of them, with a ramp.
func TestMixerLevels(t *testing.T) {
	m := NewMixer(load)
	m.SetVolume("brown-noise", 1)
	full := rms(samples(t, m, SampleRate))
	m.SetLevels(0.5, 1, 1, 1)
	x := samples(t, m, rampFrames)
	if r1, r2 := rms(x[:200]), rms(x[len(x)-200:]); r1 < r2 {
		t.Fatalf("the master level should fall over the ramp: %g then %g", r1, r2)
	}
	if ratio := rms(samples(t, m, SampleRate)) / full; ratio < 0.2 || ratio > 0.32 {
		t.Fatalf("master at half: about a quarter as loud, got %.2f", ratio)
	}
	m.SetLevels(1, 1, 1, 0) // sounds off, chimes on
	samples(t, m, rampFrames)
	if r := rms(samples(t, m, 4096)); r != 0 {
		t.Fatalf("sounds at 0 are silent, rms %g", r)
	}
	m.PlayCue(CueSamples(CueFocusEnd))
	if r := rms(samples(t, m, SampleRate/4)); r < 0.02 {
		t.Fatalf("the chime is still heard (rms %.3f)", r)
	}
	m.SetLevels(1, 0, 1, 0)
	samples(t, m, rampFrames)
	m.PlayCue(CueSamples(CueFocusEnd))
	if r := rms(samples(t, m, SampleRate/4)); r != 0 {
		t.Fatalf("chimes at 0 are silent, rms %g", r)
	}
}

// Levels set while nothing plays apply from the first sample: a chime
// with everything turned down makes no sound at all.
func TestLevelsSetWhileQuietApplyAtOnce(t *testing.T) {
	m := NewMixer(load)
	m.SetLevels(0, 1, 1, 1)
	m.PlayCue(CueSamples(CueFocusEnd))
	if r := rms(samples(t, m, SampleRate/10)); r != 0 {
		t.Fatalf("master at 0: rms %g", r)
	}
}

// Every mix that comes with the app plays sounds there are, audibly.
func TestMixesUseKnownSounds(t *testing.T) {
	known := map[string]bool{}
	for _, s := range Catalog {
		known[s.ID] = true
	}
	for _, m := range Mixes {
		if m.Name == "" || len(m.Vols) < 2 {
			t.Errorf("mix %q: a name and two sounds or more", m.Name)
		}
		for id, v := range m.Vols {
			if !known[id] || v <= 0.05 || v > 1 {
				t.Errorf("mix %q: %s at %v", m.Name, id, v)
			}
		}
	}
}
