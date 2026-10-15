package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
)

// Margins between a page and the window edges (the rail already keeps
// its own distance on the left).
const (
	pageMarginTop    = 16
	pageMarginSide   = 28
	pageMarginLeft   = 22
	pageMarginBottom = 28
	pageGap          = 12 // between the header and the page
	scrollGap        = 12 // between scrolled content and its scroll bar
)

// newPageFrame frames every page but Home: a margin from the window edges
// and a header drawn on the backdrop with the page's title, a short
// description and the page's buttons (actions, may be nil) on the right.
// The header stays put while the body scrolls.
func (u *UI) newPageFrame(title, subtitle string, actions, body fyne.CanvasObject) fyne.CanvasObject {
	_, _, heading := shadowText(title, theme.Size(theme.SizeNameHeadingText), headingStyle)
	if subtitle != "" {
		sub, sh, _ := shadowText(subtitle, theme.TextSize()*0.95, fyne.TextStyle{})
		sub.Color = color.NRGBA{R: 0xfa, G: 0xf8, B: 0xff, A: 0xc8}
		heading = container.NewVBox(heading, newFitLabel(true, sh, sub).obj)
	}
	if actions == nil {
		actions = layout.NewSpacer()
	}
	header := container.New(layout.NewCustomPaddedLayout(6, 0, 4, 0),
		container.NewBorder(nil, nil, nil, container.NewCenter(actions), container.NewVBox(layout.NewSpacer(), heading, layout.NewSpacer())))
	return container.New(layout.NewCustomPaddedLayout(pageMarginTop, pageMarginBottom, pageMarginLeft, pageMarginSide),
		container.NewBorder(container.New(layout.NewCustomPaddedLayout(0, pageGap, 0, 0), header), nil, nil, nil, body))
}

// scrollGutter scrolls content with the scroll bar in a gutter of its own
// to the right of it: the scroll area reaches scrollGap into the page's
// right margin, so the content keeps its place and the bar doesn't cover it.
func scrollGutter(content fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(0, 0, 0, -scrollGap),
		container.NewVScroll(container.New(layout.NewCustomPaddedLayout(0, 0, 0, scrollGap), content)))
}
