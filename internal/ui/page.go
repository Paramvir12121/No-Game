package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// pageMargin is the space between a page and the window edges (the rail
// already keeps its own distance on the left).
const (
	pageMargin     = 16
	pageMarginLeft = 6
	pageGap        = 10 // between the header and the page
)

// newPageFrame frames every page but Home: a margin from the window edges
// and a frosted header with the page's title, a short description and the
// page's buttons (actions, may be nil) on the right. The header stays put
// while the body scrolls.
func (u *UI) newPageFrame(title, subtitle string, actions, body fyne.CanvasObject) fyne.CanvasObject {
	t := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, headingStyle)
	t.SizeName = theme.SizeNameHeadingText
	heading := fyne.CanvasObject(t)
	if subtitle != "" {
		s := widget.NewLabel(subtitle)
		s.Wrapping = fyne.TextWrapWord
		s.Importance = widget.LowImportance
		s.SizeName = theme.SizeNameCaptionText
		// The two labels' own padding would leave a gap between them.
		heading = container.New(vstack{gap: -2 * theme.InnerPadding()}, t, s)
	}
	if actions == nil {
		actions = layout.NewSpacer()
	}
	header := glassPad(container.NewBorder(nil, nil, nil, container.NewCenter(actions), heading), 12, 12, 14, 16)
	return container.New(layout.NewCustomPaddedLayout(pageMargin, pageMargin, pageMarginLeft, pageMargin),
		container.NewBorder(container.New(layout.NewCustomPaddedLayout(0, pageGap, 0, 0), header), nil, nil, nil, body))
}
