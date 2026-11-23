package ui

import (
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
	"nogame/internal/video"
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
	relaxProtection(t, st)
	svc, err := app.New(app.Options{Store: st, Controller: fake, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	testLook(t, svc)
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

// fakeClip is a video of n frames, one every 40 ms (under the frame rate
// cap, so each is shown). Before frame stallAt
// Next waits stall (once); at frame failAt it fails.
type fakeClip struct {
	mu                    sync.Mutex
	i, n, stallAt, failAt int
	stall                 time.Duration
	decoded               int
}

func (c *fakeClip) Next(dst *image.RGBA) (*image.RGBA, time.Duration, error) {
	c.mu.Lock()
	i := c.i
	stall := time.Duration(0)
	if i == c.stallAt {
		stall, c.stall = c.stall, 0
	}
	c.mu.Unlock()
	time.Sleep(stall)
	c.mu.Lock()
	defer c.mu.Unlock()
	if i == c.n {
		return dst, 0, io.EOF
	}
	if i == c.failAt {
		return dst, 0, errors.New("broken")
	}
	c.i++
	c.decoded++
	if dst == nil {
		dst = image.NewRGBA(image.Rect(0, 0, 2, 2))
	}
	return dst, time.Duration(i) * 40 * time.Millisecond, nil
}

func (c *fakeClip) Rewind() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.i = 0
	return nil
}

func (c *fakeClip) Duration() time.Duration { return time.Duration(c.n) * 40 * time.Millisecond }
func (c *fakeClip) Close() error            { return nil }

func (c *fakeClip) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.decoded
}

// playClip plays clip on u's player, returning how many times the player
// opened it.
func playClip(u *UI, clip *fakeClip) func() int {
	var mu sync.Mutex
	opens := 0
	p := u.bg.player
	p.open = func(string, video.Options) (video.Decoder, error) {
		mu.Lock()
		defer mu.Unlock()
		opens++
		return clip, nil
	}
	p.load("clip")
	p.play()
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return opens
	}
}

// Played again after a pause, the video goes on at once from where it
// stopped (it used to wait as long as it had played).
func TestVideoPlayerResumesAtOnce(t *testing.T) {
	u, _ := newVideoUI(t)
	p := u.bg.player
	playClip(u, &fakeClip{n: 10000, stallAt: -1, failAt: -1})
	waitFor(t, "a second of video", func() bool { return shown(p) >= 25 })
	p.pause()
	n := shown(p)
	p.play()
	end := time.Now().Add(250 * time.Millisecond)
	for shown(p) == n {
		if time.Now().After(end) {
			t.Fatal("no frame within 250 ms of playing again")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// After a stall (the computer slept), the video goes on from where it is
// rather than racing through the frames it missed.
func TestVideoPlayerAfterAStall(t *testing.T) {
	u, _ := newVideoUI(t)
	p := u.bg.player
	clip := &fakeClip{n: 10000, stallAt: 10, stall: 1500 * time.Millisecond, failAt: -1}
	playClip(u, clip)
	waitFor(t, "frames after the stall", func() bool { return shown(p) >= 15 })
	p.pause()
	if skipped := clip.count() - shown(p); skipped > 3 {
		t.Fatalf("%d frames decoded but not shown", skipped)
	}
}

// A video that fails while playing stops (the button can say so), and
// playing again opens it again.
func TestVideoPlayerAfterAnError(t *testing.T) {
	u, _ := newVideoUI(t)
	p := u.bg.player
	clip := &fakeClip{n: 10000, stallAt: -1, failAt: 5}
	opens := playClip(u, clip)
	waitFor(t, "the error", func() bool { return !p.isPlaying() })
	clip.mu.Lock()
	clip.failAt, clip.i = -1, 0
	clip.mu.Unlock()
	p.play()
	if !p.isPlaying() || opens() != 2 {
		t.Fatalf("playing %v, opened %d times", p.isPlaying(), opens())
	}
}

// A frame queued to be shown before the video changed (here, back to the
// image) isn't shown after.
func TestVideoPlayerQueuedFrameAfterUnload(t *testing.T) {
	u, _ := newVideoUI(t)
	p := u.bg.player
	var mu sync.Mutex
	var queued []func()
	p.show = func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		queued = append(queued, f)
	}
	playClip(u, &fakeClip{n: 10000, stallAt: -1, failAt: -1})
	waitFor(t, "frames", func() bool { return shown(p) >= 2 })
	p.load("")
	u.bg.img.File, u.bg.img.Image = "photo.jpg", nil
	mu.Lock()
	for _, f := range queued {
		f()
	}
	mu.Unlock()
	if u.bg.img.File != "photo.jpg" || u.bg.img.Image != nil {
		t.Fatal("a frame of the old video was shown")
	}
}

// With its file gone, the video can't show: no button.
func TestVideoButtonWithoutTheFile(t *testing.T) {
	u, _ := newVideoUI(t)
	if err := u.svc.SetBackgroundVideo(testClip(t, 2)); err != nil {
		t.Fatal(err)
	}
	os.Remove(u.svc.Settings().BackgroundVideo)
	u.applyAppearance()
	if u.video.btn.Visible() || u.bg.player.isPlaying() {
		t.Fatal("button for a video that isn't there")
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
	// From the gradient, without the photos No-Game comes with.
	for _, p := range u.svc.Settings().RecentBackgrounds {
		u.svc.ForgetRecentBackground(p)
	}
	u.svc.ClearBackground()
	for i := 0; i < 3; i++ {
		u.svc.SetBackground(testPhoto(t, 30+i))
	}
	b.refresh()
	if len(b.recent.Objects) != 3 || b.showRow.Visible() {
		t.Fatalf("recent %d, show row %v", len(b.recent.Objects), b.showRow.Visible())
	}
	// With no video, nothing about one but Choose video: no battery,
	// quality, graphics card or Show rows (labels and all).
	videoRows := func() (n int) {
		for _, it := range b.form.Items {
			if it.Widget == b.battery || it.Widget == b.hardware || it.Widget == b.showRow || it.Text == "Quality" || it.Text == "Show" {
				n++
			}
		}
		return n
	}
	if n := videoRows(); n != 0 {
		t.Fatalf("no video, yet %d video rows", n)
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
	if !b.showRow.Visible() || b.show.Selected != "Video" || !b.battery.Checked || videoRows() != 4 {
		t.Fatalf("with a video: %v %q %v, %d video rows", b.showRow.Visible(), b.show.Selected, b.battery.Checked, videoRows())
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

// Up to 16 images can be picked again; their thumbnails wrap onto rows.
func TestSixteenRecentBackgroundsWrap(t *testing.T) {
	u, _ := newVideoUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabAppearance)
	for i := 0; i < model.MaxRecentBackgrounds+2; i++ {
		u.svc.SetBackground(testPhoto(t, 30+i))
	}
	b := u.settings.bgs
	b.refresh()
	thumbs := b.recent.Objects
	if len(thumbs) != 16 {
		t.Fatalf("%d thumbnails", len(thumbs))
	}
	first, last := thumbs[0].Position(), thumbs[15].Position()
	if last.Y <= first.Y {
		t.Fatal("16 thumbnails wrap onto more than one row")
	}
	if right := last.X + thumbs[15].Size().Width; right > b.recent.Size().Width {
		t.Fatalf("a thumbnail sticks out: %v of %v", right, b.recent.Size().Width)
	}
}

// A photo No-Game comes with shows in the recent images from its small
// copy, made already: its own (2560 px) isn't read for it.
func TestBuiltinBackgroundThumbs(t *testing.T) {
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dir := t.TempDir()
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	u := New(a, svc, assets.Icon, "test", nil)
	for _, b := range app.BuiltinBackgrounds {
		path := filepath.Join(dir, "backgrounds", b.Copy)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		th := u.settings.bgs.makeThumb(path)
		if th == nil || th.Bounds().Dx() != 2*thumbW || th.Bounds().Dy() < 2*thumbH-1 {
			t.Fatalf("%s: thumb %v", b.File, th)
		}
	}
}

// The quality decides the frames' size and rate (and the frames over the
// rate aren't converted); the graphics card setting goes with it. Changed
// in Settings while the video plays, it opens again that way, playing on.
func TestVideoQuality(t *testing.T) {
	saver := playFor(model.Settings{VideoQuality: model.VideoQualitySaver})
	if saver.open.MaxW != 960 || saver.open.MaxH != 540 || saver.fps != 24 || saver.open.Hardware ||
		saver.open.MinGap >= time.Second/24 || saver.open.MinGap <= time.Second/30 {
		t.Fatalf("power saver: %+v", saver)
	}
	if hi := playFor(model.Settings{VideoQuality: model.VideoQualityHigh, VideoHardware: true}); hi.open.MaxW != 1920 || hi.open.MaxH != 1080 ||
		hi.fps != 60 || !hi.open.Hardware {
		t.Fatalf("high: %+v", hi)
	}
	if d := playFor(model.Settings{VideoQuality: "?"}); d.open.MaxW != app.VideoFrameW || d.fps != 30 {
		t.Fatalf("unknown is balanced: %+v", d)
	}
	if st := model.DefaultSettings(); st.VideoQuality != model.VideoQualityBalanced || !st.VideoHardware {
		t.Fatal("balanced, on the graphics card, by default")
	}

	u, _ := newVideoUI(t)
	p := u.bg.player
	var mu sync.Mutex
	var opened []video.Options
	p.open = func(path string, o video.Options) (video.Decoder, error) {
		mu.Lock()
		opened = append(opened, o)
		mu.Unlock()
		return video.OpenWith(path, o)
	}
	last := func() (video.Options, int) {
		mu.Lock()
		defer mu.Unlock()
		return opened[len(opened)-1], len(opened)
	}
	if err := u.svc.SetBackgroundVideo(testClip(t, 4)); err != nil {
		t.Fatal(err)
	}
	u.applyAppearance()
	if o, n := last(); !p.isPlaying() || n != 1 || o.MaxW != app.VideoFrameW || !o.Hardware {
		t.Fatalf("opened %d times with %+v, playing %v", n, o, p.isPlaying())
	}

	b := u.settings.bgs
	b.refresh()
	if b.quality.Disabled() || b.quality.Selected != qualityLabels[1] || !b.hardware.Checked {
		t.Fatal("Settings shows balanced, on the graphics card")
	}
	b.quality.SetSelected(qualityLabels[2])
	u.applyAppearance()
	if o, n := last(); u.svc.Settings().VideoQuality != model.VideoQualityHigh || n != 2 || o.MaxW != 1920 || !p.isPlaying() {
		t.Fatalf("high: opened %d times with %+v, playing %v", n, o, p.isPlaying())
	}
	b.hardware.SetChecked(false)
	u.applyAppearance()
	if o, n := last(); n != 3 || o.Hardware || !p.isPlaying() {
		t.Fatalf("off the graphics card: opened %d times with %+v", n, o)
	}
	u.applyAppearance() // nothing changed: not opened again
	if _, n := last(); n != 3 {
		t.Fatalf("opened again for nothing: %d", n)
	}
}

// The videos used before show by their stills, to pick again (the one
// showing ringed) or delete, after asking; up to 8.
func TestRecentVideosSettings(t *testing.T) {
	u, _ := newVideoUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabAppearance)
	b := u.settings.bgs
	b.refresh()
	if len(b.videos.Objects) != 1 || deepFind[*tapArea](b.videos.Objects[0]) != nil {
		t.Fatal("with no video, a line saying where they show")
	}
	for i := 0; i < model.MaxRecentVideos+1; i++ {
		if err := u.svc.SetBackgroundVideo(testClip(t, 2+i%2)); err != nil {
			t.Fatal(err)
		}
	}
	b.refresh()
	st := u.svc.Settings()
	if len(b.videos.Objects) != model.MaxRecentVideos || len(st.RecentVideos) != model.MaxRecentVideos {
		t.Fatalf("%d thumbnails", len(b.videos.Objects))
	}
	ringed := func(i int) bool {
		for _, r := range deepFind[*canvas.Rectangle](b.videos.Objects[i]) {
			if r.StrokeWidth > 0 && r.Visible() {
				return true
			}
		}
		return false
	}
	if !ringed(0) || ringed(1) {
		t.Fatal("the video showing is ringed")
	}
	older := st.RecentVideos[3]
	test.Tap(deepFind[*tapArea](b.videos.Objects[3])[0])
	if v, ok := u.svc.VideoShown(); !ok || v != older {
		t.Fatal("not picked")
	}
	b.refresh()
	if !ringed(0) {
		t.Fatal("the one picked comes first")
	}
	// The removed video stays to pick again.
	u.svc.RemoveBackgroundVideo()
	b.refresh()
	if len(b.videos.Objects) != model.MaxRecentVideos || ringed(0) {
		t.Fatal("removing it from the background keeps it")
	}
	test.Tap(deepFind[*musicButton](b.videos.Objects[0])[0])
	test.Tap(dialogButton(t, u, "Yes"))
	b.refresh()
	if slices.Contains(u.svc.Settings().RecentVideos, older) || len(b.videos.Objects) != model.MaxRecentVideos-1 {
		t.Fatal("not deleted")
	}
	if _, err := os.Stat(older); !os.IsNotExist(err) {
		t.Fatal("file kept")
	}
}
