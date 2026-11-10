package ui

import (
	"os"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// keepScaleEnv puts FYNE_SCALE back as it was after the test (the scale is
// the process's, as Fyne reads it).
func keepScaleEnv(t *testing.T) {
	t.Helper()
	was, had := os.LookupEnv(scaleEnv)
	t.Cleanup(func() {
		if had {
			os.Setenv(scaleEnv, was)
		} else {
			os.Unsetenv(scaleEnv)
		}
	})
}

// Scale is a slider in Settings → Appearance from 50 % to 200 % in steps
// of 25, at 150 % (the standard size) to begin with. Its value shows as it
// is dragged; let go, it is saved and the window drawn at it: FYNE_SCALE
// is the setting over the standard size, and as the app was started at
// the standard size.
func TestScaleSlider(t *testing.T) {
	keepScaleEnv(t)
	u := newTestUI(t)
	u.Show()
	u.showPage(pageSettings)
	p := u.settings
	if p.scale.Min != 50 || p.scale.Max != 200 || p.scale.Step != 25 || p.scale.Value != 150 || p.scaleLbl.Text != "150%" {
		t.Fatalf("slider %v–%v by %v at %v (%q)", p.scale.Min, p.scale.Max, p.scale.Step, p.scale.Value, p.scaleLbl.Text)
	}
	p.scale.Value = 100 // dragged there, not let go yet
	p.scale.OnChanged(100)
	if p.scaleLbl.Text != "100%" || u.svc.Settings().UIScale != 150 {
		t.Fatalf("dragged to 100: shows %q, saved %d", p.scaleLbl.Text, u.svc.Settings().UIScale)
	}
	p.scale.OnChangeEnded(100)
	if u.svc.Settings().UIScale != 100 || u.scalePct != 100 || os.Getenv(scaleEnv) != "0.6667" {
		t.Fatalf("let go at 100: saved %d, drawn at %d, FYNE_SCALE %q", u.svc.Settings().UIScale, u.scalePct, os.Getenv(scaleEnv))
	}
	p.scale.SetValue(200) // as the arrow keys do: applied at once
	if os.Getenv(scaleEnv) != "1.3333" {
		t.Fatalf("200: FYNE_SCALE %q", os.Getenv(scaleEnv))
	}
	p.scale.SetValue(150)
	if v, set := os.LookupEnv(scaleEnv); u.scalePct != 150 || set != scaleEnvHad || v != scaleEnvStart {
		t.Fatalf("back to 150: FYNE_SCALE %q (set %v)", v, set)
	}
}

// The window stays as big on the screen at another scale: its size in
// Fyne's units goes the other way.
func TestSameOnScreen(t *testing.T) {
	if got := sameOnScreen(fyne.NewSize(1100, 760), 1.5, 1); got != fyne.NewSize(1650, 1140) {
		t.Fatalf("1.5 to 1: %v", got)
	}
	if got := sameOnScreen(fyne.NewSize(1100, 760), 1, 2); got != fyne.NewSize(550, 380) {
		t.Fatalf("1 to 2: %v", got)
	}
	if got := sameOnScreen(fyne.NewSize(1100, 760), 0, 2); got != fyne.NewSize(1100, 760) {
		t.Fatalf("no scale yet: %v", got)
	}
}

// Started with a Scale saved, the window is drawn at it from the start and
// opens as big on the screen as at the standard size.
func TestWindowOpensAtTheScale(t *testing.T) {
	keepScaleEnv(t)
	a := test.NewTempApp(t)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st, _ := db.Settings()
	st.UIScale = 100
	if err := db.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	svc, err := app.New(app.Options{Store: db, Controller: platform.NewFake(), DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	u := New(a, svc, assets.Icon, "test", nil)
	if os.Getenv(scaleEnv) != "0.6667" || u.scalePct != 100 {
		t.Fatalf("FYNE_SCALE %q, drawn at %d", os.Getenv(scaleEnv), u.scalePct)
	}
	if got := u.w.Canvas().Size(); got.Width < 1649 || got.Width > 1651 || got.Height < 1139 || got.Height > 1141 {
		t.Fatalf("window %v, want 1650×1140 (1100×760 at 150%%)", got)
	}
}

// With Settings' sliders focused, Esc still closes Settings (Fyne's
// slider would keep the key).
func TestEscClosesSettingsFromASlider(t *testing.T) {
	keepScaleEnv(t)
	u := newTestUI(t)
	u.Show()
	u.showPage(pageTasks)
	for _, s := range []*keySlider{u.settings.scale, u.settings.dim} {
		u.showPage(pageSettings)
		u.w.Canvas().Focus(s)
		s.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
		if u.sheet.visible() || u.current != pageTasks {
			t.Fatalf("Esc on a focused slider: page %d, panel %v", u.current, u.sheet.visible())
		}
	}
}
