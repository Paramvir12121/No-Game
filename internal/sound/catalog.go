package sound

// Info is one ambient sound; its loop is assets/sounds/ID.ogg.
type Info struct{ ID, Name string }

// Catalog is every ambient sound, in the order they are shown.
var Catalog = []Info{
	{"rain", "Rain"},
	{"thunder", "Thunder"},
	{"fire", "Fire"},
	{"wind", "Wind"},
	{"stream", "Stream"},
	{"birds", "Birds"},
	{"night", "Night"},
	{"cafe", "Café"},
	{"waves", "Ocean waves"},
	{"white-noise", "White noise"},
	{"pink-noise", "Pink noise"},
	{"brown-noise", "Brown noise"},
}

// Mix is a set of ambient sounds at their volumes (0..1), played together.
type Mix struct {
	Name string             `json:"name"`
	Vols map[string]float64 `json:"vols"`
}

// Mixes are the mixes that come with the app, in the order they are shown.
var Mixes = []Mix{
	{"Rainy café", map[string]float64{"rain": 0.5, "cafe": 0.45}},
	{"Thunderstorm", map[string]float64{"rain": 0.6, "thunder": 0.45, "wind": 0.3}},
	{"Campfire night", map[string]float64{"fire": 0.55, "night": 0.4}},
	{"Forest stream", map[string]float64{"stream": 0.5, "birds": 0.4, "wind": 0.2}},
	{"Seaside", map[string]float64{"waves": 0.6, "wind": 0.25}},
	{"Deep focus", map[string]float64{"brown-noise": 0.45, "rain": 0.25}},
}
