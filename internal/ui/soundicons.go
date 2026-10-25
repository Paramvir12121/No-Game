package ui

import (
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
)

// Line icons for the ambient sounds, drawn with strokes on a 24px grid.
// Fyne recolours only fills, so each icon is built in the colour it is
// shown in (see soundIcon).
var soundIconPaths = map[string][]string{
	"rain": {
		"M7 15h9.5a3.5 3.5 0 0 0 .4-7A5.5 5.5 0 0 0 6.3 9.2A3 3 0 0 0 7 15z",
		"M8.5 18l-1 2.5", "M12.5 18l-1 2.5", "M16.5 18l-1 2.5",
	},
	"thunder": {
		"M7 15h9.5a3.5 3.5 0 0 0 .4-7A5.5 5.5 0 0 0 6.3 9.2A3 3 0 0 0 7 15z",
		"M12.8 15.5l-2.3 3.5h3l-2 3.5",
	},
	"fire": {
		"M12 3c.6 3.2 5 5.3 5 10.2a5 5 0 0 1-10 0c0-2.3 1-4 2.3-5.2.1 1.6.8 2.8 1.9 3.3C10.9 8.6 11 5.6 12 3z",
		"M12 18.2a2 2 0 0 1-2-2c0-1.2 1-2 2-3.3 1 1.3 2 2.1 2 3.3a2 2 0 0 1-2 2z",
	},
	"wind": {
		"M3 8.5h10a2.5 2.5 0 1 0-2.5-2.5",
		"M3 12.5h15a2.5 2.5 0 1 1-2.5 2.5",
		"M3 16.5h6.5a2 2 0 1 1-2 2",
	},
	"stream": {
		"M3 8c1.5-1.4 3-1.4 4.5 0s3 1.4 4.5 0 3-1.4 4.5 0 3 1.4 4.5 0",
		"M3 12.5c1.5-1.4 3-1.4 4.5 0s3 1.4 4.5 0 3-1.4 4.5 0 3 1.4 4.5 0",
		"M3 17c1.5-1.4 3-1.4 4.5 0s3 1.4 4.5 0 3-1.4 4.5 0 3 1.4 4.5 0",
	},
	"birds": {
		"M2.5 9.5c1.8-2 3.8-2 5 .2 1.2-2.2 3.2-2.2 5-.2",
		"M11.5 16c1.4-1.6 3-1.6 4 .2 1-1.8 2.6-1.8 4-.2",
		"M15 6.5c.9-1 1.9-1 2.5.1.6-1.1 1.6-1.1 2.5-.1",
	},
	"night": {
		"M19.5 14.8A7.8 7.8 0 1 1 9.2 4.5a6.2 6.2 0 0 0 10.3 10.3z",
		"M17 3.5v3", "M15.5 5h3",
	},
	"cafe": {
		"M5 10h11v4a5 5 0 0 1-5 5h-1a5 5 0 0 1-5-5z",
		"M16 11.5h1.2a2.3 2.3 0 0 1 0 4.6H16",
		"M8.5 3.5c-.7.9.7 1.8 0 3", "M12 3.5c-.7.9.7 1.8 0 3",
	},
	// A wave curling over as it breaks, over the sea.
	"waves": {
		"M3 16c2.8 0 4.6-2.3 5.6-5.2C9.8 7.4 12.4 5 15.8 5c2.7 0 4.6 1.5 5.2 3.5-1.4-.9-3.5-.8-4.6.7-1.2 1.6-.5 3.9 1.6 4.3",
		"M3 20c1.5-1.2 3-1.2 4.5 0s3 1.2 4.5 0 3-1.2 4.5 0 3 1.2 4.5 0",
	},
	// Noise: bars as tall as each band's loudness, flat for white noise
	// and falling off towards the treble for pink and brown.
	"white-noise": noiseBars([]float32{6, 7, 6, 7, 6, 7, 6}),
	"pink-noise":  noiseBars([]float32{9, 8, 7, 6, 5, 4, 3}),
	"brown-noise": noiseBars([]float32{11, 9, 6.5, 4.5, 3, 2, 1.5}),
}

func noiseBars(h []float32) []string {
	out := make([]string, len(h))
	for i, v := range h {
		x := 4 + float32(i)*16/float32(len(h)-1)
		out[i] = fmt.Sprintf("M%.1f %.1fv%.1f", x, 12-v, 2*v)
	}
	return out
}

// soundIcon is the line icon for a sound in colour c.
func soundIcon(id string, c color.Color) fyne.Resource {
	r, g, b, _ := c.RGBA()
	hexc := fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
	var sb strings.Builder
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`)
	for _, d := range soundIconPaths[id] {
		fmt.Fprintf(&sb, `<path d="%s" fill="none" stroke="%s" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>`, d, hexc)
	}
	sb.WriteString(`</svg>`)
	return fyne.NewStaticResource("sound-"+id+"-"+hexc[1:]+".svg", []byte(sb.String()))
}
