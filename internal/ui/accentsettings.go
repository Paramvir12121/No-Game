package ui

import (
	"errors"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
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
	code     *keyEntry
	name     *widget.Label
	match    *widget.Button
	showing  bool // refresh is filling in the code: not typing

	// A choice is shown at once (ring, name, code); the UI is redrawn in
	// it a moment later, once this frame (and a button's press) is
	// drawn. Choices made before then are redrawn once, the last.
	pending   string
	scheduled bool

	followed int // background changes followed: only the latest one's colour is taken
}

// Redrawing the whole UI in a new colour holds up the window for a moment
// (Fyne lays out every widget again): it waits until what was touched has
// answered. A button's press ripple takes 300 ms.
const (
	accentFrame  = 30 * time.Millisecond
	accentPress  = 320 * time.Millisecond
	matchingText = "Matching…"
	matchText    = "Match background"
)

// uiLater runs f on the UI thread after d (tests: at once).
var uiLater = func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }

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
	a.code = newEntry()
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
	a.match = widget.NewButtonWithIcon(matchText, theme.MediaPhotoIcon(), a.matchBackground)
	a.name = widget.NewLabel("")
	a.name.Importance = widget.LowImportance
	a.obj = container.NewVBox(
		container.NewHBox(row, a.name),
		container.NewHBox(container.NewGridWrap(fyne.NewSize(110, 36), a.code), custom, a.match))
	return a
}

// help is the row's explanation.
func (a *accentSettings) help() fyne.CanvasObject {
	l := widget.NewLabel("Buttons, highlights and selection take this colour, and the panels and built-in background a hint " +
		"of it. Type a colour code (like #0e7c7b), pick any colour with Custom…, or take the main colour of your " +
		"background image or video: once with Match background, or each time the background changes. " +
		"Button text turns dark on a light colour, so it stays readable.")
	l.Wrapping, l.Importance = fyne.TextWrapWord, widget.LowImportance
	return l
}

// apply chooses the accent colour code: shown at once, the UI redrawn in
// it after d (at least a frame), and saved off the UI thread.
func (a *accentSettings) apply(code string) { a.applyAfter(code, accentFrame) }

func (a *accentSettings) applyAfter(code string, d time.Duration) {
	c, ok := colors.Normalize(code)
	if !ok {
		showErr(a.u.w, errors.New("that isn't a colour code: write it like #0e7c7b"))
		return
	}
	a.show(c)
	a.pending = c
	if a.scheduled {
		return
	}
	a.scheduled = true
	uiLater(max(d, accentFrame), func() {
		a.scheduled = false
		c := a.pending
		a.u.showAccent(c)
		a.u.saveAccent(c)
	})
}

// refresh shows the colour the UI is in (not over a code being typed).
func (a *accentSettings) refresh() {
	if a.scheduled {
		a.show(a.pending)
		return
	}
	a.show(a.u.accent)
}

// show marks code as the choice: its swatch, its name and the code.
func (a *accentSettings) show(code string) {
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

// pick opens the colour picker on the colour now.
func (a *accentSettings) pick() {
	c, ok := colors.Parse(a.u.accent)
	if !ok {
		c, _ = colors.Parse(model.DefaultAccent)
	}
	showAccentPicker(a.u.w, c, func(code string) { a.apply(code) })
}

// matchBackground takes the background's main colour. Reading the picture
// takes a moment, off the UI thread; the button says so meanwhile, and the
// UI is redrawn only once its press has played.
func (a *accentSettings) matchBackground() {
	pressed := time.Now()
	a.match.Disable()
	a.match.SetText(matchingText)
	a.u.background(func() {
		code, err := a.u.svc.BackgroundAccent()
		fyne.Do(func() {
			a.match.Enable()
			a.match.SetText(matchText)
			if errors.Is(err, app.ErrNoColour) {
				a.u.toast.note("The background has no colour to match")
				return
			}
			if err != nil {
				showErr(a.u.w, err)
				return
			}
			a.applyAfter(code, accentPress-time.Since(pressed))
		})
	})
}

// follow takes the background's main colour after the background changed
// (Settings: the accent follows the background), as Match background does
// but saying nothing: a background with no colour, or that can't be read,
// leaves the accent as it is. Of quick changes, the last one's colour
// stays.
func (a *accentSettings) follow() {
	a.followed++
	n := a.followed
	a.u.background(func() {
		code, err := a.u.svc.BackgroundAccent()
		fyne.Do(func() {
			if err == nil && n == a.followed {
				a.apply(code)
			}
		})
	})
}

// showAccent redraws the UI in the accent colour code now.
func (u *UI) showAccent(code string) {
	if code == u.accent {
		return
	}
	u.accent = code
	setAccent(code)
	u.a.Settings().SetTheme(appTheme{}) // every widget in the window redraws
	u.restyle()
}

// accentSaver saves the accent colour off the UI thread, one save at a
// time, the latest choice last (ones made in between are skipped).
type accentSaver struct {
	mu      sync.Mutex
	want    string
	running bool
}

func (s *accentSaver) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (u *UI) saveAccent(code string) {
	s := &u.accentSave
	s.mu.Lock()
	s.want = code
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	u.background(func() {
		for {
			s.mu.Lock()
			c := s.want
			s.mu.Unlock()
			err := u.svc.SetAccent(c)
			s.mu.Lock()
			if s.want != c {
				s.mu.Unlock()
				continue // chosen again meanwhile
			}
			s.running = false
			s.mu.Unlock()
			if err != nil {
				fyne.Do(func() {
					showErr(u.w, err)
					u.applyTheme() // back to the colour saved
				})
			}
			return
		}
	})
}
