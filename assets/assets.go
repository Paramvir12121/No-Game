// Package assets embeds the application icon.
package assets

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

//go:embed icon.png
var iconPNG []byte

// Icon is the app and tray icon.
var Icon = fyne.NewStaticResource("icon.png", iconPNG)
