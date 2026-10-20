package ui

import (
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

func init() { thumbLater = func(f func()) { f() } } // see thumbLater

// newVideoUI is a test UI whose platform the test controls.
func newVideoUI(t *testing.T) (*UI, *platform.Fake) {
	t.Helper()
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fake := platform.NewFake()
	svc, err := app.New(app.Options{Store: st, Controller: fake, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	u := New(a, svc, assets.Icon, "test", nil)
	u.sound = &fakeSound{vol: map[string]float64{}}
	u.music.setPlayer(newSilentPlayer())
	// Frames aren't put on the canvas: the test driver would do it on the
	// player's goroutine, racing the test's own (the app queues it to the
	// UI thread).
	u.bg.player.show = func(func()) {}
	u.Show()
	u.w.Resize(fyne.NewSize(1200, 800))
	t.Cleanup(func() { u.bg.player.load("") })
	return u, fake
}

// testClip writes a GIF of frames frames, each shown 20 ms.
func testClip(t *testing.T, frames int) string {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: 32, Height: 18}}
	for i := 0; i < frames; i++ {
		img := image.NewPaletted(image.Rect(0, 0, 32, 18), pal)
		for p := range img.Pix {
			img.Pix[p] = uint8(i % 2)
		}
		g.Image, g.Delay = append(g.Image, img), append(g.Delay, 2)
	}
	p := filepath.Join(t.TempDir(), "clip.gif")
	f, _ := os.Create(p)
	if err := gif.EncodeAll(f, g); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func testPhoto(t *testing.T, w int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "photo.png")
	f, _ := os.Create(p)
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, 20)))
	f.Close()
	return p
}

func shown(p *videoPlayer) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.shown
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out waiting for " + what)
}

// The player loops the video and, paused, keeps the frame shown.
func TestVideoPlayerLoopsAndPauses(t *testing.T) {
	u, _ := newVideoUI(t)
	p := u.bg.player
	p.show = func(f func()) { f() }
	p.load(testClip(t, 3))
	p.play()
	waitFor(t, "a few rounds", func() bool { return shown(p) > 6 }) // 3 frames a round
	p.pause()
	n, img := shown(p), u.bg.img.Image
	time.Sleep(100 * time.Millisecond)
	if shown(p) != n || u.bg.img.Image != img || img == nil {
		t.Fatal("frames shown while paused")
	}
	p.play()
	waitFor(t, "playing again", func() bool { return shown(p) > n })
	p.load("") // unloading stops it
	if p.isPlaying() {
		t.Fatal("still playing")
	}
}

// The video plays when it is the background, follows the timer (still
// during focus, by default), and the dock button overrides that until the
// timer's next change. Hidden, or with another app full screen, nothing
// plays it; on battery only the button does.
func TestVideoBackgroundRules(t *testing.T) {
	u, fake := newVideoUI(t)
	c, p := u.video, u.bg.player
	if c.btn.Visible() {
		t.Fatal("button without a video")
	}
	if err := u.svc.SetBackgroundVideo(testClip(t, 4)); err != nil {
		t.Fatal(err)
	}
	u.applyAppearance()
	if !c.btn.Visible() || !p.isPlaying() {
		t.Fatalf("video background: button %v playing %v", c.btn.Visible(), p.isPlaying())
	}
	if u.bg.img.File != app.VideoPoster(u.svc.Settings().BackgroundVideo) {
		t.Fatal("the video's still should show until frames come")
	}
	timer := func() {
		fs := u.svc.Focus()
		c.followTimer(fs)
		c.update()
	}
	u.svc.FocusStart(0)
	timer()
	if p.isPlaying() {
		t.Fatal("still during focus")
	}
	test.Tap(c.btn) // play it anyway
	if !p.isPlaying() {
		t.Fatal("the button didn't play it")
	}
	u.svc.FocusStop("", "")
	timer() // the timer's wish changed: it decides again (idle: plays)
	if !p.isPlaying() || c.manual != nil {
		t.Fatal("idle: plays")
	}
	test.Tap(c.btn)
	if p.isPlaying() {
		t.Fatal("the button didn't pause it")
	}
	c.update() // a later check keeps the user's pause
	if p.isPlaying() {
		t.Fatal("unpaused by itself")
	}
	test.Tap(c.btn)

	fake.SetPower(true, false) // on battery
	c.manual = nil
	c.update()
	if p.isPlaying() {
		t.Fatal("plays on battery")
	}
	test.Tap(c.btn)
	if !p.isPlaying() {
		t.Fatal("the button should play it on battery")
	}
	fake.SetActivity(false, true) // a game full screen
	c.update()
	if p.isPlaying() {
		t.Fatal("plays behind a full-screen app")
	}
	fake.SetActivity(false, false)
	fake.SetPower(false, false)
	u.hide()
	if p.isPlaying() {
		t.Fatal("plays hidden")
	}
	u.Show()
	if !p.isPlaying() {
		t.Fatal("not playing again")
	}

	// The image instead: no button, nothing playing.
	u.svc.SetBackground(testPhoto(t, 30))
	u.applyAppearance()
	if c.btn.Visible() || p.isPlaying() {
		t.Fatal("image background")
	}
	if err := u.svc.ShowBackground(model.BackgroundShowVideo); err != nil {
		t.Fatal(err)
	}
	u.applyAppearance()
	if !c.btn.Visible() || !p.isPlaying() {
		t.Fatal("back to the video")
	}
}

// The button sits right after the music player, the two centred together.
func TestVideoButtonBesideTheMusicPlayer(t *testing.T) {
	u, _ := newVideoUI(t)
	u.svc.SetBackgroundVideo(testClip(t, 2))
	u.applyAppearance()
	u.dash.root.Refresh()
	bar, btn := u.dash.music.obj, u.video.btn
	bx := bar.Position().X + bar.Size().Width
	if gap := btn.Position().X - bx; gap != musicSlotGap {
		t.Fatalf("gap %v", gap)
	}
	if by := btn.Position().Y + btn.Size().Height/2; by-(bar.Position().Y+bar.Size().Height/2) > 1 {
		t.Fatal("not level with the bar")
	}
}

// Settings shows the images used before, to apply again or forget, and
// switches between image and video.
func TestBackgroundSettings(t *testing.T) {
	u, _ := newVideoUI(t)
	b := u.settings.bgs
	for i := 0; i < 3; i++ {
		u.svc.SetBackground(testPhoto(t, 30+i))
	}
	b.refresh()
	if len(b.recent.Objects) != 3 || b.showRow.Visible() {
		t.Fatalf("recent %d, show row %v", len(b.recent.Objects), b.showRow.Visible())
	}
	oldest := u.svc.Settings().RecentBackgrounds[2]
	test.Tap(deepFind[*tapArea](b.recent.Objects[2])[0])
	if u.svc.Settings().BackgroundImage != oldest {
		t.Fatal("not applied")
	}
	b.refresh()
	test.Tap(deepFind[*musicButton](b.recent.Objects[2])[0]) // forget the last one
	b.refresh()
	if len(u.svc.Settings().RecentBackgrounds) != 2 || len(b.recent.Objects) != 2 {
		t.Fatal("not forgotten")
	}
	u.svc.SetBackgroundVideo(testClip(t, 2))
	b.refresh()
	if !b.showRow.Visible() || b.show.Selected != "Video" || !b.battery.Checked {
		t.Fatalf("with a video: %v %q %v", b.showRow.Visible(), b.show.Selected, b.battery.Checked)
	}
	b.show.SetSelected("Image")
	if _, ok := u.svc.VideoShown(); ok {
		t.Fatal("still the video")
	}
	b.battery.SetChecked(false)
	if !u.svc.Settings().VideoOnBattery {
		t.Fatal("battery setting")
	}
}
