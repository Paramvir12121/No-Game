package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/colors"
	"nogame/internal/model"
)

func init() { uiLater = func(_ time.Duration, f func()) { f() } } // see uiLater

// newAccentUI is a test UI that saves at once (no goroutine).
func newAccentUI(t *testing.T) *UI {
	t.Helper()
	u, _ := newVideoUI(t)
	u.background = func(f func()) { f() }
	return u
}

// queueLater makes uiLater keep what it is given, to run when the test
// says; it is put back after the test.
func queueLater(t *testing.T) func() {
	t.Helper()
	var queued []func()
	old := uiLater
	uiLater = func(_ time.Duration, f func()) { queued = append(queued, f) }
	t.Cleanup(func() { uiLater = old })
	return func() {
		q := queued
		queued = nil
		for _, f := range q {
			f()
		}
	}
}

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
	u := newAccentUI(t)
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
	u := newAccentUI(t)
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
	u := newAccentUI(t)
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

// A choice shows at once (ring, name, code); the UI is redrawn in it, and
// it is saved, a moment later. Choices made before then redraw once.
func TestAccentShownBeforeRedrawn(t *testing.T) {
	u := newAccentUI(t)
	run := queueLater(t)
	a := u.settings.accent
	test.Tap(a.swatches[3]) // Teal
	if !a.swatches[3].chosen || a.name.Text != "Teal" || a.code.Text != "#0e7c7b" {
		t.Fatal("the choice isn't shown at once")
	}
	if theme.Color(theme.ColorNamePrimary) != hex(0x7653bf) || u.svc.Settings().AccentColor != model.DefaultAccent {
		t.Fatal("redrawn or saved before the frame")
	}
	test.Tap(a.swatches[6]) // Rose, before the redraw
	sets := 0
	u.a.Settings().AddListener(func(fyne.Settings) { sets++ })
	run()
	if sets != 1 {
		t.Fatalf("redrawn %d times, want once", sets)
	}
	if u.svc.Settings().AccentColor != "#c0306a" || a.name.Text != "Rose" {
		t.Fatalf("saved %q", u.svc.Settings().AccentColor)
	}
}

// Saves run one at a time off the UI thread, the latest choice last; a
// settings change heard meanwhile doesn't put an older colour back.
func TestAccentSavesLatestLast(t *testing.T) {
	u := newAccentUI(t)
	var saves []func()
	u.background = func(f func()) { saves = append(saves, f) }
	u.showAccent("#0e7c7b")
	u.saveAccent("#0e7c7b")
	u.showAccent("#c0306a")
	u.saveAccent("#c0306a") // joins the save waiting
	if len(saves) != 1 {
		t.Fatalf("%d saves started", len(saves))
	}
	saves[0]()
	if got := u.svc.Settings().AccentColor; got != "#c0306a" || u.accent != "#c0306a" || u.accentSave.busy() {
		t.Fatalf("saved %q, shown %q", got, u.accent)
	}
}

// Match background says it is working, and is a button again after.
func TestAccentMatchButton(t *testing.T) {
	u := newAccentUI(t)
	var work []func()
	u.background = func(f func()) { work = append(work, f) }
	a := u.settings.accent
	test.Tap(a.match)
	if !a.match.Disabled() || a.match.Text != matchingText {
		t.Fatal("no sign of working")
	}
	work[0]()
	if a.match.Disabled() || a.match.Text != matchText {
		t.Fatal("still working")
	}
}

// Only the page shown is in the window. One left out while the colour
// changed is redrawn when shown.
func TestAccentPagesOutOfTheWindow(t *testing.T) {
	u := newAccentUI(t)
	u.showPage(pageSettings)
	if len(u.pageArea.Objects) != 1 || u.pageArea.Objects[0] != u.settings.content() {
		t.Fatal("other pages are in the window")
	}
	test.Tap(u.settings.accent.swatches[4])
	if u.pageLook[pageTasks] == currentLook() || u.pageLook[pageSettings] != currentLook() {
		t.Fatal("which pages were drawn")
	}
	sets := 0
	u.a.Settings().AddListener(func(fyne.Settings) { sets++ })
	u.showPage(pageTasks)
	if u.pageLook[pageTasks] != currentLook() || sets != 1 {
		t.Fatalf("tasks page not redrawn (%d)", sets)
	}
	u.showPage(pageSettings) // drawn already: no redraw
	if sets != 1 {
		t.Fatal("redrawn again")
	}
}

// The picker: dragging a bar, or typing a code, changes the colour; Use
// colour chooses it.
func TestAccentPicker(t *testing.T) {
	u := newAccentUI(t)
	violet, _ := colors.Parse(model.DefaultAccent)
	var got string
	p := showAccentPicker(u.w, violet, func(code string) { got = code })
	if p.code.Text != model.DefaultAccent || p.newFill.FillColor != violet {
		t.Fatalf("starts at %q", p.code.Text)
	}
	w := p.hue.Size().Width
	p.hue.Tapped(&fyne.PointEvent{Position: fyne.NewPos(hslKnobD/2+(w-hslKnobD)/3, 5)}) // green: 120°
	if h := colors.ToHSL(p.color()).H; h < 115 || h > 125 || p.code.Text != colors.Hex(p.color()) {
		t.Fatalf("hue %v, code %q", h, p.code.Text)
	}
	p.code.SetText("#f5c518")
	if p.newText.Color != colors.Ink || p.light.value < 0.5 {
		t.Fatal("typed code not shown")
	}
	p.m.answer(true)
	if got != "#f5c518" {
		t.Fatalf("chose %q", got)
	}
	// From Settings, the choice is applied.
	u.settings.accent.pick()
	top := u.w.Canvas().Overlays().Top()
	if top == nil {
		t.Fatal("no picker")
	}
}

// The timer's Pomodoro/Flow switch writes its chosen tab in the text
// colour buttons have: dark on a light accent.
func TestAccentTabsText(t *testing.T) {
	u := newAccentUI(t)
	u.showAccent("#f5c518")
	tabs := deepFind[*segTabs](u.dash.root)[0]
	tabs.Refresh()
	r := test.WidgetRenderer(tabs).(*segRenderer)
	for i, txt := range r.texts {
		if tabs.options[i] == tabs.Selected && txt.Color != colors.Ink {
			t.Fatalf("%q: %v on yellow", txt.Text, txt.Color)
		}
	}
}
