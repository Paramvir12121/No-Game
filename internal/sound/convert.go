package sound

import (
	"io"
	"math"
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

// Measure reads s from its start and returns its length in frames and the
// gain that brings it to MusicRMS, between 0.25 and 2. Silent stretches
// (below -50 dB) don't count, so a quiet intro doesn't make the rest loud.
func Measure(s Stream) (frames int64, gain float64, err error) {
	const block = SampleRate * 4 / 10 // 0.4 s
	buf := make([]float32, 2*4096)
	var blockSum, total float64
	var blockN, blocks int
	flush := func() {
		if ms := blockSum / float64(2*blockN); ms > 1e-5 {
			total += ms
			blocks++
		}
		blockSum, blockN = 0, 0
	}
	for {
		n, err := s.Read(buf)
		for i := 0; i+1 < n; i += 2 {
			l, r := float64(buf[i]), float64(buf[i+1])
			blockSum += l*l + r*r
			if blockN++; blockN == block {
				flush()
			}
		}
		frames += int64(n / 2)
		if err == io.EOF {
			break
		}
		if err != nil {
			return frames, 1, err
		}
	}
	if blockN > block/4 {
		flush()
	}
	if blocks == 0 {
		return frames, 1, nil
	}
	return frames, min(max(MusicRMS/math.Sqrt(total/float64(blocks)), 0.25), 2), nil
}
