package platform

import "testing"

// A window left where enough of it shows stays; one off every monitor (a
// monitor unplugged since) comes back, wholly, onto the nearest.
func TestPullOnScreen(t *testing.T) {
	left := Rect{0, 0, 1920, 1040}        // the main monitor, less the taskbar
	right := Rect{1920, -200, 1280, 1400} // a second one, taller, set higher
	both := []Rect{left, right}
	for _, c := range []struct {
		name  string
		r     Rect
		areas []Rect
		want  Rect
	}{
		{"inside", Rect{100, 100, 340, 120}, both, Rect{100, 100, 340, 120}},
		{"mostly off the right edge, enough shows", Rect{1860, 100, 340, 120}, []Rect{left}, Rect{1860, 100, 340, 120}},
		{"a sliver shows: pulled in", Rect{1900, 100, 340, 120}, []Rect{{0, 0, 1910, 1040}}, Rect{1570, 100, 340, 120}},
		{"across two monitors", Rect{1800, 300, 340, 120}, both, Rect{1800, 300, 340, 120}},
		{"on a monitor now gone", Rect{3500, 400, 340, 120}, both, Rect{2860, 400, 340, 120}},
		{"above every monitor", Rect{500, -900, 340, 120}, both, Rect{500, 0, 340, 120}},
		{"left of the main one", Rect{-2000, 500, 340, 120}, both, Rect{0, 500, 340, 120}},
		{"under the taskbar", Rect{200, 1035, 340, 120}, []Rect{left}, Rect{200, 920, 340, 120}},
		{"bigger than the screen", Rect{5000, 5000, 3000, 2000}, []Rect{left}, Rect{0, 0, 3000, 2000}},
		{"a small one must show whole", Rect{-10, 10, 30, 30}, []Rect{left}, Rect{0, 10, 30, 30}},
		{"no monitors known", Rect{-5000, 0, 340, 120}, nil, Rect{-5000, 0, 340, 120}},
	} {
		if got := PullOnScreen(c.r, c.areas); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
