//go:build windows && (amd64 || arm64)

package video

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/sys/windows"
)

// Videos other than GIF are decoded by Windows Media Foundation's Source
// Reader, which also turns the pictures into RGB32 and (Windows 8 and
// later) scales them down. Media Foundation is COM: every call on one
// decoder is made from one goroutine of its own, locked to its OS thread,
// whatever goroutine uses the decoder.
//
// The code assumes a 64-bit Windows: 64-bit integers are passed in one
// register and a PROPVARIANT is 24 bytes.

var (
	mfplat      = windows.NewLazySystemDLL("mfplat.dll")
	mfreadwrite = windows.NewLazySystemDLL("mfreadwrite.dll")
	mfOle32     = windows.NewLazySystemDLL("ole32.dll")

	procMFStartup                   = mfplat.NewProc("MFStartup")
	procMFCreateAttributes          = mfplat.NewProc("MFCreateAttributes")
	procMFCreateMediaType           = mfplat.NewProc("MFCreateMediaType")
	procMFCreateSourceReaderFromURL = mfreadwrite.NewProc("MFCreateSourceReaderFromURL")
	procMFCoInitializeEx            = mfOle32.NewProc("CoInitializeEx")
	procMFPropVariantClear          = mfOle32.NewProc("PropVariantClear")
)

// GUIDs (mfapi.h, mfidl.h, mfreadwrite.h, mfobjects.h).
var (
	mfGUIDNull = windows.GUID{}

	// MF_SOURCE_READER_ENABLE_ADVANCED_VIDEO_PROCESSING: colour conversion
	// and resizing (Windows 8 and later).
	mfReaderAdvancedVideoProcessing = windows.GUID{Data1: 0x0f81da2c, Data2: 0xb537, Data3: 0x4672, Data4: [8]byte{0xa8, 0xb2, 0xa6, 0x81, 0xb1, 0x73, 0x07, 0xa3}}
	// MF_SOURCE_READER_ENABLE_VIDEO_PROCESSING: colour conversion only.
	mfReaderVideoProcessing = windows.GUID{Data1: 0xfb394f3d, Data2: 0xccf1, Data3: 0x42ee, Data4: [8]byte{0xbb, 0xb3, 0xf9, 0xb8, 0x45, 0xd5, 0x68, 0x1d}}

	mfMTMajorType              = windows.GUID{Data1: 0x48eba18e, Data2: 0xf8c9, Data3: 0x4687, Data4: [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	mfMTSubtype                = windows.GUID{Data1: 0xf7e34c9a, Data2: 0x42e8, Data3: 0x4714, Data4: [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	mfMTFrameSize              = windows.GUID{Data1: 0x1652c33d, Data2: 0xd6b2, Data3: 0x4012, Data4: [8]byte{0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}}
	mfMTPixelAspectRatio       = windows.GUID{Data1: 0xc6376a1e, Data2: 0x8d0a, Data3: 0x4027, Data4: [8]byte{0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6}}
	mfMTMinimumDisplayAperture = windows.GUID{Data1: 0xd7388766, Data2: 0x18fe, Data3: 0x48c6, Data4: [8]byte{0xa1, 0x77, 0xee, 0x89, 0x48, 0x67, 0xc8, 0xc4}}
	mfMTDefaultStride          = windows.GUID{Data1: 0x644b4e48, Data2: 0x1e02, Data3: 0x4516, Data4: [8]byte{0xb0, 0xeb, 0xc0, 0x1c, 0xa9, 0xd4, 0x9a, 0xc6}}
	mfMTInterlaceMode          = windows.GUID{Data1: 0xe2724bb8, Data2: 0xe676, Data3: 0x4806, Data4: [8]byte{0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd}}
	mfMTFrameRate              = windows.GUID{Data1: 0xc459a2e8, Data2: 0x3d2c, Data3: 0x4e44, Data4: [8]byte{0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}}
	mfSampleInterlaced         = windows.GUID{Data1: 0xb1d5830a, Data2: 0xdeb8, Data3: 0x40e3, Data4: [8]byte{0x90, 0xfa, 0x38, 0x99, 0x43, 0x71, 0x64, 0x61}}
	mfMediaTypeVideo           = windows.GUID{Data1: 0x73646976, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	mfVideoFormatRGB32         = windows.GUID{Data1: 0x00000016, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}} // D3DFMT_X8R8G8B8
	mfPDDuration               = windows.GUID{Data1: 0x6c990d33, Data2: 0xbb8e, Data3: 0x477a, Data4: [8]byte{0x85, 0x98, 0x0d, 0x5d, 0x96, 0xfc, 0xd8, 0x8a}}
	iidIMF2DBuffer             = windows.GUID{Data1: 0x7dc9d5f9, Data2: 0x9ed9, Data3: 0x44ec, Data4: [8]byte{0x9b, 0xbf, 0x06, 0x00, 0xbb, 0x58, 0x9f, 0xbb}}
)

const (
	mfVersion     = 0x0002<<16 | 0x0070 // MF_VERSION: MF_SDK_VERSION<<16 | MF_API_VERSION
	mfStartupLite = 1                   // MFSTARTUP_LITE: no sockets
	coinitMTA     = 0                   // COINIT_MULTITHREADED

	// Stream indexes (MF_SOURCE_READER_CONSTANTS).
	mfReaderAllStreams      = 0xfffffffe
	mfReaderFirstVideoStrm  = 0xfffffffc
	mfReaderMediaSource     = 0xffffffff
	mfReaderFlagError       = 0x1   // MF_SOURCE_READERF_ERROR
	mfReaderFlagEndOfStream = 0x2   // MF_SOURCE_READERF_ENDOFSTREAM
	mfReaderFlagNativeType  = 0x10  // MF_SOURCE_READERF_NATIVEMEDIATYPECHANGED
	mfReaderFlagCurrentType = 0x20  // MF_SOURCE_READERF_CURRENTMEDIATYPECHANGED
	mfReaderFlagStreamTick  = 0x100 // MF_SOURCE_READERF_STREAMTICK

	vtI8  = 20
	vtUI8 = 21

	mfMaxSide = 16384 // a bigger frame size is taken as nonsense
)

// HRESULTs (mferror.h, winerror.h).
const (
	mfEInvalidStreamNumber   = 0xc00d36b3
	mfEInvalidMediaType      = 0xc00d36b4
	mfEInvalidType           = 0xc00d36bd
	mfEInvalidFileFormat     = 0xc00d36be
	mfEUnsupportedScheme     = 0xc00d36c3
	mfEUnsupportedByteStream = 0xc00d36c4
	mfEDRMUnsupported        = 0xc00d3700
	mfEUnsupportedFormat     = 0xc00d3e98
	mfETopoCodecNotFound     = 0xc00d5212
	mfETopoCannotConnect     = 0xc00d5213
	mfETopoUnsupported       = 0xc00d5214
	mfEUnsupportedProtection = 0xc00d7186
	facilityWin32Mask        = 0xffff0000
	facilityWin32            = 0x80070000
)

// Method indexes in the COM vtables (checked against the mingw-w64
// headers' Vtbl structs). Every interface starts with
// IUnknown: QueryInterface 0, AddRef 1, Release 2.
const (
	mQueryInterface = 0
	mRelease        = 2

	// IMFAttributes (mfobjects.h), and IMFMediaType, which extends it.
	mGetUINT32 = 7 // GetItem 3, GetItemType 4, CompareItem 5, Compare 6, GetUINT32 7
	mGetUINT64 = 8
	mGetGUID   = 10 // GetDouble 9, GetGUID 10
	mGetBlob   = 15 // GetStringLength 11, GetString 12, GetAllocatedString 13, GetBlobSize 14, GetBlob 15
	mSetUINT32 = 21 // GetAllocatedBlob 16, GetUnknown 17, SetItem 18, DeleteItem 19, DeleteAllItems 20, SetUINT32 21
	mSetUINT64 = 22
	mSetGUID   = 24 // SetDouble 23, SetGUID 24

	// IMFSample (mfobjects.h): IMFAttributes 3–32, then GetSampleFlags 33,
	// SetSampleFlags 34, GetSampleTime 35, SetSampleTime 36,
	// GetSampleDuration 37, SetSampleDuration 38, GetBufferCount 39,
	// GetBufferByIndex 40, ConvertToContiguousBuffer 41.
	mGetSampleDuration         = 37
	mConvertToContiguousBuffer = 41

	// IMFMediaBuffer (mfobjects.h).
	mLock   = 3
	mUnlock = 4

	// IMF2DBuffer (mfobjects.h).
	mLock2D              = 3
	mUnlock2D            = 4
	mGetContiguousLength = 7 // GetScanline0AndPitch 5, IsContiguousFormat 6, GetContiguousLength 7

	// IMFSourceReader (mfreadwrite.h).
	mSetStreamSelection       = 4 // GetStreamSelection 3
	mGetNativeMediaType       = 5
	mGetCurrentMediaType      = 6
	mSetCurrentMediaType      = 7
	mSetCurrentPosition       = 8
	mReadSample               = 9
	mGetPresentationAttribute = 12 // Flush 10, GetServiceForStream 11
)

// mfCOM is a COM interface pointer.
type mfCOM struct{ p unsafe.Pointer }

func (c mfCOM) ok() bool { return c.p != nil }

// call invokes method idx of the interface and returns the HRESULT.
//
// Out-parameters are passed as uintptr(unsafe.Pointer(&v)); uintptrescapes
// moves such variables to the heap and keeps them alive for the call, so a
// stack that grows on the way can't leave Windows writing into the old
// one (as for LazyProc.Call); noinline keeps the directive in effect.
//
//go:uintptrescapes
//go:noinline
func (c mfCOM) call(idx int, args ...uintptr) int32 {
	vtbl := *(*unsafe.Pointer)(c.p)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(c.p)}, args...)...)
	return int32(r)
}

func (c *mfCOM) release() {
	if c.p != nil {
		c.call(mRelease)
		c.p = nil
	}
}

// mfPropVariant is a PROPVARIANT holding a 64-bit number (VT_I8 or
// VT_UI8): 24 bytes on 64-bit Windows, the number at offset 8.
type mfPropVariant struct {
	vt  uint16
	_   [3]uint16
	val uint64
	_   uint64
}

// mfVideoArea is an MFVideoArea: an MFOffset (fraction, whole) for x and
// y, then a SIZE.
type mfVideoArea struct {
	xFract uint16
	x      int16
	yFract uint16
	y      int16
	cx, cy int32
}

// mfError is an error in plain words; errors.Is sees err.
type mfError struct {
	msg string
	err error
}

func (e *mfError) Error() string { return e.msg }
func (e *mfError) Unwrap() error { return e.err }

var errMFClosed = errors.New("the video was closed")

// mfOpenError says why a video can't be opened, given the HRESULT of the
// call that failed.
func mfOpenError(name string, hr int32) error {
	switch uint32(hr) {
	case mfEUnsupportedByteStream, mfEInvalidMediaType, mfEInvalidType, mfEUnsupportedFormat,
		mfETopoCodecNotFound, mfETopoCannotConnect, mfETopoUnsupported:
		return &mfError{name + " can't be played: Windows has no decoder for it (install the HEVC or VP9 extension from the Microsoft Store, or convert it to MP4)", ErrUnsupported}
	case mfEInvalidFileFormat:
		return &mfError{name + " can't be played: it isn't a video Windows can read, or it is damaged", ErrUnsupported}
	case mfEInvalidStreamNumber:
		return &mfError{name + " can't be played: there is no video in it", ErrUnsupported}
	case mfEDRMUnsupported, mfEUnsupportedProtection:
		return &mfError{name + " can't be played: it is copy-protected", ErrUnsupported}
	case mfEUnsupportedScheme:
		return &mfError{name + " can't be played: Windows can't open a video from that place", ErrUnsupported}
	}
	if uint32(hr)&facilityWin32Mask == facilityWin32 { // a Windows error: file not found, access denied…
		e := syscall.Errno(uint32(hr) & 0xffff)
		return &mfError{fmt.Sprintf("%s can't be opened: %v", name, e), e}
	}
	return &mfError{fmt.Sprintf("%s can't be played (Windows Media Foundation error 0x%08X)", name, uint32(hr)), ErrUnsupported}
}

// mfReadError says why the next frame couldn't be read.
func mfReadError(name string, hr int32) error {
	return fmt.Errorf("%s stopped playing: Windows couldn't decode it (error 0x%08X)", name, uint32(hr))
}

var (
	mfOnce sync.Once
	mfErr  error
)

// mfStart starts Media Foundation once for the whole process; it is never
// shut down.
func mfStart() error {
	mfOnce.Do(func() {
		for _, p := range []*windows.LazyProc{procMFStartup, procMFCreateAttributes, procMFCreateMediaType, procMFCreateSourceReaderFromURL} {
			if p.Find() != nil {
				//lint:ignore ST1005 a sentence shown to the user; "Windows" is a name
				mfErr = errors.New("Windows Media Foundation isn't installed (on Windows N editions, add the Media Feature Pack)")
				return
			}
		}
		if hr, _, _ := procMFStartup.Call(mfVersion, mfStartupLite); int32(hr) < 0 {
			//lint:ignore ST1005 a sentence shown to the user; "Windows" is a name
			mfErr = fmt.Errorf("Windows Media Foundation didn't start (error 0x%08X)", uint32(hr))
		}
	})
	return mfErr
}

// mfDecoder is a Decoder whose Media Foundation calls run on a goroutine
// of its own (mfWorker): each method sends that goroutine a function and
// waits for it.
type mfDecoder struct {
	name    string
	w, h    int
	dur     time.Duration
	st      *mfReader
	reqs    chan func()
	reply   chan error
	done    chan struct{}
	cleanup runtime.Cleanup
	closed  bool
}

// mfOptions are how a reader is made (tests try others: see
// TestNativeWebMDiagnose).
type mfOptions struct {
	processing []*windows.GUID // the video processing to try, in turn
	trace      func(format string, args ...any)
	hardware   bool  // decode on the graphics card first (native_windows_d3d.go)
	minGap     int64 // in 100 ns: frames closer than this to the last one given are skipped
}

func openNative(path string, o Options) (Decoder, error) {
	maxW, maxH := o.MaxW, o.MaxH
	// The advanced processing, which can resize, or else the basic one
	// (scaled here). Not for WebM: Windows' WebM reader gets the frame
	// rate wrong (5 fps for a 10 fps clip) and the advanced processing
	// converts to that rate, dropping every other frame. The basic
	// processing passes on every frame, at its own time.
	opts := mfOptions{processing: []*windows.GUID{&mfReaderAdvancedVideoProcessing, &mfReaderVideoProcessing}}
	if strings.EqualFold(filepath.Ext(path), ".webm") {
		opts.processing = opts.processing[1:]
	}
	// On the graphics card, only the advanced processing works (the basic
	// one runs on the processor), so not for WebM either.
	opts.hardware = o.Hardware && len(opts.processing) == 2
	opts.minGap = int64(o.MinGap / 100)
	return openNativeWith(path, maxW, maxH, opts)
}

func openNativeWith(path string, maxW, maxH int, opts mfOptions) (Decoder, error) {
	name := filepath.Base(path)
	fi, err := os.Stat(path)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return nil, &mfError{fmt.Sprintf("%s can't be opened: %v", name, pe.Err), err}
		}
		return nil, err
	}
	if fi.IsDir() {
		return nil, &mfError{name + " is a folder, not a video", ErrUnsupported}
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	url, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &mfError{name + " can't be played: its name has a NUL character", ErrUnsupported}
	}

	d := &mfDecoder{
		name:  name,
		st:    &mfReader{name: name, opts: opts},
		reqs:  make(chan func()),
		reply: make(chan error, 1),
		done:  make(chan struct{}),
	}
	go mfWorker(d.reqs, d.done, d.st)
	if err := d.do(func() error { return d.st.open(url, maxW, maxH) }); err != nil {
		d.stop()
		return nil, err
	}
	d.w, d.h, d.dur = d.st.w, d.st.h, d.st.dur
	// A decoder dropped without Close still ends its thread and reader.
	// The cleanup holds only the channel, not d.
	d.cleanup = runtime.AddCleanup(d, func(reqs chan func()) { close(reqs) }, d.reqs)
	return d, nil
}

// mfWorker runs the functions sent on reqs, all on one OS thread with COM
// started on it, until reqs is closed; then it releases the reader.
func mfWorker(reqs <-chan func(), done chan<- struct{}, st *mfReader) {
	// Never unlocked: the thread ends with this goroutine, so it is never
	// handed to other goroutines with COM state on it.
	runtime.LockOSThread()
	hr, _, _ := procMFCoInitializeEx.Call(0, coinitMTA)
	// S_OK and S_FALSE (already initialised) must be balanced by
	// CoUninitialize; RPC_E_CHANGED_MODE (a single-threaded apartment
	// already) must not, and Media Foundation still works there.
	inited := int32(hr) >= 0
	for f := range reqs {
		f()
	}
	st.release()
	if inited {
		windows.CoUninitialize()
	}
	close(done)
}

// do runs f on the decoder's thread and returns its error.
func (d *mfDecoder) do(f func() error) error {
	d.reqs <- func() { d.reply <- f() }
	return <-d.reply
}

// stop ends the worker, which releases the reader, and waits for it.
func (d *mfDecoder) stop() {
	close(d.reqs)
	<-d.done
}

func (d *mfDecoder) Next(dst *image.RGBA) (*image.RGBA, time.Duration, error) {
	if d.closed {
		return dst, 0, errMFClosed
	}
	var out *image.RGBA
	var at time.Duration
	err := d.do(func() error {
		var err error
		out, at, err = d.st.next(dst)
		return err
	})
	return out, at, err
}

func (d *mfDecoder) Rewind() error {
	if d.closed {
		return errMFClosed
	}
	return d.do(d.st.rewind)
}

func (d *mfDecoder) Duration() time.Duration { return d.dur }

func (d *mfDecoder) Close() error {
	if d.closed {
		return nil
	}
	d.closed = true
	d.cleanup.Stop()
	d.stop()
	return nil
}

// mfReader is a Source Reader and what is known about its pictures. Only
// the decoder's worker goroutine uses it.
type mfReader struct {
	name string
	opts mfOptions
	r    mfCOM // IMFSourceReader
	w, h int   // the frames given out
	dur  time.Duration

	// How it was opened, to open it again on the processor if the graphics
	// card fails mid-video.
	url        *uint16
	maxW, maxH int
	gpu        *mfGPU // decoding on the graphics card; nil: on the processor

	// The reader gives outW×outH RGB32 pictures, rows stride bytes apart
	// (negative: bottom-up), of which crop is shown, scaled to w×h.
	outW, outH int
	stride     int
	crop       image.Rectangle
	tmp        *image.RGBA // crop before scaling, when it isn't w×h

	base     int64 // subtracted from frame times, in 100 ns (see next)
	haveBase bool
	ended    bool // the last frame was given; until Rewind

	lastTS   int64 // the last frame given, in 100 ns as Windows times it
	haveLast bool
}

func (m *mfReader) release() {
	m.r.release()
	if m.gpu != nil {
		m.gpu.release()
		m.gpu = nil
	}
}

// open makes the Source Reader, with the first video processing in
// m.opts that works.
func (m *mfReader) open(url *uint16, maxW, maxH int) error {
	if err := mfStart(); err != nil {
		return &mfError{fmt.Sprintf("%s can't be played: %v", m.name, err), ErrUnsupported}
	}
	m.url, m.maxW, m.maxH = url, maxW, maxH
	if m.opts.hardware && m.openGPU() == nil {
		return nil
	}
	return m.openCPU()
}

// openGPU makes the reader decode on the graphics card, and reads the
// first picture to be sure it works there.
func (m *mfReader) openGPU() error {
	g, err := newGPU()
	if err != nil {
		m.tracef("graphics card: %v", err)
		return err
	}
	m.gpu = g
	if _, err := m.tryOpen(m.url, &mfReaderAdvancedVideoProcessing, m.maxW, m.maxH); err != nil {
		m.tracef("graphics card: %v", err)
		m.release()
		return err
	}
	if _, _, err := m.read(nil); err != nil {
		m.tracef("graphics card: %v", err)
		m.release()
		return err
	}
	if err := m.rewind(); err != nil {
		m.release()
		return err
	}
	m.haveBase = false
	return nil
}

// openCPU makes the reader decode on the processor, with the first video
// processing in m.opts that works.
func (m *mfReader) openCPU() error {
	url, maxW, maxH := m.url, m.maxW, m.maxH
	var first error
	for _, vp := range m.opts.processing {
		retry, err := m.tryOpen(url, vp, maxW, maxH)
		if err == nil {
			return nil
		}
		m.r.release()
		if first == nil {
			first = err
		}
		if !retry {
			break
		}
	}
	return first
}

// tryOpen makes the reader with the video processing vp; retry says
// whether the other kind of processing might do better.
func (m *mfReader) tryOpen(url *uint16, vp *windows.GUID, maxW, maxH int) (retry bool, err error) {
	var ap unsafe.Pointer
	if hr, _, _ := procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&ap)), 3); int32(hr) < 0 {
		return false, mfOpenError(m.name, int32(hr))
	}
	attrs := mfCOM{ap}
	defer attrs.release()
	if hr := attrs.call(mSetUINT32, uintptr(unsafe.Pointer(vp)), 1); hr < 0 {
		return false, mfOpenError(m.name, hr)
	}
	if m.gpu != nil {
		if hr := useGPU(attrs, m.gpu); hr < 0 {
			return false, mfOpenError(m.name, hr)
		}
	}
	var rp unsafe.Pointer
	hr, _, _ := procMFCreateSourceReaderFromURL.Call(uintptr(unsafe.Pointer(url)), uintptr(attrs.p), uintptr(unsafe.Pointer(&rp)))
	if int32(hr) < 0 {
		if rp != nil {
			(&mfCOM{rp}).release()
		}
		return false, mfOpenError(m.name, int32(hr))
	}
	m.r = mfCOM{rp}

	// Pictures only: no sound, no subtitles.
	if hr := m.r.call(mSetStreamSelection, mfReaderAllStreams, 0); hr < 0 {
		return false, mfOpenError(m.name, hr)
	}
	if hr := m.r.call(mSetStreamSelection, mfReaderFirstVideoStrm, 1); hr < 0 {
		return false, mfOpenError(m.name, hr)
	}
	dw, dh, err := m.nativeSize()
	if err != nil {
		return false, err
	}
	m.w, m.h = fit(dw, dh, maxW, maxH)
	// RGB32 at the size wanted; if the reader can't resize, at its own
	// size, scaled here. Only the advanced processing resizes: the basic
	// one may take a smaller size and then crash the app, writing whole
	// pictures into the smaller buffers (seen with WebM).
	set := int32(-1)
	if vp == &mfReaderAdvancedVideoProcessing {
		set = m.setOutput(m.w, m.h)
	}
	if set < 0 {
		if set = m.setOutput(0, 0); set < 0 {
			return true, mfOpenError(m.name, set)
		}
	}
	if err := m.readOutput(); err != nil {
		return true, err
	}
	m.dur = m.duration()
	return false, nil
}

// nativeSize is the size the video is shown at: its picture's visible
// part, widened or narrowed for pixels that aren't square.
func (m *mfReader) nativeSize() (int, int, error) {
	var tp unsafe.Pointer
	if hr := m.r.call(mGetNativeMediaType, mfReaderFirstVideoStrm, 0, uintptr(unsafe.Pointer(&tp))); hr < 0 {
		if tp != nil {
			(&mfCOM{tp}).release()
		}
		return 0, 0, mfOpenError(m.name, hr)
	}
	mt := mfCOM{tp}
	defer mt.release()
	m.tracef("native type: %s", mfDescribe(mt))
	w, h, ok := mfFrameSize(mt)
	if !ok {
		return 0, 0, &mfError{m.name + " can't be played: Windows can't tell the size of its pictures", ErrUnsupported}
	}
	if a, ok := mfAperture(mt, w, h); ok {
		w, h = a.Dx(), a.Dy()
	}
	var par uint64
	if mt.call(mGetUINT64, uintptr(unsafe.Pointer(&mfMTPixelAspectRatio)), uintptr(unsafe.Pointer(&par))) >= 0 {
		num, den := float64(par>>32), float64(uint32(par))
		if num > 0 && den > 0 && num != den {
			w = min(mfMaxSide, max(1, int(math.Round(float64(w)*num/den))))
		}
	}
	return w, h, nil
}

// setOutput asks the reader for RGB32 pictures, w×h if w > 0.
func (m *mfReader) setOutput(w, h int) int32 {
	var tp unsafe.Pointer
	if hr, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&tp))); int32(hr) < 0 {
		return int32(hr)
	}
	mt := mfCOM{tp}
	defer mt.release()
	if hr := mt.call(mSetGUID, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfMediaTypeVideo))); hr < 0 {
		return hr
	}
	if hr := mt.call(mSetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&mfVideoFormatRGB32))); hr < 0 {
		return hr
	}
	if w > 0 && h > 0 {
		if hr := mt.call(mSetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(uint64(w)<<32|uint64(h))); hr < 0 {
			return hr
		}
		// Square pixels, so the picture fills w×h with no bars.
		if hr := mt.call(mSetUINT64, uintptr(unsafe.Pointer(&mfMTPixelAspectRatio)), uintptr(uint64(1)<<32|1)); hr < 0 {
			return hr
		}
	}
	return m.r.call(mSetCurrentMediaType, mfReaderFirstVideoStrm, 0, uintptr(mt.p))
}

// readOutput reads what the reader actually gives: its output type.
func (m *mfReader) readOutput() error {
	var tp unsafe.Pointer
	if hr := m.r.call(mGetCurrentMediaType, mfReaderFirstVideoStrm, uintptr(unsafe.Pointer(&tp))); hr < 0 {
		if tp != nil {
			(&mfCOM{tp}).release()
		}
		return mfOpenError(m.name, hr)
	}
	mt := mfCOM{tp}
	defer mt.release()
	m.tracef("output type: %s", mfDescribe(mt))
	var sub windows.GUID
	if hr := mt.call(mGetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub))); hr < 0 || sub != mfVideoFormatRGB32 {
		return &mfError{m.name + " can't be played: Windows gives its pictures in a format this app can't read", ErrUnsupported}
	}
	w, h, ok := mfFrameSize(mt)
	if !ok {
		return &mfError{m.name + " can't be played: Windows can't tell the size of its pictures", ErrUnsupported}
	}
	stride := w * 4
	var s uint32
	if mt.call(mGetUINT32, uintptr(unsafe.Pointer(&mfMTDefaultStride)), uintptr(unsafe.Pointer(&s))) >= 0 {
		if v := int(int32(s)); v >= w*4 || -v >= w*4 {
			stride = v
		}
	}
	crop := image.Rect(0, 0, w, h)
	if a, ok := mfAperture(mt, w, h); ok {
		crop = a
	}
	m.outW, m.outH, m.stride, m.crop = w, h, stride, crop
	return nil
}

// mfFrameSize reads MF_MT_FRAME_SIZE: width in the high 32 bits, height
// in the low.
func mfFrameSize(mt mfCOM) (int, int, bool) {
	var v uint64
	if mt.call(mGetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(unsafe.Pointer(&v))) < 0 {
		return 0, 0, false
	}
	w, h := int(v>>32), int(uint32(v))
	return w, h, w > 0 && h > 0 && w <= mfMaxSide && h <= mfMaxSide
}

// mfAperture reads MF_MT_MINIMUM_DISPLAY_APERTURE, the visible part of a
// w×h picture (a 1080p H.264 video is often decoded as 1920×1088).
func mfAperture(mt mfCOM, w, h int) (image.Rectangle, bool) {
	var a mfVideoArea
	var n uint32
	if mt.call(mGetBlob, uintptr(unsafe.Pointer(&mfMTMinimumDisplayAperture)), uintptr(unsafe.Pointer(&a)),
		unsafe.Sizeof(a), uintptr(unsafe.Pointer(&n))) < 0 || n != uint32(unsafe.Sizeof(a)) {
		return image.Rectangle{}, false
	}
	r := image.Rect(int(a.x), int(a.y), int(a.x)+int(a.cx), int(a.y)+int(a.cy))
	if r.Empty() || !r.In(image.Rect(0, 0, w, h)) {
		return image.Rectangle{}, false
	}
	return r, true
}

// duration is MF_PD_DURATION, 0 if the file doesn't say.
func (m *mfReader) duration() time.Duration {
	var pv mfPropVariant
	if m.r.call(mGetPresentationAttribute, mfReaderMediaSource, uintptr(unsafe.Pointer(&mfPDDuration)), uintptr(unsafe.Pointer(&pv))) < 0 {
		return 0
	}
	defer procMFPropVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
	if (pv.vt != vtUI8 && pv.vt != vtI8) || pv.val > math.MaxInt64/100 {
		return 0
	}
	return time.Duration(pv.val) * 100
}

func (m *mfReader) rewind() error {
	pv := mfPropVariant{vt: vtI8} // 0: the start; holds nothing to free
	if hr := m.r.call(mSetCurrentPosition, uintptr(unsafe.Pointer(&mfGUIDNull)), uintptr(unsafe.Pointer(&pv))); hr < 0 {
		return fmt.Errorf("%s can't go back to the start (error 0x%08X)", m.name, uint32(hr))
	}
	m.ended, m.haveLast = false, false
	return nil
}

// next is the next frame. Decoding on the graphics card, a failure moves
// to the processor (the card's driver may give up mid-video) and goes on
// from the frame given last.
func (m *mfReader) next(dst *image.RGBA) (*image.RGBA, time.Duration, error) {
	img, at, err := m.read(dst)
	if err == nil || errors.Is(err, io.EOF) || m.gpu == nil {
		return img, at, err
	}
	m.tracef("graphics card failed, on the processor now: %v", err)
	m.release()
	if err := m.openCPU(); err != nil {
		return dst, 0, err
	}
	if m.haveLast {
		pv := mfPropVariant{vt: vtI8, val: uint64(m.lastTS)}
		if hr := m.r.call(mSetCurrentPosition, uintptr(unsafe.Pointer(&mfGUIDNull)), uintptr(unsafe.Pointer(&pv))); hr < 0 {
			m.rewind() // from the start, then
		}
	}
	return m.read(dst)
}

// mfLateStart: a first frame later than this (1 s, in 100 ns) means the
// stream starts late, rather than a frame being left out.
const mfLateStart = 10_000_000

// read reads the next frame given out: on from the last one given, and
// no closer to it than the frame-rate cap (m.opts.minGap), so a picture
// that wouldn't be shown isn't converted.
func (m *mfReader) read(dst *image.RGBA) (*image.RGBA, time.Duration, error) {
	if m.ended {
		return dst, 0, io.EOF
	}
	// A stream may send gaps (stream ticks) and type changes before a
	// picture; give up on a reader that sends nothing else.
	for range 1000 {
		var stream, flags uint32
		var ts int64
		var sp unsafe.Pointer
		hr := m.r.call(mReadSample, mfReaderFirstVideoStrm, 0, uintptr(unsafe.Pointer(&stream)),
			uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&ts)), uintptr(unsafe.Pointer(&sp)))
		sample := mfCOM{sp}
		if m.opts.trace != nil {
			m.traceSample(sample, flags, ts)
		}
		if hr < 0 {
			sample.release()
			return dst, 0, mfReadError(m.name, hr)
		}
		if flags&mfReaderFlagError != 0 {
			sample.release()
			return dst, 0, fmt.Errorf("%s stopped playing: Windows couldn't decode it", m.name)
		}
		if flags&(mfReaderFlagCurrentType|mfReaderFlagNativeType) != 0 {
			if err := m.readOutput(); err != nil {
				sample.release()
				return dst, 0, err
			}
		}
		if !sample.ok() || flags&mfReaderFlagStreamTick != 0 {
			sample.release()
			if flags&mfReaderFlagEndOfStream != 0 {
				m.ended = true
				return dst, 0, io.EOF
			}
			continue
		}
		// Over the frame-rate cap, or before the last frame given (after
		// going back to it): skipped, unless it ends the video.
		if m.haveLast && (ts < m.lastTS || ts-m.lastTS < m.opts.minGap) && flags&mfReaderFlagEndOfStream == 0 {
			sample.release()
			continue
		}
		// A last picture that comes with the end of the stream is still
		// given; the next call gets io.EOF.
		out, err := m.copySample(sample, dst)
		sample.release()
		if err != nil {
			return dst, 0, err
		}
		m.ended = flags&mfReaderFlagEndOfStream != 0
		m.lastTS, m.haveLast = ts, true
		// Times are the video's own, so a first frame a little after 0
		// doesn't move the rest earlier. Only a stream that starts well
		// after 0 (cut from a longer recording) is brought back to 0, or
		// it would wait that long.
		if !m.haveBase {
			if ts > mfLateStart {
				m.base = ts
			}
			m.haveBase = true
		}
		return out, time.Duration(max(ts-m.base, 0)) * 100, nil
	}
	return dst, 0, fmt.Errorf("%s stopped playing: Windows sent no pictures", m.name)
}

// tracef logs to m.opts.trace, if any.
func (m *mfReader) tracef(format string, args ...any) {
	if m.opts.trace != nil {
		m.opts.trace(format, args...)
	}
}

// traceSample logs what ReadSample gave.
func (m *mfReader) traceSample(sample mfCOM, flags uint32, ts int64) {
	if !sample.ok() {
		m.tracef("no sample, flags %#x, at %v", flags, time.Duration(ts)*100)
		return
	}
	var dur int64
	var interlaced uint32 = 99 // not set
	sample.call(mGetSampleDuration, uintptr(unsafe.Pointer(&dur)))
	sample.call(mGetUINT32, uintptr(unsafe.Pointer(&mfSampleInterlaced)), uintptr(unsafe.Pointer(&interlaced)))
	m.tracef("sample at %v for %v, flags %#x, interlaced %d", time.Duration(ts)*100, time.Duration(dur)*100, flags, interlaced)
}

// mfDescribe is a media type's subtype, size, frame rate and interlace
// mode, for traces.
func mfDescribe(mt mfCOM) string {
	var sub windows.GUID
	mt.call(mGetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub)))
	var size, rate uint64
	var il uint32 = 99 // not set
	mt.call(mGetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(unsafe.Pointer(&size)))
	mt.call(mGetUINT64, uintptr(unsafe.Pointer(&mfMTFrameRate)), uintptr(unsafe.Pointer(&rate)))
	mt.call(mGetUINT32, uintptr(unsafe.Pointer(&mfMTInterlaceMode)), uintptr(unsafe.Pointer(&il)))
	return fmt.Sprintf("subtype %08x, %d×%d, %d/%d fps, interlace mode %d", sub.Data1, size>>32, uint32(size), rate>>32, uint32(rate), il)
}

// copySample copies a sample's picture into a w×h frame.
func (m *mfReader) copySample(sample mfCOM, dst *image.RGBA) (*image.RGBA, error) {
	var bp unsafe.Pointer
	if hr := sample.call(mConvertToContiguousBuffer, uintptr(unsafe.Pointer(&bp))); hr < 0 || bp == nil {
		if bp != nil {
			(&mfCOM{bp}).release()
		}
		return nil, mfReadError(m.name, hr)
	}
	buf := mfCOM{bp}
	defer buf.release()
	rowBytes := m.outW * 4

	// A 2-D buffer knows where its top row is and how far apart rows are,
	// whichever way up the picture is stored.
	var b2p unsafe.Pointer
	if buf.call(mQueryInterface, uintptr(unsafe.Pointer(&iidIMF2DBuffer)), uintptr(unsafe.Pointer(&b2p))) >= 0 && b2p != nil {
		b2 := mfCOM{b2p}
		defer b2.release()
		var n uint32
		if b2.call(mGetContiguousLength, uintptr(unsafe.Pointer(&n))) >= 0 && int(n) >= rowBytes*m.outH {
			var scan0 unsafe.Pointer
			var pitch int32
			if b2.call(mLock2D, uintptr(unsafe.Pointer(&scan0)), uintptr(unsafe.Pointer(&pitch))) >= 0 {
				var out *image.RGBA
				if p := int(pitch); scan0 != nil && (p >= rowBytes || -p >= rowBytes) {
					out = m.convert(scan0, p, dst)
				}
				b2.call(mUnlock2D)
				if out != nil {
					return out, nil
				}
			}
		}
	}

	// Otherwise the buffer is one block, rows as MF_MT_DEFAULT_STRIDE says.
	var p unsafe.Pointer
	var maxLen, cur uint32
	if hr := buf.call(mLock, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&cur))); hr < 0 {
		return nil, mfReadError(m.name, hr)
	}
	defer buf.call(mUnlock)
	stride := m.stride
	span := func(s int) int { return max(s, -s)*(m.outH-1) + rowBytes }
	if span(stride) > int(cur) && span(rowBytes) <= int(cur) {
		// Packed rows after all.
		if stride < 0 {
			stride = -rowBytes
		} else {
			stride = rowBytes
		}
	}
	if p == nil || span(stride) > int(cur) {
		return nil, fmt.Errorf("%s stopped playing: a picture from Windows is smaller than its size says", m.name)
	}
	top := p
	if stride < 0 {
		top = unsafe.Add(p, -stride*(m.outH-1)) // bottom-up: the top row is last
	}
	return m.convert(top, stride, dst), nil
}

// convert copies the crop of the outW×outH BGRX picture whose top row is at
// top, rows pitch bytes apart, into a w×h RGBA frame.
func (m *mfReader) convert(top unsafe.Pointer, pitch int, dst *image.RGBA) *image.RGBA {
	out := frame(dst, m.w, m.h)
	cw, ch := m.crop.Dx(), m.crop.Dy()
	img := out
	if cw != m.w || ch != m.h {
		if m.tmp == nil || m.tmp.Rect.Dx() != cw || m.tmp.Rect.Dy() != ch {
			m.tmp = image.NewRGBA(image.Rect(0, 0, cw, ch))
		}
		img = m.tmp
	}
	for y := range ch {
		row := unsafe.Add(top, (m.crop.Min.Y+y)*pitch+m.crop.Min.X*4)
		// A pixel at a time as one little-endian word (amd64 and arm64
		// both are): memory B, G, R, X becomes R, G, B, opaque.
		src := unsafe.Slice((*uint32)(row), cw)
		d := unsafe.Slice((*uint32)(unsafe.Pointer(&img.Pix[y*img.Stride])), cw)
		for x, v := range src {
			d[x] = 0xff000000 | v&0x0000ff00 | (v&0xff)<<16 | (v>>16)&0xff
		}
	}
	if img != out {
		xdraw.ApproxBiLinear.Scale(out, out.Bounds(), img, img.Bounds(), draw.Src, nil)
	}
	return out
}
