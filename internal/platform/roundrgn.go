package platform

import "math"

// RgnRect is a rectangle of a window region, in pixels: X0, Y0 in, X1, Y1
// out.
type RgnRect struct{ X0, Y0, X1, Y1 int }

// roundRows is a w by h rectangle with corners rounded at radius r, as the
// rows of pixels whose centres lie inside it (rows alike merged). It is
// the same shape a GPU draws for that rounded rectangle, which GDI's
// CreateRoundRectRgn isn't: its corners come out flattened and uneven, so
// a window clipped by it shows steps against the drawn edge.
func roundRows(w, h int, r float64) []RgnRect {
	if w <= 0 || h <= 0 {
		return nil
	}
	r = math.Max(0, math.Min(r, math.Min(float64(w), float64(h))/2))
	var out []RgnRect
	for j := 0; j < h; j++ {
		y := float64(j) + 0.5
		dy := 0.0
		switch {
		case y < r:
			dy = r - y
		case y > float64(h)-r:
			dy = y - (float64(h) - r)
		}
		x0 := 0
		if dy > 0 {
			in := r - math.Sqrt(math.Max(r*r-dy*dy, 0))
			x0 = int(math.Ceil(in - 0.5)) // the first pixel whose centre is inside
		}
		x1 := w - x0
		if x1 <= x0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Y1 == j && out[n-1].X0 == x0 {
			out[n-1].Y1 = j + 1
			continue
		}
		out = append(out, RgnRect{x0, j, x1, j + 1})
	}
	return out
}
