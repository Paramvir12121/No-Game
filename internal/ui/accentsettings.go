package ui

import (
	"errors"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/colors"
	"nogame/internal/model"
)

// accentPresets are the suggested accent colours, the default first. Each
// reads 4.5:1 or better with white text.
var accentPresets = []struct{ name, code string }{
	{"Violet", model.DefaultAccent},
	{"Indigo", "#4c5bd4"},
	{"Ocean", "#1f6fd1"},
	{"Teal", "#0e7c7b"},
	{"Forest", "#2f7d4a"},
	{"Amber", "#b45309"},
	{"Rose", "#c0306a"},
	{"Slate", "#56627a"},
}

// accentSettings is the Accent colour row of Settings > Appearance: the
// suggested colours, a colour code to type, any colour from a picker, and
// one matching the background. It applies at once, like the rest of
// Appearance.
type accentSettings struct {
	u        *UI
	obj      fyne.CanvasObject
	swatches []*colorSwatch
	code     *widget.Entry
	name     *widget.Label
	showing  bool // refresh is filling in the code: not typing
}

func newAccentSettings(u *UI) *accentSettings {
	a := &accentSettings{u: u}
	row := container.NewHBox()
	for _, p := range accentPresets {
		code := p.code
		s := &colorSwatch{hex: code, fill: parseHex(code), onTap: func() { a.apply(code) }}
		s.ExtendBaseWidget(s)
		a.swatches = append(a.swatches, s)
		row.Add(s)
	}
	a.code = widget.NewEntry()
	a.code.SetPlaceHolder("#7653bf")
	a.code.Validator = func(s string) error {
		if _, ok := colors.Parse(s); !ok {
			return errors.New("a colour code is like #0e7c7b")
		}
		return nil
	}
	// A whole code applies as it is typed; a short one (#0cf) on Enter.
	a.code.OnChanged = func(s string) {
		if a.showing {
			return
		}
		if t := strings.TrimPrefix(strings.TrimSpace(s), "#"); len(t) == 6 {
			if _, ok := colors.Parse(t); ok {
				a.apply(s)
			}
		}
	}
	a.code.OnSubmitted = func(s string) {
		if _, ok := colors.Parse(s); ok {
			a.apply(s)
		}
	}
	custom := widget.NewButtonWithIcon("Custom…", theme.ColorPaletteIcon(), a.pick)
	match := widget.NewButtonWithIcon("Match background", theme.MediaPhotoIcon(), a.matchBackground)
	a.name = widget.NewLabel("")
	a.name.Importance = widget.LowImportance
	a.obj = container.NewVBox(
		container.NewHBox(row, a.name),
		container.NewHBox(container.NewGridWrap(fyne.NewSize(110, 36), a.code), custom, match))
	return a
}

// help is the row's explanation.
func (a *accentSettings) help() fyne.CanvasObject {
	l := widget.NewLabel("Buttons, highlights and selection take this colour, and the panels and built-in background a hint " +
		"of it. Type a colour code (like #0e7c7b), pick any colour with Custom…, or take the main colour of your " +
		"background image or video. Button text turns dark on a light colour, so it stays readable.")
	l.Wrapping, l.Importance = fyne.TextWrapWord, widget.LowImportance
	return l
}

func (a *accentSettings) apply(code string) { showErr(a.u.w, a.u.svc.SetAccent(code)) }

// refresh shows the saved colour (not over a code being typed).
func (a *accentSettings) refresh() {
	code := a.u.svc.Settings().AccentColor
	name := "Your colour"
	for i, p := range accentPresets {
		chosen := strings.EqualFold(p.code, code)
		a.swatches[i].setChosen(chosen)
		if chosen {
			name = p.name
		}
	}
	if code == model.DefaultAccent {
		name += " (default)"
	}
	a.name.SetText(name)
	if c := a.u.w.Canvas(); c == nil || c.Focused() != a.code {
		if !strings.EqualFold(a.code.Text, code) {
			a.showing = true
			a.code.SetText(code)
			a.showing = false
		}
	}
}

// pick opens Fyne's colour picker (wheel, sliders and its own code field)
// on the colour now.
func (a *accentSettings) pick() {
	d := dialog.NewColorPicker("Accent colour", "Any colour: the app keeps buttons readable on it.", func(c color.Color) {
		a.apply(colors.Hex(c))
	}, a.u.w)
	d.Advanced = true
	if c, ok := colors.Parse(a.u.svc.Settings().AccentColor); ok {
		d.SetColor(c)
	}
	d.Show()
}

// matchBackground takes the background's main colour (reading the
// picture can take a moment: off the UI thread).
func (a *accentSettings) matchBackground() {
	a.u.background(func() {
		code, err := a.u.svc.BackgroundAccent()
		fyne.Do(func() {
			if errors.Is(err, app.ErrNoColour) {
				a.u.toast.note("The background has no colour to match")
				return
			}
			if err != nil {
				showErr(a.u.w, err)
				return
			}
			a.apply(code)
		})
	})
}
