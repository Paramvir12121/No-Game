// Package assets embeds the application icon, fonts and ambient sounds.
package assets

import (
	"embed"

	"fyne.io/fyne/v2"
)

//go:embed icon.png
var iconPNG []byte

// Icon is the app and window icon.
var Icon = fyne.NewStaticResource("icon.png", iconPNG)

//go:embed icon-tray.png
var trayPNG []byte

// TrayIcon is a simpler drawing of the icon that still reads at tray size.
var TrayIcon = fyne.NewStaticResource("icon-tray.png", trayPNG)

// Fonts (SIL Open Font License; see fonts/IBMPlex-OFL.txt): IBM Plex Sans
// for body text, IBM Plex Mono for headings and large numbers. They are
// IBM's own static files, unchanged: "Plex" is a Reserved Font Name, so a
// changed copy (a cut of the variable font, say) couldn't keep it.
var (
	//go:embed fonts/IBMPlexSans-Regular.ttf
	sansRegular []byte
	//go:embed fonts/IBMPlexSans-SemiBold.ttf
	sansSemiBold []byte
	//go:embed fonts/IBMPlexSans-Italic.ttf
	sansItalic []byte
	//go:embed fonts/IBMPlexSans-SemiBoldItalic.ttf
	sansSemiBoldItalic []byte
	//go:embed fonts/IBMPlexMono-Bold.ttf
	monoBold []byte
	//go:embed fonts/IBMPlexMono-SemiBold.ttf
	monoSemiBold []byte

	SansRegular        = fyne.NewStaticResource("IBMPlexSans-Regular.ttf", sansRegular)
	SansSemiBold       = fyne.NewStaticResource("IBMPlexSans-SemiBold.ttf", sansSemiBold)
	SansItalic         = fyne.NewStaticResource("IBMPlexSans-Italic.ttf", sansItalic)
	SansSemiBoldItalic = fyne.NewStaticResource("IBMPlexSans-SemiBoldItalic.ttf", sansSemiBoldItalic)
	MonoBold           = fyne.NewStaticResource("IBMPlexMono-Bold.ttf", monoBold)
	MonoSemiBold       = fyne.NewStaticResource("IBMPlexMono-SemiBold.ttf", monoSemiBold)
)

// Fonts to choose (SIL Open Font License; see fonts/*-OFL.txt): Atkinson
// Hyperlegible for the app or Notes, PT Serif for Notes. The Atkinson
// files have arrows added (build/fonts/add_arrows.py): Atkinson
// has none, and Fyne's fallback for them broke the text after them.
var (
	//go:embed fonts/AtkinsonHyperlegible-Regular.ttf
	atkinsonRegular []byte
	//go:embed fonts/AtkinsonHyperlegible-Bold.ttf
	atkinsonBold []byte
	//go:embed fonts/AtkinsonHyperlegible-Italic.ttf
	atkinsonItalic []byte
	//go:embed fonts/AtkinsonHyperlegible-BoldItalic.ttf
	atkinsonBoldItalic []byte
	//go:embed fonts/PTSerif-Regular.ttf
	serifRegular []byte
	//go:embed fonts/PTSerif-Bold.ttf
	serifBold []byte

	AtkinsonRegular    = fyne.NewStaticResource("AtkinsonHyperlegible-Regular.ttf", atkinsonRegular)
	AtkinsonBold       = fyne.NewStaticResource("AtkinsonHyperlegible-Bold.ttf", atkinsonBold)
	AtkinsonItalic     = fyne.NewStaticResource("AtkinsonHyperlegible-Italic.ttf", atkinsonItalic)
	AtkinsonBoldItalic = fyne.NewStaticResource("AtkinsonHyperlegible-BoldItalic.ttf", atkinsonBoldItalic)
	SerifRegular       = fyne.NewStaticResource("PTSerif-Regular.ttf", serifRegular)
	SerifBold          = fyne.NewStaticResource("PTSerif-Bold.ttf", serifBold)
)

// Sounds holds the ambient sound loops (sounds/NAME.ogg): public domain,
// CC0 or CC BY (credited in Settings > Attributions); see sounds/CREDITS.md.
//
//go:embed sounds/*.ogg
var Sounds embed.FS

// Backgrounds holds the photos No-Game comes with (backgrounds/NAME.jpg),
// credited in Settings > Attributions; see backgrounds/CREDITS.md. Each
// has a small copy (backgrounds/thumbs/NAME.jpg, 192 px wide) for Settings'
// recent images, so the photo itself needn't be read to show it there.
//
//go:embed backgrounds/*.jpg backgrounds/thumbs/*.jpg
var Backgrounds embed.FS
