package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"nogame/assets"
	"nogame/internal/colors"
	"nogame/internal/model"
)

// appTheme wraps the default theme: it can force light/dark and uses the
// accent colour (setAccent) for buttons, focus and selection.
type appTheme struct{ mode string }

func (t appTheme) variant(v fyne.ThemeVariant) fyne.ThemeVariant {
	switch t.mode {
	case model.ThemeLight:
		return theme.VariantLight
	case model.ThemeDark:
		return theme.VariantDark
	}
	return v
}

func (t appTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	v = t.variant(v)
	switch n {
	case theme.ColorNamePrimary, theme.ColorNameFocus:
		return accentFor(v)
	case theme.ColorNameForegroundOnPrimary:
		return colors.On(accentFor(v)) // white, or dark on a light accent
	case theme.ColorNameSelection:
		return withAlpha(accentFor(v), 0x40)
	case theme.ColorNameDisabled:
		// Low-importance labels use this; the default is too faint to read.
		return mutedInk
	case colorNameRailInk:
		return railInk
	}
	return theme.DefaultTheme().Color(n, v)
}

// Font: Inter for body text; JetBrains Mono for headings and large
// numbers, which are marked with headingStyle (the monospace style).
func (t appTheme) Font(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Symbol:
		return theme.DefaultTheme().Font(s)
	case s.Monospace && s.Bold:
		return assets.MonoBold
	case s.Monospace:
		return assets.MonoSemiBold
	case s.Bold && s.Italic:
		return assets.InterSemiBoldItalic
	case s.Bold:
		return assets.InterSemiBold
	case s.Italic:
		return assets.InterItalic
	}
	return assets.InterRegular
}

// headingStyle marks headings and large numbers (JetBrains Mono Bold).
var headingStyle = fyne.TextStyle{Bold: true, Monospace: true}

func (t appTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

// Size is a compact scale: every text size is 2 points smaller than Fyne's
// default and spacing is a little tighter, with slightly rounder inputs.
func (t appTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 12
	case theme.SizeNameCaptionText:
		return 9
	case theme.SizeNameHeadingText:
		return 22
	case theme.SizeNameSubHeadingText:
		return 16
	case theme.SizeNamePadding:
		return 3
	case theme.SizeNameInnerPadding:
		return 6
	case theme.SizeNameLineSpacing:
		return 3
	case theme.SizeNameInlineIcon:
		return 17
	case theme.SizeNameInputRadius:
		return 7
	case theme.SizeNameSelectionRadius:
		return 5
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
	// The accent as shown on light and on dark panels: made lighter or
	// darker, if needed, to stand out from them by 3:1.
	accentLight, accentDark = designAccent, designAccent
)

// The surfaces the accent is drawn on: light and dark glass.
var surfaceLight, surfaceDark = hex(0xfaf8fc), hex(0x1a1224)

// setAccent makes code (#rrggbb) the accent; a bad code is the default.
// The caller redraws (applyTheme).
func setAccent(code string) {
	c, ok := colors.Parse(code)
	if !ok {
		c = designAccent
	}
	chosenAccent = c
	accentLight = colors.Apart(c, surfaceLight, 3)
	accentDark = colors.Apart(c, surfaceDark, 3)
}

// accent is the accent colour for the light or dark look in effect.
func accent() color.NRGBA { return accentFor(variant()) }

func accentFor(v fyne.ThemeVariant) color.NRGBA {
	if v == theme.VariantDark {
		return accentDark
	}
	return accentLight
}

// accentA is the accent, see-through by alpha a.
func accentA(a uint8) color.Color { return withAlpha(accent(), a) }

// tint gives one of the app's violet-designed colours the accent's hue
// (and, for a greyer accent, less colour). With the violet, it is c.
func tint(c color.NRGBA) color.NRGBA { return colors.Retint(c, designAccent, chosenAccent) }

// Palette: the validated reference categorical slots (blue, orange, aqua)
// plus chart chrome, each with a light and a dark step.
var (
	series1Light = hex(0x2a78d6) // focus time
	series1Dark  = hex(0x3987e5)
	series2Light = hex(0xeb6834) // blocks, distracting
	series2Dark  = hex(0xd95926)
	series3Light = hex(0x1baf7a) // productive, breaks
	series3Dark  = hex(0x199e70)
	mutedInk     = hex(0x898781)
	gridLight    = hex(0xe1e0d9)
	gridDark     = hex(0x2c2c2a)
	baseLight    = hex(0xc3c2b7)
	baseDark     = hex(0x383835)

	// Sequential blue ramp, 100 → 700.
	blueRamp = []color.NRGBA{hex(0xcde2fb), hex(0xb7d3f6), hex(0x9ec5f4), hex(0x86b6ef), hex(0x6da7ec), hex(0x5598e7),
		hex(0x3987e5), hex(0x2a78d6), hex(0x256abf), hex(0x1c5cab), hex(0x184f95), hex(0x104281), hex(0x0d366b)}
)

func hex(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func pick(v fyne.ThemeVariant, light, dark color.Color) color.Color {
	if v == theme.VariantDark {
		return dark
	}
	return light
}

// variant returns the variant currently in effect.
func variant() fyne.ThemeVariant {
	app := fyne.CurrentApp()
	if app == nil {
		return theme.VariantLight
	}
	v := app.Settings().ThemeVariant()
	if t, ok := app.Settings().Theme().(appTheme); ok {
		v = t.variant(v)
	}
	return v
}

func cFocus() color.Color       { return pick(variant(), series1Light, series1Dark) }
func cBlocks() color.Color      { return pick(variant(), series2Light, series2Dark) }
func cProductive() color.Color  { return pick(variant(), series3Light, series3Dark) }
func cDistracting() color.Color { return pick(variant(), series2Light, series2Dark) }
func cNeutral() color.Color     { return mutedInk }
func cGrid() color.Color        { return pick(variant(), gridLight, gridDark) }
func cBaseline() color.Color    { return pick(variant(), baseLight, baseDark) }
func cMuted() color.Color       { return mutedInk }
func cInk() color.Color         { return theme.Color(theme.ColorNameForeground) }

// seq maps 0..1 to the blue ramp. In dark mode low values recede toward the
// dark surface instead of glowing.
func seq(f float64) color.Color {
	if f <= 0 {
		return cGrid()
	}
	if f > 1 {
		f = 1
	}
	if variant() == theme.VariantDark {
		// 650 (low) → 300 (high)
		lo, hi := 11, 4
		return blueRamp[lo-int(f*float64(lo-hi)+0.5)]
	}
	// 150 (low) → 600 (high)
	lo, hi := 1, 10
	return blueRamp[lo+int(f*float64(hi-lo)+0.5)]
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
