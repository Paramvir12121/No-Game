package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"nogame/assets"
	"nogame/internal/colors"
)

// appTheme wraps the default theme: always dark (whatever Windows uses),
// with the accent colour (setAccent) for buttons, focus and selection.
type appTheme struct{}

func (t appTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	v := theme.VariantDark
	switch n {
	case theme.ColorNamePrimary:
		return accent()
	case theme.ColorNameFocus:
		return focusColor()
	case theme.ColorNameForegroundOnPrimary:
		return colors.On(accent()) // white, or dark on a light accent
	case theme.ColorNameSelection:
		return withAlpha(accent(), 0x40)
	case theme.ColorNameDisabled:
		// Low-importance labels use this; the default is too faint to read.
		return mutedInk
	case theme.ColorNameInputBorder:
		// Tick boxes are outlined in this: the default (#39393a) all but
		// vanishes on the dark glass. This is 3:1 against a field.
		return inputBorder
	}
	return theme.DefaultTheme().Color(n, v)
}

// Font: the font chosen for body text (IBM Plex Sans at first, see
// fonts.go); IBM Plex Mono for headings and large numbers, which are marked with
// headingStyle (the monospace style).
func (t appTheme) Font(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Symbol:
		return theme.DefaultTheme().Font(s)
	case s.Monospace && s.Bold:
		return assets.MonoBold
	case s.Monospace:
		return assets.MonoSemiBold
	}
	return bodyFont(s)
}

// inputBorder outlines tick boxes and fields, a grey of the panels' hue
// (the accent's: see tintNeutrals).
var inputBorder = designBorder

// inputRadius is how round fields are, as designed (see roundness).
const inputRadius = 7

// headingStyle marks headings and large numbers (IBM Plex Mono Bold).
var headingStyle = fyne.TextStyle{Bold: true, Monospace: true}

func (t appTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

// Size is a compact scale: body text is 2 points smaller than Fyne's
// default and spacing is a little tighter, with slightly rounder inputs;
// titles stand well above the text.
func (t appTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 12
	case theme.SizeNameCaptionText:
		return 10
	case theme.SizeNameHeadingText:
		return 28 // a page's title
	case theme.SizeNameSubHeadingText:
		return 16 // a card's title
	case theme.SizeNamePadding:
		return 3
	case theme.SizeNameInnerPadding:
		// IBM Plex's lines are taller than Inter's were (1.30 em to 1.21):
		// half a point less inside each label, button and field keeps them
		// as tall as they were, so the panels still fit a 1280×720 screen.
		return 5.5
	case theme.SizeNameLineSpacing:
		return 3
	case theme.SizeNameInlineIcon:
		return 17
	case theme.SizeNameInputRadius:
		return roundness(inputRadius)
	case theme.SizeNameSelectionRadius:
		return roundness(5)
	case theme.SizeNameButtonRadius:
		return roundness(theme.DefaultTheme().Size(n))
	case theme.SizeNameScrollBar:
		return 8
	case theme.SizeNameScrollBarSmall:
		return 3
	}
	return theme.DefaultTheme().Size(n)
}

// The accent is the UI's colour: buttons, highlights, selection, chosen
// in Settings > Appearance (a soft violet unless changed). The app's other
// tinted colours (glass, dialogs, the built-in background) were designed
// around that violet: tint gives them the chosen colour's hue instead.
// Charts keep the palette below, whose colours mean something.
var (
	designAccent = hex(0x7653bf)
	chosenAccent = designAccent
	// The accent as shown on the dark panels: made lighter, if needed, to
	// stand out from them by 3:1.
	accentShown = designAccent
	// What shows which control has the keyboard: the accent, lighter if
	// needed to stand out by 3:1 from the lightest surface it is drawn on
	// (a tile, or glass over a bright picture), not only the darkest.
	focusShown = colors.Apart(designAccent, focusSurface, 3)
)

// focusSurface is the lightest surface a focus ring is drawn on.
var focusSurface = hex(0x2e2b45)

// surface is the dark glass the accent is drawn on.
var surface = hex(0x1a1224)

// setAccent makes code (#rrggbb) the accent; a bad code is the default.
// The caller redraws (applyTheme).
func setAccent(code string) {
	c, ok := colors.Parse(code)
	if !ok {
		c = designAccent
	}
	chosenAccent = c
	accentShown = colors.Apart(c, surface, 3)
	focusShown = colors.Apart(c, focusSurface, 3)
	tintNeutrals()
}

// Every shade in the app is of one hue, the accent's: the greys too
// (secondary text, grid lines, outlines), designed around the violet as
// faintly violet greys and given the chosen accent's hue here. Only the
// session colours (amber, sage, ember) keep their own: they mean something.
// Each is as light as the warm grey it replaced, so contrast holds.
var (
	designMuted    = hex(0xa6a0b3) // 6.9:1 on the glass, as before
	designGrid     = hex(0x2e2b35)
	designBaseline = hex(0x3a3643)
	designBorder   = hex(0x6f6780) // 3.3:1 on the glass
)

// lightInk is the near-white drawn straight on the backdrop (the clock,
// page titles, the rail's labels), faintly of the accent's hue; shadowInk
// is the shadow under it: a dark shade of that hue, not black, so it
// reads as the backdrop's own shade over the coloured background.
func lightInk(a uint8) color.NRGBA {
	c := tint(hex(0xfaf8ff))
	c.A = a
	return c
}

func shadowInk(a uint8) color.NRGBA {
	c := tint(hex(0x0f0b18))
	c.A = a
	return c
}

// tintNeutrals gives the greys the accent's hue (see tint).
func tintNeutrals() {
	mutedInk, grid, baseline, inputBorder = tint(designMuted), tint(designGrid), tint(designBaseline), tint(designBorder)
}

// accent is the accent colour as shown.
func accent() color.NRGBA { return accentShown }

// focusColor shows which control has the keyboard (see focusShown).
func focusColor() color.NRGBA { return focusShown }

// accentA is the accent, see-through by alpha a.
func accentA(a uint8) color.Color { return withAlpha(accent(), a) }

// tint gives one of the app's violet-designed colours the accent's hue
// (and, for a greyer accent, less colour). With the violet, it is c.
func tint(c color.NRGBA) color.NRGBA { return colors.Retint(c, designAccent, chosenAccent) }

// The session's colours: what a session is doing means the same colour
// everywhere (the timer, its cycle, Today, the calendar, Stats), whatever
// the accent, which is for actions and selection. Focus is amber, a break
// (and time on productive apps, tasks done) sage, blocking (and
// distractions, tasks not done) ember. As chart marks they are validated
// for dark mode on the glass (#1c1626): OKLCH L 0.55-0.67, chroma 0.10 or
// more, colour-blind ΔE 9 or more and normal-vision ΔE 16 or more between
// any two, each 3:1 or more on the glass.
var (
	series1  = hex(0xbf881e) // focus time (amber)
	series2  = hex(0xbd413d) // blocks, distracting, not done (ember)
	series3  = hex(0x45a075) // breaks, productive, done (sage)
	mutedInk = designMuted   // secondary text: 4.5:1 or more on the glass over a bright background
	grid     = designGrid
	baseline = designBaseline

	// The same three light enough for text on the glass (6:1 or more).
	focusInk = hex(0xe5b568)
	breakInk = hex(0x89d0aa)
	// Ember for text (blocking, late, High priority): 5:1 or more on the
	// glass, on ember-tinted boxes and on the priority chip.
	blockInk = hex(0xf08a80)

	// Sequential amber ramp for focus, light to dark: one hue, 0.06 or more
	// apart in lightness, its darkest 2.6:1 on the glass.
	amberRamp = []color.NRGBA{hex(0xffe6b4), hex(0xf5cd90), hex(0xe4b56b), hex(0xd39f46), hex(0xc38908), hex(0xab7600),
		hex(0x926505), hex(0x795408)}
)

func hex(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func cFocus() color.Color       { return series1 }
func cBlocks() color.Color      { return series2 }
func cProductive() color.Color  { return series3 }
func cBreak() color.Color       { return series3 }
func cDistracting() color.Color { return series2 }
func cNeutral() color.Color     { return mutedInk }
func cGrid() color.Color        { return grid }
func cHairline() color.Color    { return color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1a} } // a grid's lines on glass: light, so they show over any background
func cBaseline() color.Color    { return baseline }
func cMuted() color.Color       { return mutedInk }
func cInk() color.Color         { return theme.Color(theme.ColorNameForeground) }

// seq maps 0..1 to the amber ramp: low values recede toward the dark
// surface instead of glowing, its darkest step (low) to its lightest
// (high).
func seq(f float64) color.Color {
	if f <= 0 {
		return cGrid()
	}
	if f > 1 {
		f = 1
	}
	lo := len(amberRamp) - 1
	return amberRamp[lo-int(f*float64(lo)+0.5)]
}

// textSized is the app's theme with another text size, for one widget
// (with container.NewThemeOverride); it follows the app's theme otherwise.
type textSized float32

func (t textSized) app() fyne.Theme { return fyne.CurrentApp().Settings().Theme() }

func (t textSized) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	return t.app().Color(n, v)
}
func (t textSized) Font(s fyne.TextStyle) fyne.Resource     { return t.app().Font(s) }
func (t textSized) Icon(n fyne.ThemeIconName) fyne.Resource { return t.app().Icon(n) }

func (t textSized) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameText {
		return float32(t)
	}
	return t.app().Size(n)
}
