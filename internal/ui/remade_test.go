package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// Fyne drops the renderers of widgets not drawn for a minute (the window
// hidden while signed out, another page) and makes new ones when they are
// drawn again, without laying them out: that happens only when a widget
// changes size. So a new renderer's Refresh must place everything it
// draws at the widget's size, or it shows nothing (or squashed) until the
// window is resized.
func TestWidgetsDrawnAgainAfterTheirRenderersAreRemade(t *testing.T) {
	test.NewTempApp(t)
	swatch := &colorSwatch{hex: "#2a78d6", fill: color.NRGBA{R: 0x2a, G: 0x78, B: 0xd6, A: 0xff}, onTap: func() {}}
	swatch.ExtendBaseWidget(swatch)
	for name, w := range map[string]fyne.Widget{
		"chevron":      newChevButton(iconTarget, func() {}),
		"nav button":   newNavButton(iconTarget, "Home", func() {}),
		"rail page":    flatNav(newNavButton(iconTarget, "Tasks", func() {})),
		"music button": newMusicButton(iconTarget, 32, func() {}),
		"sound button": newSoundButton("rain", "Rain", func() {}),
		"tabs":         newSegTabs([]string{"Pomodoro", "Flow"}, nil),
		"colour bar":   newHSLBar(func(float64) color.Color { return color.White }, func(float64) {}),
		"swatch":       swatch,
	} {
		size := w.MinSize().Max(fyne.NewSize(60, 40))
		w.Resize(size)
		r := w.CreateRenderer() // as Fyne makes it again
		r.Refresh()
		for i, o := range r.Objects() {
			if o.Visible() && (o.Size().Width <= 0 || o.Size().Height <= 0) {
				t.Errorf("%s: part %d (%T) is %v after its renderer was remade", name, i, o, o.Size())
			}
		}
	}
}

// flatNav makes b one of the rail's pages.
func flatNav(b *navButton) *navButton {
	b.flat, b.fit, b.dimOff, b.selected = true, true, true, true
	return b
}
