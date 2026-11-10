package ui

import (
	"os"
	"strconv"

	"fyne.io/fyne/v2"

	"nogame/internal/model"
)

// The Scale setting (Settings → Appearance) makes everything bigger or
// smaller, as Windows' Scale does: text, icons, panels and the room
// between them alike. Fyne draws a window at the screen's scale (on
// Windows, its Scale) times FYNE_SCALE, and reads FYNE_SCALE again
// whenever the app's settings are applied (a theme set), drawing every
// window at the new scale then. No-Game's standard size,
// model.UIScaleStd (150 %), is FYNE_SCALE 1: on a screen at Windows' 150 %
// the percentages are Windows' own. Fyne rounds the scale it draws at to a
// tenth, so 125 % there draws at 130 %.

const scaleEnv = "FYNE_SCALE"

// FYNE_SCALE as the app was started with it: the standard size keeps it.
var scaleEnvStart, scaleEnvHad = os.LookupEnv(scaleEnv)

// scaleFactor is FYNE_SCALE for the Scale setting pct.
func scaleFactor(pct int) float32 {
	if pct <= 0 {
		return 1
	}
	return float32(pct) / model.UIScaleStd
}

// setScaleEnv sets FYNE_SCALE for pct. At the standard size it is as the
// app was started with, so one set by hand still counts.
func setScaleEnv(pct int) {
	if pct <= 0 || pct == model.UIScaleStd {
		if scaleEnvHad {
			os.Setenv(scaleEnv, scaleEnvStart)
		} else {
			os.Unsetenv(scaleEnv)
		}
		return
	}
	os.Setenv(scaleEnv, strconv.FormatFloat(float64(pct)/model.UIScaleStd, 'f', 4, 64))
}

// startScale sets the scale before the window is made, so it opens at it.
// It returns the factor, for the window's first size.
func (u *UI) startScale(pct int) float32 {
	u.scalePct = pct
	setScaleEnv(pct)
	return scaleFactor(pct)
}

// applyScale draws every window at the Scale setting pct, keeping the
// window as big on the screen: its content is laid out again in the room
// it then has (more at a smaller scale). In full screen the screen is the
// room. Caller: applyAppearance.
func (u *UI) applyScale(pct int) {
	if pct == u.scalePct {
		return
	}
	u.scalePct = pct
	setScaleEnv(pct)
	c := u.w.Canvas()
	size, old := c.Size(), c.Scale()
	u.a.Settings().SetTheme(appTheme{}) // Fyne applies its settings again: the scale with them
	if u.w.FullScreen() {
		return
	}
	if s := c.Scale(); s != old {
		u.w.Resize(sameOnScreen(size, old, s))
	}
}

// sameOnScreen is the size that, drawn at scale to, is as big on the
// screen as size drawn at scale from.
func sameOnScreen(size fyne.Size, from, to float32) fyne.Size {
	if from <= 0 || to <= 0 {
		return size
	}
	return fyne.NewSize(size.Width*from/to, size.Height*from/to)
}
