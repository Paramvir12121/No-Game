package sound

import (
	"math"
	"sync"
	"time"
)

// Cue is a short sound that marks a moment of the Pomodoro timer. Cues are
// synthesized (no audio files): focus cues are a soft bell, break cues a
// soft marimba, so the two are told apart without looking. They are quiet
// enough not to startle and short enough not to linger.
type Cue int

const (
	CueStart         Cue = iota // the first focus session of a set starts: a soft rising two-note chime
	CueFocusTick                // each of the last three seconds of a focus session: a light tick
	CueFocusEnd                 // a focus session ends: a brighter, louder three-note chime
	CueShortBreakEnd            // a short break ends: two soft marimba notes
	CueLongBreakSoon            // a minute of the long break is left: two soft low bell notes
	CueBreakTick                // each of the last three seconds of a long break: a soft wooden tick
	CueLongBreakEnd             // a long break ends: a three-note marimba phrase
)

// voice is a timbre: partials (overtones) of a struck note, each fading at
// its own rate.
type voice struct {
	attack   float64 // seconds to full volume, so notes never click
	partials []partial
}

type partial struct {
	ratio float64 // of the note's frequency
	amp   float64
	fade  float64 // how much faster than the fundamental it dies away
}

// bell: a soft glassy chime (near-harmonic overtones).
var bell = voice{attack: 0.004, partials: []partial{{1, 1, 1}, {2, 0.28, 1.6}, {3, 0.1, 2.4}, {4.16, 0.05, 3.5}}}

// marimba: a soft wooden note (the bar's 1 : 3.9 : 9.2 overtones fade fast).
var marimba = voice{attack: 0.003, partials: []partial{{1, 1, 1}, {3.93, 0.22, 3}, {9.2, 0.06, 6}}}

// note is one strike: when (seconds into the cue), pitch and loudness.
type note struct{ at, freq, amp float64 }

// recipe makes a cue: a voice, how long notes ring (tau: seconds to fall
// to about a third) and the notes. peak is the cue's loudest sample.
type recipe struct {
	v     voice
	tau   float64
	peak  float64
	notes []note
}

// Note frequencies (Hz).
const (
	d5, e5, g5, a5, b5 = 587.33, 659.25, 783.99, 880.00, 987.77
	c6, d6, e6, g6     = 1046.50, 1174.66, 1318.51, 1567.98
)

var recipes = map[Cue]recipe{
	CueStart:         {bell, 0.45, 0.20, []note{{0, e5, 1}, {0.14, b5, 0.8}}},
	CueFocusTick:     {bell, 0.09, 0.17, []note{{0, a5, 1}}},
	CueFocusEnd:      {bell, 0.55, 0.42, []note{{0, c6, 1}, {0.11, e6, 0.9}, {0.22, g6, 0.85}}},
	CueShortBreakEnd: {marimba, 0.3, 0.24, []note{{0, g5, 1}, {0.16, d6, 0.9}}},
	CueLongBreakSoon: {bell, 0.4, 0.18, []note{{0, d5, 1}, {0.28, d5, 0.8}}},
	CueBreakTick:     {marimba, 0.07, 0.17, []note{{0, e5, 1}}},
	CueLongBreakEnd:  {marimba, 0.35, 0.32, []note{{0, g5, 1}, {0.13, b5, 0.95}, {0.26, d6, 0.9}}},
}

var (
	cueMu    sync.Mutex
	cueCache = map[Cue][]float32{}
)

// CueSamples returns a cue as interleaved stereo float32 samples at
// SampleRate.
func CueSamples(c Cue) []float32 {
	cueMu.Lock()
	defer cueMu.Unlock()
	if s, ok := cueCache[c]; ok {
		return s
	}
	s := render(recipes[c])
	cueCache[c] = s
	return s
}

// CueLength is how long a cue plays.
func CueLength(c Cue) time.Duration {
	return time.Duration(len(CueSamples(c))/Channels) * time.Second / SampleRate
}

// render synthesizes a recipe and scales it to its peak.
func render(r recipe) []float32 {
	last := 0.0
	for _, n := range r.notes {
		last = max(last, n.at)
	}
	length := last + 7*r.tau // by then the last note has faded below -60 dB
	frames := int(length * SampleRate)
	mono := make([]float64, frames)
	for _, n := range r.notes {
		start := int(n.at * SampleRate)
		for i := start; i < frames; i++ {
			t := float64(i-start) / SampleRate
			env := min(1, t/r.v.attack)
			var x float64
			for _, p := range r.v.partials {
				x += p.amp * math.Exp(-t*p.fade/r.tau) * math.Sin(2*math.Pi*n.freq*p.ratio*t)
			}
			mono[i] += n.amp * env * x
		}
	}
	peak := 0.0
	for _, x := range mono {
		peak = max(peak, math.Abs(x))
	}
	fade := SampleRate / 50 // the last 20 ms fade to silence
	out := make([]float32, frames*Channels)
	for i, x := range mono {
		g := r.peak / peak
		if rest := frames - i; rest < fade {
			g *= float64(rest-1) / float64(fade)
		}
		out[2*i], out[2*i+1] = float32(x*g), float32(x*g)
	}
	return out
}
