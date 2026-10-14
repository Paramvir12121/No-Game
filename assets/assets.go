// Package assets embeds the application icon, fonts and ambient sounds.
package assets

import (
	"embed"

	"fyne.io/fyne/v2"
)

//go:embed icon.png
var iconPNG []byte

// Icon is the app and tray icon.
var Icon = fyne.NewStaticResource("icon.png", iconPNG)

// Fonts (SIL Open Font License; see fonts/*-OFL.txt): Inter for body text,
// JetBrains Mono for headings and large numbers.
var (
	//go:embed fonts/Inter-Regular.ttf
	interRegular []byte
	//go:embed fonts/Inter-SemiBold.ttf
	interSemiBold []byte
	//go:embed fonts/Inter-Italic.ttf
	interItalic []byte
	//go:embed fonts/Inter-SemiBoldItalic.ttf
	interSemiBoldItalic []byte
	//go:embed fonts/JetBrainsMono-Bold.ttf
	monoBold []byte
	//go:embed fonts/JetBrainsMono-SemiBold.ttf
	monoSemiBold []byte

	InterRegular        = fyne.NewStaticResource("Inter-Regular.ttf", interRegular)
	InterSemiBold       = fyne.NewStaticResource("Inter-SemiBold.ttf", interSemiBold)
	InterItalic         = fyne.NewStaticResource("Inter-Italic.ttf", interItalic)
	InterSemiBoldItalic = fyne.NewStaticResource("Inter-SemiBoldItalic.ttf", interSemiBoldItalic)
	MonoBold            = fyne.NewStaticResource("JetBrainsMono-Bold.ttf", monoBold)
	MonoSemiBold        = fyne.NewStaticResource("JetBrainsMono-SemiBold.ttf", monoSemiBold)
)

// Sounds holds the ambient sound loops (sounds/NAME.ogg), all free of
// copyright; see sounds/CREDITS.md.
//
//go:embed sounds/*.ogg
var Sounds embed.FS
