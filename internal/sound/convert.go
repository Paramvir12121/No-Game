package sound

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The resampler is a windowed sinc: each output sample is a weighted sum
// of the input samples around it. Linear interpolation would be simpler,
// but going from 48 kHz down to 44.1 kHz it folds the top octave back into
// the audible range, which makes cymbals sound gritty.
const (
	resZeros  = 32   // zero crossings of the sinc on each side
	resSteps  = 512  // table entries per input sample
	resCutoff = 0.92 // of the lower Nyquist frequency, so the filter has fully cut by it
	resRead   = 4096
)

// converter turns a source into a Stream: stereo, at SampleRate.
type converter struct {
	src    source
	closer io.Closer
	ch     int
	ratio  float64 // input frames per output frame

	// Resampling only (table == nil otherwise).
	table []float32 // the kernel from 0 to half input samples
	half  int       // input frames used on each side of an output frame
	in    []float32 // buffered input, stereo; starts with half frames of silence
	t     float64   // where the next output frame is, in input frames into in
	eof   bool
	end   float64 // with eof: where the input ends, in input frames into in

	tmp []float32
}

func newConverter(src source, c io.Closer) *converter {
	cv := &converter{src: src, closer: c, ch: src.channels(), ratio: float64(src.rate()) / SampleRate}
	if src.rate() != SampleRate {
		fc := resCutoff * min(1, 1/cv.ratio) // the cutoff, as a share of the input's Nyquist frequency
		cv.half = int(math.Ceil(resZeros / fc))
		cv.table = kernel(fc, cv.half)
		cv.reset()
	}
	return cv
}

// kernel tabulates the windowed sinc (Blackman window) from 0 to half
// input samples, with a 0 at the end for interpolation.
func kernel(fc float64, half int) []float32 {
	n := half*resSteps + 1
	t := make([]float32, n+1)
	for i := 0; i < n; i++ {
		x := float64(i) / resSteps
		a := math.Pi * x / float64(half)
		w := 0.42 + 0.5*math.Cos(a) + 0.08*math.Cos(2*a)
		s := 1.0
		if x > 0 {
			s = math.Sin(math.Pi*fc*x) / (math.Pi * fc * x)
		}
		t[i] = float32(fc * s * w)
	}
	return t
}

func (c *converter) weight(x float64) float32 {
	x = math.Abs(x) * resSteps
	i := int(x)
	if i >= len(c.table)-1 {
		return 0
	}
	f := float32(x - float64(i))
	return c.table[i] + f*(c.table[i+1]-c.table[i])
}

func (c *converter) reset() {
	c.in = append(c.in[:0], make([]float32, 2*c.half)...)
	c.t, c.eof, c.end = float64(c.half), false, 0
}

// readStereo reads up to frames frames from the source and appends them
// to dst as stereo: mono is doubled, and of more channels the first two
// (front left and right) are kept.
func (c *converter) readStereo(dst []float32, frames int) ([]float32, error) {
	need := frames * c.ch
	if cap(c.tmp) < need {
		c.tmp = make([]float32, need)
	}
	n, err := c.src.read(c.tmp[:need])
	for i := 0; i+c.ch <= n; i += c.ch {
		l := c.tmp[i]
		r := l
		if c.ch > 1 {
			r = c.tmp[i+1]
		}
		dst = append(dst, l, r)
	}
	return dst, err
}

func (c *converter) Read(p []float32) (int, error) {
	p = p[:len(p)/2*2]
	if len(p) == 0 {
		return 0, nil
	}
	if c.table == nil {
		out, err := c.readStereo(p[:0], len(p)/2)
		return len(out), err
	}
	out := 0
	empty := 0
	for out < len(p) {
		// Input up to half frames past the output frame.
		need := int(c.t) + c.half + 1
		for len(c.in)/2 <= need && !c.eof {
			before := len(c.in)
			var err error
			c.in, err = c.readStereo(c.in, resRead)
			if err == io.EOF {
				c.eof, c.end = true, float64(len(c.in)/2)
				c.in = append(c.in, make([]float32, 2*(c.half+1))...)
			} else if err != nil {
				return out, err
			}
			if len(c.in) == before && !c.eof {
				if empty++; empty > 2 {
					return out, io.ErrNoProgress
				}
			}
		}
		if c.eof && c.t >= c.end {
			if out == 0 {
				return 0, io.EOF
			}
			break
		}
		k0 := int(c.t) - c.half + 1
		var l, r, sum float32
		for k := k0; k <= int(c.t)+c.half; k++ {
			w := c.weight(c.t - float64(k))
			l += w * c.in[2*k]
			r += w * c.in[2*k+1]
			sum += w
		}
		if sum != 0 { // the weights add up to about 1; exactly 1 keeps the level even
			l, r = l/sum, r/sum
		}
		p[out], p[out+1] = l, r
		out += 2
		c.t += c.ratio
	}
	// Forget input that no output frame needs any more.
	if drop := int(c.t) - c.half; drop > 2*resRead {
		c.in = c.in[:copy(c.in, c.in[2*drop:])]
		c.t -= float64(drop)
		c.end -= float64(drop)
	}
	return out, nil
}

func (c *converter) SetPosition(frame int64) error {
	frame = max(frame, 0)
	if err := c.src.seek(int64(math.Round(float64(frame) * c.ratio))); err != nil {
		return err
	}
	if c.table != nil {
		c.reset()
	}
	return nil
}

func (c *converter) Len() int64 {
	return int64(float64(c.src.length()) / c.ratio)
}

func (c *converter) Close() error {
	if c.closer != nil {
		return c.closer.Close()
	}
	return nil
}

// MusicRMS is the level music is brought to at full volume (-20 dB RMS),
// a little above the ambient sounds (-24 to -27 dB).
const MusicRMS = 0.1

// level measures loudness: the mean square of blocks of 0.4 s, leaving out
// silent stretches (below -50 dB), so a quiet intro doesn't make the rest
// loud.
type level struct {
	block      int // frames per block
	sum, total float64
	n, blocks  int
}

func newLevel(rate int) *level { return &level{block: max(rate*4/10, 1)} }

// add counts one frame, given its mean square over its channels.
func (l *level) add(ms float64) {
	l.sum += ms
	if l.n++; l.n == l.block {
		l.flush()
	}
}

// flush ends a block; one less than a quarter full is dropped.
func (l *level) flush() {
	if l.n > l.block/4 {
		if ms := l.sum / float64(l.n); ms > 1e-5 {
			l.total += ms
			l.blocks++
		}
	}
	l.sum, l.n = 0, 0
}

// gain brings the level to MusicRMS, between 0.25 and 2 (1 for silence).
func (l *level) gain() float64 {
	l.flush()
	if l.blocks == 0 {
		return 1
	}
	return min(max(MusicRMS/math.Sqrt(l.total/float64(l.blocks)), 0.25), 2)
}

// Measure reads s from its start and returns its length in frames and the
// gain that brings it to MusicRMS (see level).
func Measure(s Stream) (frames int64, gain float64, err error) {
	lv := newLevel(SampleRate)
	buf := make([]float32, 2*4096)
	for {
		n, err := s.Read(buf)
		for i := 0; i+1 < n; i += 2 {
			l, r := float64(buf[i]), float64(buf[i+1])
			lv.add((l*l + r*r) / 2)
		}
		frames += int64(n / 2)
		if err == io.EOF {
			break
		}
		if err != nil {
			return frames, 1, err
		}
	}
	return frames, lv.gain(), nil
}

// Songs longer than this are measured from samples (see MeasureFile).
const (
	measureWholeUpTo = 90 * time.Second
	measureWindows   = 12
	measureWindow    = 2500 * time.Millisecond
)

// MeasureFile returns a song's length and the gain that brings it to
// MusicRMS, reading it at its own rate (resampling doesn't change the
// level). A song up to 90 s long is read whole; a longer one is read in
// twelve windows of 2.5 s spread across it, the last at its very end, which
// gives the same level within a fraction of a dB in a tenth of the time. An
// MP3's frames are all checked on opening, and the end must decode, so a
// song that can't be played to its end is still refused.
func MeasureFile(path string) (time.Duration, float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 1, err
	}
	defer f.Close()
	src, err := openSource(f, strings.ToLower(filepath.Ext(path)))
	if err != nil {
		return 0, 1, err
	}
	rate, ch := src.rate(), src.channels()
	use := min(ch, 2) // the channels that play (see converter.readStereo)
	lv := newLevel(rate)
	buf := make([]float32, 4096*ch)
	// read reads up to frames frames (all, if negative) into the level.
	read := func(frames int64) (int64, error) {
		var got int64
		empty := 0
		for frames < 0 || got < frames {
			want := len(buf) / ch
			if frames >= 0 {
				want = int(min(int64(want), frames-got))
			}
			n, err := src.read(buf[:want*ch])
			for i := 0; i+ch <= n; i += ch {
				var ms float64
				for c := 0; c < use; c++ {
					ms += float64(buf[i+c]) * float64(buf[i+c])
				}
				lv.add(ms / float64(use))
			}
			got += int64(n / ch)
			if err == io.EOF {
				return got, nil
			}
			if err != nil {
				return got, err
			}
			if n == 0 {
				if empty++; empty > 2 {
					return got, io.ErrNoProgress
				}
			}
		}
		return got, nil
	}

	length := src.length()
	win := int64(measureWindow.Seconds() * float64(rate))
	if length <= 0 || length <= int64(measureWholeUpTo.Seconds()*float64(rate)) {
		frames, err := read(-1)
		if err != nil {
			return 0, 1, fmt.Errorf("can't be played to its end: %w", err)
		}
		return time.Duration(frames) * time.Second / time.Duration(rate), lv.gain(), nil
	}
	for i := int64(0); i < measureWindows; i++ {
		start := (length - win) * i / (measureWindows - 1)
		if err := src.seek(start); err != nil {
			return 0, 1, fmt.Errorf("can't be played to its end: %w", err)
		}
		got, err := read(win)
		lv.flush()
		if err != nil || (i == measureWindows-1 && got < win/2) {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return 0, 1, fmt.Errorf("can't be played to its end: %w", err)
		}
	}
	return time.Duration(length) * time.Second / time.Duration(rate), lv.gain(), nil
}
