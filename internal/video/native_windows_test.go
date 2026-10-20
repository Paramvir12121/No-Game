//go:build windows && (amd64 || arm64)

package video

import (
	"errors"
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
	w, h := img.Rect.Dx(), img.Rect.Dy()
	top, bottom := img.RGBAAt(w/2, h/4), img.RGBAAt(w/2, 3*h/4)
	if at < 450*time.Millisecond {
		if !isRed(top) || !isBlue(bottom) {
			t.Fatalf("frame at %v: top %v, bottom %v; want red over blue", at, top, bottom)
		}
	} else if !isBlue(top) || !isRed(bottom) {
		t.Fatalf("frame at %v: top %v, bottom %v; want blue over red", at, top, bottom)
	}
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

// playAll reads every frame, checking size, colours and times, and
// returns the times.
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
	// Windows' VP9 decoder leaves out the first frame: the rest keep their
	// own times (their colours are checked against them).
	first := time.Duration(0)
	if len(ats) == 9 && name == "clip.webm" {
		first = 100 * time.Millisecond
	} else if len(ats) != 10 {
		t.Fatalf("%d frames at %v, want 10", len(ats), ats)
	}
	if !near(ats[0], first, 30*time.Millisecond) || !near(ats[len(ats)-1], 900*time.Millisecond, 30*time.Millisecond) {
		t.Fatalf("times %v", ats)
	}
	// Still at the end, then back to the start.
	if _, _, err := d.Next(nil); !errors.Is(err, io.EOF) {
		t.Fatalf("after the end: %v", err)
	}
	if err := d.Rewind(); err != nil {
		t.Fatal(err)
	}
	if again := playAll(t, d, 128, 72); len(again) != len(ats) || !near(again[0], first, 30*time.Millisecond) {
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

func TestNativeScalesDown(t *testing.T) {
	for _, c := range []struct{ maxW, maxH, w, h int }{
		{64, 64, 64, 36},
		{45, 0, 45, 25}, // odd sizes
		{1920, 1080, 128, 72},
	} {
		d := openClip(t, "clip.mp4", c.maxW, c.maxH, false)
		ats := playAll(t, d, c.w, c.h)
		d.Close()
		if len(ats) != 10 {
			t.Fatalf("%d×%d: %d frames", c.w, c.h, len(ats))
		}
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
