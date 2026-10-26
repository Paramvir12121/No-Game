//go:build windows && (amd64 || arm64)

package video

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The clips in testdata are 128×72, 10 frames a second for 1 s: for the
// first half second the top half is red and the bottom half blue, then
// the other way round. Made with ffmpeg (H.264 baseline in MP4, WMV2 in
// ASF, VP9 in WebM).

func isRed(c color.RGBA) bool  { return c.R > 180 && c.G < 80 && c.B < 80 && c.A == 255 }
func isBlue(c color.RGBA) bool { return c.B > 180 && c.R < 80 && c.G < 80 && c.A == 255 }

func near(a, b, tol time.Duration) bool { return a-b <= tol && b-a <= tol }

// checkColours checks that a frame shown at time at has the clip's
// colours, which also shows it is the right way up.
func checkColours(t *testing.T, img *image.RGBA, at time.Duration) {
	t.Helper()
	if second, err := half(img); err != nil {
		t.Fatalf("frame at %v: %v", at, err)
	} else if second != (at >= switchAt) {
		t.Fatalf("frame at %v is from the wrong half", at)
	}
}

// switchAt is when the clips' colours swap.
const switchAt = 500 * time.Millisecond

// half tells which half of a clip a frame is from: false, red over blue;
// true, blue over red. Anything else (upside down is still one of these,
// but a garbled or grey picture isn't) is an error.
func half(img *image.RGBA) (bool, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	top, bottom := img.RGBAAt(w/2, h/4), img.RGBAAt(w/2, 3*h/4)
	switch {
	case isRed(top) && isBlue(bottom):
		return false, nil
	case isBlue(top) && isRed(bottom):
		return true, nil
	}
	return false, fmt.Errorf("top %v, bottom %v: neither red over blue nor blue over red", top, bottom)
}

// openClip opens a test clip, skipping the test if this Windows has no
// decoder for it (VP9 comes from a Store extension).
func openClip(t *testing.T, name string, maxW, maxH int, optional bool) Decoder {
	t.Helper()
	d, err := Open(filepath.Join("testdata", name), maxW, maxH)
	if optional && errors.Is(err, ErrUnsupported) {
		t.Skipf("%v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// playAll reads every frame, checking size, colours, order and times,
// and returns the times.
func playAll(t *testing.T, d Decoder, w, h int) []time.Duration {
	t.Helper()
	var buf *image.RGBA
	var ats []time.Duration
	for {
		img, at, err := d.Next(buf)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if img.Rect != image.Rect(0, 0, w, h) {
			t.Fatalf("frame %v, want %d×%d", img.Rect, w, h)
		}
		if buf != nil && img != buf {
			t.Fatal("the buffer given wasn't reused")
		}
		if len(ats) > 0 && at <= ats[len(ats)-1] {
			t.Fatalf("frame time %v after %v", at, ats[len(ats)-1])
		}
		checkColours(t, img, at)
		buf = img
		ats = append(ats, at)
		if len(ats) > 100 {
			t.Fatal("no end")
		}
	}
	return ats
}

func checkClip(t *testing.T, name string, optional bool) {
	d := openClip(t, name, 0, 0, optional)
	defer d.Close()
	if dur := d.Duration(); !near(dur, time.Second, 100*time.Millisecond) {
		t.Errorf("duration %v, want about 1s", dur)
	}
	ats := playAll(t, d, 128, 72)
	t.Logf("frame times %v", ats)
	if len(ats) != 10 {
		t.Fatalf("%d frames at %v, want 10", len(ats), ats)
	}
	for i, at := range ats {
		if want := time.Duration(i) * 100 * time.Millisecond; !near(at, want, 30*time.Millisecond) {
			t.Fatalf("frame %d at %v, want %v: %v", i, at, want, ats)
		}
	}
	// Still at the end, then back to the start.
	if _, _, err := d.Next(nil); !errors.Is(err, io.EOF) {
		t.Fatalf("after the end: %v", err)
	}
	if err := d.Rewind(); err != nil {
		t.Fatal(err)
	}
	if again := playAll(t, d, 128, 72); len(again) != len(ats) || !near(again[0], 0, 30*time.Millisecond) {
		t.Fatalf("after rewind: %v", again)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, _, err := d.Next(nil); err == nil {
		t.Fatal("Next after Close")
	}
}

func TestNativeMP4(t *testing.T)  { checkClip(t, "clip.mp4", false) }
func TestNativeWMV(t *testing.T)  { checkClip(t, "clip.wmv", false) }
func TestNativeWebM(t *testing.T) { checkClip(t, "clip.webm", true) }

// TestNativeWebMDiagnose logs how the WebM clip decodes with each kind of
// video processing, to see where frames go missing:
//
//	go test ./internal/video/ -run WebMDiagnose -v
//
// It fails nothing.
func TestNativeWebMDiagnose(t *testing.T) {
	path := filepath.Join("testdata", "clip.webm")
	for _, vp := range []struct {
		name string
		g    *windows.GUID
	}{{"advanced", &mfReaderAdvancedVideoProcessing}, {"basic", &mfReaderVideoProcessing}} {
		var trace []string
		opts := mfOptions{processing: []*windows.GUID{vp.g},
			trace: func(f string, a ...any) { trace = append(trace, fmt.Sprintf(f, a...)) }}
		d, err := openNativeWith(path, 0, 0, opts)
		if err != nil {
			t.Logf("%s: %v\n  %s", vp.name, err, strings.Join(trace, "\n  "))
			continue
		}
		var frames []string
		for len(frames) < 100 {
			img, at, err := d.Next(nil)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				frames = append(frames, err.Error())
				break
			}
			frames = append(frames, fmt.Sprintf("%v %s", at, describe(img)))
		}
		d.Close()
		t.Logf("%s: %d frames\n  %s\n  frames: %s", vp.name, len(frames),
			strings.Join(trace, "\n  "), strings.Join(frames, ", "))
	}
}

// describe is which half of the clip a frame is from, and whether
// neighbouring rows differ (two pictures woven together).
func describe(img *image.RGBA) string {
	s := "neither"
	if second, err := half(img); err == nil {
		s = map[bool]string{false: "red/blue", true: "blue/red"}[second]
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for _, y := range []int{h / 4, 3 * h / 4} {
		if isRed(img.RGBAAt(w/2, y)) != isRed(img.RGBAAt(w/2, y+1)) {
			return s + " (rows differ)"
		}
	}
	return s
}

func TestNativeScalesDown(t *testing.T) {
	for _, c := range []struct {
		clip             string
		maxW, maxH, w, h int
	}{
		{"clip.mp4", 64, 64, 64, 36},
		{"clip.mp4", 45, 0, 45, 25}, // odd sizes
		{"clip.mp4", 1920, 1080, 128, 72},
		{"clip.webm", 64, 64, 64, 36}, // scaled here, not by Windows
	} {
		t.Run(fmt.Sprintf("%s %d×%d", c.clip, c.w, c.h), func(t *testing.T) {
			d := openClip(t, c.clip, c.maxW, c.maxH, c.clip == "clip.webm")
			ats := playAll(t, d, c.w, c.h)
			d.Close()
			if len(ats) != 10 {
				t.Fatalf("%d frames", len(ats))
			}
		})
	}
	img, err := Poster(filepath.Join("testdata", "clip.mp4"), 1280, 720)
	if err != nil || img.Rect.Dx() != 128 || img.Rect.Dy() != 72 { // never scaled up
		t.Fatalf("poster %v %v", img, err)
	}
	checkColours(t, img, 0)
}

// A decoder is used by one goroutine at a time, but not always the same
// one.
func TestNativeFromManyGoroutines(t *testing.T) {
	d := openClip(t, "clip.mp4", 0, 0, false)
	defer d.Close()
	for round := range 2 {
		n := 0
		for {
			var img *image.RGBA
			var at time.Duration
			var err error
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				img, at, err = d.Next(nil)
			}()
			wg.Wait()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			checkColours(t, img, at)
			n++
		}
		if n != 10 {
			t.Fatalf("round %d: %d frames", round, n)
		}
		done := make(chan error)
		go func() { done <- d.Rewind() }()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestNativeUnsupported(t *testing.T) {
	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.mp4")
	if err := os.WriteFile(junk, []byte(strings.Repeat("not a video ", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Open(junk, 100, 100)
	if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "junk.mp4") {
		t.Fatalf("junk: %v", err)
	}
	if strings.Contains(err.Error(), dir) {
		t.Fatalf("the error has the whole path: %v", err)
	}
	_, err = Open(filepath.Join(dir, "missing.mp4"), 100, 100)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "missing.mp4") {
		t.Fatalf("missing: %v", err)
	}
}

// On the graphics card (or, where there is none to decode with, as on a
// virtual machine, on the processor after trying): the same frames,
// colours and times, scaled down there too, and again after rewinding.
func TestNativeOnTheGraphicsCard(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
	}{{"clip.mp4", 128, 72}, {"clip.mp4", 64, 36}, {"clip.wmv", 128, 72}} {
		d, err := OpenWith(filepath.Join("testdata", c.name), Options{MaxW: c.w, MaxH: c.h, Hardware: true})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var gpu bool
		d.(*mfDecoder).do(func() error { gpu = d.(*mfDecoder).st.gpu != nil; return nil })
		ats := playAll(t, d, c.w, c.h)
		t.Logf("%s at %d×%d: on the graphics card %v, frames at %v", c.name, c.w, c.h, gpu, ats)
		if len(ats) != 10 {
			t.Fatalf("%s: %d frames, want 10", c.name, len(ats))
		}
		if err := d.Rewind(); err != nil {
			t.Fatal(err)
		}
		if again := playAll(t, d, c.w, c.h); len(again) != 10 || !near(again[0], 0, 30*time.Millisecond) {
			t.Fatalf("%s after rewind: %v", c.name, again)
		}
		d.Close()
	}
}

// A frame-rate cap (MinGap) skips the frames over it before they are
// converted: the 10 fps clip at most every 150 ms gives every other frame.
func TestNativeFrameRateCap(t *testing.T) {
	for _, hw := range []bool{false, true} {
		d, err := OpenWith(filepath.Join("testdata", "clip.mp4"), Options{MinGap: 150 * time.Millisecond, Hardware: hw})
		if err != nil {
			t.Fatal(err)
		}
		for round := 0; round < 2; round++ {
			ats := playAll(t, d, 128, 72)
			// The last frame is given whatever the cap if Windows sends the
			// end of the video with it.
			n := len(ats)
			if n == 6 && near(ats[5], 900*time.Millisecond, 30*time.Millisecond) {
				n = 5
			}
			if n != 5 || !near(ats[0], 0, 30*time.Millisecond) {
				t.Fatalf("hardware %v, round %d: frames at %v, want 5 from 0", hw, round, ats)
			}
			for i := 1; i < n; i++ {
				if ats[i]-ats[i-1] < 150*time.Millisecond {
					t.Fatalf("hardware %v: frames %v and %v closer than the cap", hw, ats[i-1], ats[i])
				}
			}
			if err := d.Rewind(); err != nil {
				t.Fatal(err)
			}
		}
		d.Close()
	}
}
