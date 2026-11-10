package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/sound"
)

// Settings > Attributions credits what No-Game includes that others made:
// the recordings behind the ambient sounds (CC BY ones must be credited),
// the fonts and the libraries. Each line is Markdown, its links clickable.

const (
	licPD     = "public domain"
	licCC0    = "[CC0](https://creativecommons.org/publicdomain/zero/1.0/)"
	licCCBY3  = "[CC BY 3.0](https://creativecommons.org/licenses/by/3.0/)"
	licOFL    = "[SIL Open Font License 1.1](https://openfontlicense.org)"
	licBSD3   = "[BSD 3-Clause](https://opensource.org/license/bsd-3-clause)"
	licBSD2   = "[BSD 2-Clause](https://opensource.org/license/bsd-2-clause)"
	licMIT    = "[MIT](https://opensource.org/license/mit)"
	licApache = "[Apache 2.0](https://www.apache.org/licenses/LICENSE-2.0)"
	blanket   = "via [Blanket](https://github.com/rafaelmardojai/blanket)"
)

// soundCredits says where each ambient sound comes from, by its ID (see
// assets/sounds/CREDITS.md).
var soundCredits = map[string]string{
	"rain": "Built from a recording of heavy rain by Q.K. (weather_rain_heavy.ogg in " +
		"[regional_weather](https://github.com/t-affeldt/regional_weather), from " +
		"[mymonths](https://github.com/minetest-mods/mymonths)), " + licCC0,
	"thunder": "Built from a recording of storm thunderbolts from [pdsounds.org](http://www.pdsounds.org/sounds/storm_thunderbolts), " +
		"as sampled by Some_Person for [SuperTux](https://github.com/SuperTux/supertux), " + licPD,
	"fire":   "“Fireplace” by ezwa, [SoundBible 1543](https://soundbible.com/1543-Fireplace.html), " + blanket + ", " + licPD,
	"wind":   "Wind by felix.blume, [freesound 217506](https://freesound.org/people/felix.blume/sounds/217506/), " + blanket + ", " + licCC0,
	"stream": "Stream by gluckose, [freesound 333987](https://freesound.org/people/gluckose/sounds/333987/), " + blanket + ", " + licCC0,
	"birds":  "Birds by kvgarlic, [freesound 156826](https://freesound.org/people/kvgarlic/sounds/156826/), " + blanket + ", " + licCC0,
	"night": "“Crickets Chirping At Night” by Lisa Redfern, [SoundBible 2083](https://soundbible.com/2083-Crickets-Chirping-At-Night.html), " +
		blanket + ", " + licPD,
	"cafe": "“Restaurant Ambiance” by stephan, [SoundBible 1664](https://soundbible.com/1664-Restaurant-Ambiance.html), " + blanket + ", " + licPD,
	"waves": "[Oceanwavescrushing.ogg](https://commons.wikimedia.org/wiki/File:Oceanwavescrushing.ogg) by Luftrum, " + licCCBY3 +
		", via Wikimedia Commons. Cut to a loop and its loudness evened out",
	"white-noise": "Made by No-Game from random numbers, " + licPD,
	"pink-noise":  "Made by No-Game from random numbers, " + licPD,
	"brown-noise": "Made by No-Game from random numbers, " + licPD,
}

// imageCredits are the photos No-Game comes with (assets/backgrounds),
// as app.BuiltinBackgrounds lists them.
var imageCredits = map[string]string{
	"dusk-sky.jpg": "**Dusk sky** (the default background): photo by [freezydreamin](https://unsplash.com/@freezydreamin) on " +
		"[Unsplash](https://unsplash.com/photos/quS7YOKdiXA), [Unsplash License](https://unsplash.com/license)",
	"autumn-lake.jpg": "**Autumn lake**: photo by Shogun on [Pixabay](https://pixabay.com/photos/nature-landscape-fall-9277957/), " +
		"[Pixabay Content License](https://pixabay.com/service/license-summary/)",
}

// fontCredits and libraryCredits are "name: who, licence" lines.
var fontCredits = []string{
	"**Inter** (body text): The Inter Project Authors, [github.com/rsms/inter](https://github.com/rsms/inter), " + licOFL,
	"**JetBrains Mono** (headings and numbers): The JetBrains Mono Project Authors, " +
		"[github.com/JetBrains/JetBrainsMono](https://github.com/JetBrains/JetBrainsMono), " + licOFL,
	"**Atkinson Hyperlegible** (a font to choose): Braille Institute of America, Inc., " +
		"[brailleinstitute.org/freefont](https://www.brailleinstitute.org/freefont), " + licOFL,
	"**PT Serif** (a font for notes): ParaType Ltd., [paratype.com](https://www.paratype.com/public), " + licOFL,
}

var libraryCredits = []string{
	"**[Go](https://go.dev)**: The Go Authors, " + licBSD3,
	"**[Fyne](https://fyne.io)** (the interface): Fyne.io developers, " + licBSD3,
	"**[Oto](https://github.com/ebitengine/oto)** (sound output): The Oto Authors, " + licApache,
	"**[go-mp3](https://github.com/hajimehoshi/go-mp3)**: Hajime Hoshi, " + licApache,
	"**[oggvorbis](https://github.com/jfreymuth/oggvorbis)**: Johann Freymuth, " + licMIT,
	"**[tag](https://github.com/dhowden/tag)** (song titles and covers): David Howden, " + licBSD2,
	"**[oksvg](https://github.com/srwiley/oksvg)** and **[rasterx](https://github.com/srwiley/rasterx)**: Steven R. Wiley, " + licBSD3,
	"**[Go image, net and sys](https://pkg.go.dev/golang.org/x)**: The Go Authors, " + licBSD3,
	"**[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)** (the database): The Sqlite Authors, " + licBSD3 +
		"; [SQLite](https://sqlite.org) itself is " + licPD,
}

// creditLine is one credit as wrapped text with its links.
func creditLine(md string) fyne.CanvasObject {
	t := widget.NewRichTextFromMarkdown(md)
	// Fyne's Markdown splits a link's text at an underscore
	// ("regional_ weather"): joined again.
	for _, s := range t.Segments {
		if h, ok := s.(*widget.HyperlinkSegment); ok {
			h.Text = strings.ReplaceAll(h.Text, "_ ", "_")
		}
	}
	t.Wrapping = fyne.TextWrapWord
	return t
}

// buildAttributions is the Attributions tab.
func buildAttributions() fyne.CanvasObject {
	intro := caption("No-Game includes work by others, with thanks. Sounds marked CC BY are used under that license, " +
		"which asks for this credit; the others are free of copyright. The photos are used under their sites' licenses.")
	sounds := container.NewVBox()
	for _, s := range sound.Catalog {
		sounds.Add(creditLine("**" + s.Name + "**: " + soundCredits[s.ID]))
	}
	lines := func(ls []string) fyne.CanvasObject {
		box := container.NewVBox()
		for _, l := range ls {
			box.Add(creditLine(l))
		}
		return box
	}
	images := container.NewVBox()
	for _, b := range app.BuiltinBackgrounds {
		images.Add(creditLine(imageCredits[b.File]))
	}
	return container.NewVBox(intro, settingsCard("Sounds", sounds), settingsCard("Images", images), settingsCard("Fonts", lines(fontCredits)),
		settingsCard("Libraries", container.NewVBox(lines(libraryCredits), caption("…and the libraries they use, under their own licenses."))))
}
