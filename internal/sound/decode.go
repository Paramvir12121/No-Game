package sound

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/hajimehoshi/go-mp3"
	"github.com/jfreymuth/oggvorbis"
)

// ErrUnsupported is returned for audio files that can't be played.
var ErrUnsupported = errors.New("not an MP3, Ogg Vorbis or WAV file")

// UnplayableError is returned for a file holding a known kind of audio
// the player can't play, told from its first bytes whatever its name (an
// .ogg file holding Opus, say). It counts as ErrUnsupported.
type UnplayableError struct {
	Kind string // "Opus", "FLAC", "Speex", "M4A", "WMA" or "AIFF"
}

func (e *UnplayableError) Error() string        { return e.Kind + " audio can't be played" }
func (e *UnplayableError) Is(target error) bool { return target == ErrUnsupported }

// Stream is a piece of music decoded to interleaved stereo float32 at
// SampleRate, whatever the file's own rate and channels.
type Stream interface {
	// Read fills p with whole frames and returns how many values it
	// filled; io.EOF at the end.
	Read(p []float32) (int, error)
	// SetPosition moves to a frame from the start.
	SetPosition(frame int64) error
	// Len is the length in frames, 0 when unknown.
	Len() int64
	Close() error
}

// OpenFile opens an MP3, Ogg Vorbis or WAV file for playing. The format is
// told from the file's first bytes, then its extension.
func OpenFile(path string) (Stream, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	s, err := Open(f, strings.ToLower(filepath.Ext(path)))
	if err != nil {
		f.Close()
		return nil, err
	}
	return s, nil
}

// Open decodes r, which is closed with the stream if it is an io.Closer.
// ext (".mp3") is a hint for files whose first bytes don't tell.
func Open(r io.ReadSeeker, ext string) (Stream, error) {
	src, err := openSource(r, ext)
	if err != nil {
		return nil, err
	}
	c, _ := r.(io.Closer)
	return newConverter(src, c), nil
}

// openSource opens the decoder for r's format, in the file's own rate and
// channels.
func openSource(r io.ReadSeeker, ext string) (source, error) {
	head := make([]byte, sniffLen)
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	kind := sniff(head)
	if kind == "" && bytes.HasPrefix(head, []byte("ID3")) {
		kind = sniffPastID3(r, head)
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if kind != "" {
		return nil, &UnplayableError{kind}
	}
	var src source
	var err error
	switch {
	case bytes.HasPrefix(head, []byte("OggS")):
		src, err = newOggSource(r)
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		src, err = newWAVSource(r)
	case bytes.HasPrefix(head, []byte("ID3")), len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0, ext == ".mp3":
		src, err = newMP3Source(r)
	default:
		return nil, ErrUnsupported
	}
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrUnsupported, err)
	}
	if src.channels() < 1 || src.rate() < 1000 || src.rate() > 384000 {
		return nil, fmt.Errorf("%w (%d Hz, %d channels)", ErrUnsupported, src.rate(), src.channels())
	}
	return src, nil
}

// sniffLen is how much of a file sniff looks at: an Ogg page's header
// with the longest segment table, and the start of its first packet.
const sniffLen = 27 + 255 + 8

// sniff tells kinds of audio that can't be played from a file's first
// bytes: "" for anything else (which may play, or not).
func sniff(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "FLAC"
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		return "M4A"
	case len(head) >= 12 && string(head[:4]) == "FORM" && (string(head[8:12]) == "AIFF" || string(head[8:12]) == "AIFC"):
		return "AIFF"
	case bytes.HasPrefix(head, []byte{0x30, 0x26, 0xb2, 0x75, 0x8e, 0x66, 0xcf, 0x11}): // the ASF header's GUID
		return "WMA"
	case bytes.HasPrefix(head, []byte("OggS")) && len(head) >= 27:
		// The first page holds the stream's first packet, which names
		// its codec.
		p := head[min(27+int(head[26]), len(head)):]
		switch {
		case bytes.HasPrefix(p, []byte("OpusHead")):
			return "Opus"
		case bytes.HasPrefix(p, []byte("\x7fFLAC")):
			return "FLAC"
		case bytes.HasPrefix(p, []byte("Speex   ")):
			return "Speex"
		}
	}
	return ""
}

// sniffPastID3 sniffs what follows an ID3v2 tag: FLAC files are sometimes
// tagged that way too. r is left anywhere.
func sniffPastID3(r io.ReadSeeker, head []byte) string {
	if len(head) < 10 {
		return ""
	}
	size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
	size += 10
	if head[5]&0x10 != 0 { // a footer
		size += 10
	}
	if _, err := r.Seek(size, io.SeekStart); err != nil {
		return ""
	}
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return ""
	}
	return "FLAC"
}

// source is a decoder in the file's own format: interleaved float32
// samples, channels() per frame, at rate().
type source interface {
	read(p []float32) (int, error)
	seek(frame int64) error
	length() int64 // frames, 0 when unknown
	rate() int
	channels() int
}

// MP3, through go-mp3, which always gives 16-bit stereo.

type mp3Source struct {
	d   *mp3.Decoder
	raw []byte
}

func newMP3Source(r io.ReadSeeker) (*mp3Source, error) {
	d, err := mp3.NewDecoder(r)
	if err != nil {
		return nil, err
	}
	return &mp3Source{d: d}, nil
}

func (s *mp3Source) read(p []float32) (int, error) {
	p = p[:len(p)/2*2]
	if cap(s.raw) < 2*len(p) {
		s.raw = make([]byte, 2*len(p))
	}
	raw := s.raw[:2*len(p)]
	n, err := io.ReadFull(s.d, raw)
	n -= n % 4 // whole frames
	for i := 0; i < n/2; i++ {
		p[i] = float32(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	if n > 0 && err == io.EOF {
		err = nil // the end is reported by the next read
	}
	return n / 2, err
}

func (s *mp3Source) seek(frame int64) error {
	_, err := s.d.Seek(frame*4, io.SeekStart)
	return err
}

func (s *mp3Source) length() int64 {
	if l := s.d.Length(); l > 0 {
		return l / 4
	}
	return 0
}

func (s *mp3Source) rate() int     { return s.d.SampleRate() }
func (s *mp3Source) channels() int { return 2 }

// Ogg Vorbis.

type oggSource struct{ r *oggvorbis.Reader }

func newOggSource(r io.ReadSeeker) (*oggSource, error) {
	d, err := oggvorbis.NewReader(r)
	if err != nil {
		return nil, err
	}
	return &oggSource{d}, nil
}

func (s *oggSource) read(p []float32) (int, error) {
	p = p[:len(p)/s.r.Channels()*s.r.Channels()]
	return s.r.Read(p)
}

func (s *oggSource) seek(frame int64) error { return s.r.SetPosition(frame) }
func (s *oggSource) length() int64          { return s.r.Length() }
func (s *oggSource) rate() int              { return s.r.SampleRate() }
func (s *oggSource) channels() int          { return s.r.Channels() }

// WAV: PCM of 8, 16, 24 or 32 bits, or 32- or 64-bit float.

type wavSource struct {
	r          io.ReadSeeker
	float      bool
	bits       int
	ch, sr     int
	block      int   // bytes per frame
	start, end int64 // the data chunk
	pos        int64 // byte offset in the file
	raw        []byte
}

func newWAVSource(r io.ReadSeeker) (*wavSource, error) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	s := &wavSource{r: r}
	off := int64(12)
	gotFmt := false
	for {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			return nil, errors.New("no audio data")
		}
		size := int64(binary.LittleEndian.Uint32(ch[4:]))
		off += 8
		switch string(ch[:4]) {
		case "fmt ":
			if size < 16 || size > 1<<16 {
				return nil, errors.New("bad format chunk")
			}
			f := make([]byte, size)
			if _, err := io.ReadFull(r, f); err != nil {
				return nil, err
			}
			format := binary.LittleEndian.Uint16(f[0:])
			s.ch = int(binary.LittleEndian.Uint16(f[2:]))
			s.sr = int(binary.LittleEndian.Uint32(f[4:]))
			s.block = int(binary.LittleEndian.Uint16(f[12:]))
			s.bits = int(binary.LittleEndian.Uint16(f[14:]))
			if format == 0xfffe && size >= 26 { // WAVE_FORMAT_EXTENSIBLE: the sub-format says
				format = binary.LittleEndian.Uint16(f[24:])
			}
			switch {
			case format == 1 && (s.bits == 8 || s.bits == 16 || s.bits == 24 || s.bits == 32):
			case format == 3 && (s.bits == 32 || s.bits == 64):
				s.float = true
			default:
				return nil, fmt.Errorf("WAV format %d with %d bits", format, s.bits)
			}
			if s.ch < 1 || s.block != s.ch*s.bits/8 {
				return nil, errors.New("bad WAV frame size")
			}
			gotFmt = true
		case "data":
			if !gotFmt {
				return nil, errors.New("WAV data before its format")
			}
			s.start, s.pos = off, off
			end, err := r.Seek(0, io.SeekEnd)
			if err != nil {
				return nil, err
			}
			s.end = min(off+size, end) // a recorder may leave the size unset
			s.end -= (s.end - s.start) % int64(s.block)
			_, err = r.Seek(off, io.SeekStart)
			return s, err
		}
		size += size & 1 // chunks are padded to an even size
		var err error
		if off, err = r.Seek(off+size, io.SeekStart); err != nil {
			return nil, err
		}
	}
}

func (s *wavSource) read(p []float32) (int, error) {
	frames := min(int64(len(p)/s.ch), (s.end-s.pos)/int64(s.block))
	if frames <= 0 {
		return 0, io.EOF
	}
	need := int(frames) * s.block
	if cap(s.raw) < need {
		s.raw = make([]byte, need)
	}
	raw := s.raw[:need]
	n, err := io.ReadFull(s.r, raw)
	n -= n % s.block
	s.pos += int64(n)
	bps := s.bits / 8
	for i := 0; i < n/bps; i++ {
		b := raw[i*bps:]
		var v float32
		switch {
		case s.float && s.bits == 32:
			v = math.Float32frombits(binary.LittleEndian.Uint32(b))
		case s.float:
			v = float32(math.Float64frombits(binary.LittleEndian.Uint64(b)))
		case s.bits == 8:
			v = (float32(b[0]) - 128) / 128
		case s.bits == 16:
			v = float32(int16(binary.LittleEndian.Uint16(b))) / (1 << 15)
		case s.bits == 24:
			v = float32(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24)>>8) / (1 << 23)
		default:
			v = float32(int32(binary.LittleEndian.Uint32(b))) / (1 << 31)
		}
		p[i] = v
	}
	if n > 0 {
		err = nil
	} else if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n / bps, err
}

func (s *wavSource) seek(frame int64) error {
	s.pos = min(s.start+frame*int64(s.block), s.end)
	_, err := s.r.Seek(s.pos, io.SeekStart)
	return err
}

func (s *wavSource) length() int64 { return (s.end - s.start) / int64(s.block) }
func (s *wavSource) rate() int     { return s.sr }
func (s *wavSource) channels() int { return s.ch }
