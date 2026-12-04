package platform

// Rect is a rectangle on the screen, in pixels: a window, or a monitor's
// work area (the monitor less the taskbar).
type Rect struct{ X, Y, W, H int }

// onScreenMin is how much of a window must show on some monitor, each
// way, for it to count as on the screen: enough to see it and drag it
// back. A window smaller than that must show whole.
const onScreenMin = 48

// PullOnScreen returns where to put the window r so that it can be seen:
// where it is, if enough of it shows on one of the monitors' work areas;
// otherwise moved, as little as needed, wholly into the work area nearest
// to it (its top left corner in the area's, if it is bigger than the
// area). A monitor unplugged, or the resolution lowered, since a window
// was left can leave it off every screen. With no areas known, r stays.
func PullOnScreen(r Rect, areas []Rect) Rect {
	if len(areas) == 0 {
		return r
	}
	needW, needH := min(r.W, onScreenMin), min(r.H, onScreenMin)
	for _, a := range areas {
		if w, h := overlap(r, a); w >= needW && h >= needH {
			return r
		}
	}
	best, bestD := areas[0], -1
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	for _, a := range areas {
		dx := max(a.X-cx, 0, cx-(a.X+a.W))
		dy := max(a.Y-cy, 0, cy-(a.Y+a.H))
		if d := dx*dx + dy*dy; bestD < 0 || d < bestD {
			best, bestD = a, d
		}
	}
	r.X = clampInt(r.X, best.X, best.X+best.W-r.W)
	r.Y = clampInt(r.Y, best.Y, best.Y+best.H-r.H)
	return r
}

// overlap is the size of where a and b meet (0 each way if they don't).
func overlap(a, b Rect) (w, h int) {
	w = min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	h = min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	return max(w, 0), max(h, 0)
}

// clampInt puts v between lo and hi; lo wins when hi < lo.
func clampInt(v, lo, hi int) int {
	return max(min(v, hi), lo)
}

// MenuItem is one line of a window's own menu (PopupMenu): a choice, a
// greyed heading (Disabled, with no action), or a separator.
type MenuItem struct {
	Label     string
	Checked   bool
	Disabled  bool
	Separator bool
}
