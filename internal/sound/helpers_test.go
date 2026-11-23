package sound

import "io"

// Helpers only the tests use, kept out of the app.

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
