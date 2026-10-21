package ui

import (
	"errors"
	"sync"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"nogame/internal/sound"
)

type fakeSound struct {
	vol     map[string]float64
	stopped int
	err     error

	mu     sync.Mutex
	cues   []sound.Cue
	levels [4]float64 // master, chimes, music, sounds
}

func (f *fakeSound) SetLevels(master, chimes, music, sounds float64) {
	f.levels = [4]float64{master, chimes, music, sounds}
}

func (f *fakeSound) Cue(c sound.Cue) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cues = append(f.cues, c)
	return nil
}

func (f *fakeSound) Set(id string, v float64) error {
	if f.err != nil && v > 0 {
		return f.err
	}
	f.vol[id] = v
	return nil
}

func (f *fakeSound) StopAll() {
	f.stopped++
	clear(f.vol)
}

func TestSoundsPanel(t *testing.T) {
	u := newTestUI(t)
	snd := &fakeSound{vol: map[string]float64{}}
	u.sound = snd
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	sp := d.sounds
	tile := func(id string) *soundTile {
		for _, t := range sp.tiles {
			if t.info.ID == id {
				return t
			}
		}
		t.Fatalf("no sound %s", id)
		return nil
	}
	if len(sp.tiles) != len(sound.Catalog) {
		t.Fatalf("%d tiles for %d sounds", len(sp.tiles), len(sound.Catalog))
	}

	// The dock shows and hides the panel like the others; it starts hidden
	// and takes free space without overlapping anything.
	var dock *dockPanel
	for _, dp := range d.panels {
		if dp.key == "sounds" {
			dock = dp
		}
	}
	if dock == nil || dock.obj.Visible() {
		t.Fatal("the sounds panel is in the dock and hidden at first")
	}
	test.Tap(dock.btn)
	if !dock.obj.Visible() {
		t.Fatal("the dock button shows the panel")
	}
	noOverlap(t, d, "sounds shown")
	// Notes too: the left column then needs a taller window (the real
	// window grows to the board's minimum size by itself).
	test.Tap(d.panels[3].btn)
	u.w.Resize(d.root.MinSize().Add(fyne.NewSize(120, 40)).Max(fyne.NewSize(1100, 760)))
	noOverlap(t, d, "sounds and notes shown")

	// Tapping a sound plays it at its volume; tapping again stops it.
	rain := tile("rain")
	test.Tap(rain.btn)
	if snd.vol["rain"] != soundDefaultVol || !rain.btn.on || sp.stop.Disabled() {
		t.Fatalf("rain at %v, on %v", snd.vol["rain"], rain.btn.on)
	}
	rain.slider.SetValue(0.3)
	if snd.vol["rain"] != 0.3 {
		t.Fatalf("the slider sets the volume: %v", snd.vol["rain"])
	}
	// Moving a silent sound's slider starts it; all the way down stops it.
	fire := tile("fire")
	fire.slider.SetValue(0.4)
	if !fire.btn.on || snd.vol["fire"] != 0.4 {
		t.Fatal("moving the slider starts the sound")
	}
	fire.slider.SetValue(0)
	if fire.btn.on || snd.vol["fire"] != 0 {
		t.Fatal("the slider at zero stops the sound")
	}
	test.Tap(fire.btn) // back on at an audible volume
	if !fire.btn.on || snd.vol["fire"] != soundDefaultVol {
		t.Fatalf("fire back at %v", snd.vol["fire"])
	}
	test.Tap(sp.stop)
	if snd.stopped != 1 || rain.btn.on || fire.btn.on || !sp.stop.Disabled() {
		t.Fatal("Stop all stops every sound")
	}

	// Without an audio device the sound stays off and the error is shown.
	snd.err = errors.New("no audio device")
	test.Tap(rain.btn)
	if rain.btn.on {
		t.Fatal("a sound that can't play stays off")
	}

	// Volumes are remembered; nothing plays by itself in a new window.
	rain.slider.OnChangeEnded(0.3)
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	for _, t2 := range u2.dash.sounds.tiles {
		if t2.info.ID == "rain" && t2.slider.Value != 0.3 {
			t.Fatalf("rain volume %v after restart", t2.slider.Value)
		}
		if t2.btn.on {
			t.Fatalf("%s plays by itself", t2.info.ID)
		}
	}
}

// Settings → Volume sets the player's levels: master at half at first,
// heard as a slider moves and saved when it's let go.
func TestVolumeSettings(t *testing.T) {
	u := newTestUI(t)
	snd := &fakeSound{vol: map[string]float64{}}
	u.sound = snd
	v := u.settings.volume
	if got := v.rows[0].slider.Value; got != 50 || v.rows[0].value.Text != "50%" {
		t.Fatalf("master starts at %v (%q)", got, v.rows[0].value.Text)
	}
	music := v.rows[2].slider
	music.OnChanged(40)
	if snd.levels != [4]float64{0.5, 1, 0.4, 1} {
		t.Fatalf("levels while dragging: %v", snd.levels)
	}
	if u.svc.Settings().VolumeMusic != 100 {
		t.Fatal("saved before the slider was let go")
	}
	music.OnChangeEnded(40)
	if u.svc.Settings().VolumeMusic != 40 || snd.levels[2] != 0.4 {
		t.Fatalf("after letting go: %d, %v", u.svc.Settings().VolumeMusic, snd.levels)
	}
}
