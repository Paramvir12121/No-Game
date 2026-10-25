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
