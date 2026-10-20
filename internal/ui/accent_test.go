package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/colors"
	"nogame/internal/model"
)

// The violet default draws exactly as before the accent could change.
func TestAccentDefaultIsTheDesign(t *testing.T) {
	u, _ := newVideoUI(t)
	if u.svc.Settings().AccentColor != model.DefaultAccent {
		t.Fatal("default")
	}
	u.a.Settings().SetTheme(appTheme{mode: model.ThemeDark})
	if got := panelFill(); got != (color.NRGBA{R: 26, G: 18, B: 36, A: 0xbc}) {
		t.Fatalf("dark glass %v", got)
	}
	if got := theme.Color(theme.ColorNamePrimary); got != hex(0x7653bf) {
		t.Fatalf("primary %v", got)
	}
	if got := theme.Color(theme.ColorNameForegroundOnPrimary); got != (color.NRGBA{0xff, 0xff, 0xff, 0xff}) {
		t.Fatalf("text on buttons %v", got)
	}
}

// A swatch sets the accent: buttons, glass and the built-in background
// all take it, and the swatch shows as chosen.
func TestAccentSwatch(t *testing.T) {
	u, _ := newVideoUI(t)
	a := u.settings.accent
	teal, _ := colors.Parse("#0e7c7b")
	test.Tap(a.swatches[3])
	if u.svc.Settings().AccentColor != "#0e7c7b" {
		t.Fatalf("saved %q", u.svc.Settings().AccentColor)
	}
	if p := theme.Color(theme.ColorNamePrimary).(color.NRGBA); colors.ToHSL(p).H != colors.ToHSL(teal).H {
		t.Fatalf("primary %v", p)
	}
	wantHue := colors.ToHSL(tint(hex(0x2a1b3f))).H
	if g := u.bg.gradient.StartColor.(color.NRGBA); colors.ToHSL(g).H != wantHue || g == hex(0x2a1b3f) {
		t.Fatalf("background still violet: %v", g)
	}
	if h := colors.ToHSL(glassFills[len(glassFills)-1].FillColor.(color.NRGBA)).H; h < 150 || h > 210 {
		t.Fatalf("glass hue %v", h)
	}
	if !a.swatches[3].chosen || a.swatches[0].chosen || a.name.Text != "Teal" || a.code.Text != "#0e7c7b" {
		t.Fatalf("shown: %v %v %q %q", a.swatches[3].chosen, a.swatches[0].chosen, a.name.Text, a.code.Text)
	}
	test.Tap(a.swatches[0])
	if a.name.Text != "Violet (default)" || theme.Color(theme.ColorNamePrimary) != hex(0x7653bf) {
		t.Fatal("back to violet")
	}
}

// A typed code applies once whole; a short one on Enter; a wrong one never.
// A light colour gets dark button text.
func TestAccentCode(t *testing.T) {
	u, _ := newVideoUI(t)
	e := u.settings.accent.code
	e.SetText("")
	test.Type(e, "#f5c5")
	if u.svc.Settings().AccentColor != model.DefaultAccent {
		t.Fatal("applied half a code")
	}
	test.Type(e, "18")
	if u.svc.Settings().AccentColor != "#f5c518" {
		t.Fatalf("saved %q", u.svc.Settings().AccentColor)
	}
	u.a.Settings().SetTheme(appTheme{mode: model.ThemeDark})
	if got := theme.Color(theme.ColorNameForegroundOnPrimary); got != colors.Ink {
		t.Fatalf("text on yellow: %v", got)
	}
	// On light glass the yellow is deepened to stand out.
	u.a.Settings().SetTheme(appTheme{mode: model.ThemeLight})
	if cr := colors.Contrast(theme.Color(theme.ColorNamePrimary), surfaceLight); cr < 3 {
		t.Fatalf("yellow on light glass %.2f", cr)
	}
	e.SetText("#0cf")
	e.OnSubmitted(e.Text)
	if u.svc.Settings().AccentColor != "#00ccff" {
		t.Fatalf("short code: %q", u.svc.Settings().AccentColor)
	}
	e.SetText("#zzzzzz")
	e.OnSubmitted(e.Text)
	if u.svc.Settings().AccentColor != "#00ccff" || e.Validate() == nil {
		t.Fatal("a wrong code")
	}
}

// Match background takes the image's colour.
func TestAccentMatchesBackground(t *testing.T) {
	u, _ := newVideoUI(t)
	u.background = func(f func()) { f() }
	img := image.NewNRGBA(image.Rect(0, 0, 60, 40))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x2a, 0x9d, 0x55, 0xff
	}
	p := filepath.Join(t.TempDir(), "forest.png")
	f, _ := os.Create(p)
	png.Encode(f, img)
	f.Close()
	if err := u.svc.SetBackground(p); err != nil {
		t.Fatal(err)
	}
	u.settings.accent.matchBackground()
	c, _ := colors.Parse(u.svc.Settings().AccentColor)
	if h := colors.ToHSL(c).H; h < 125 || h > 160 {
		t.Fatalf("accent %v, hue %v", c, h)
	}
	if u.settings.accent.name.Text != "Your colour" {
		t.Fatalf("name %q", u.settings.accent.name.Text)
	}
}
