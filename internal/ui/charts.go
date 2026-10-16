package ui

import (
	"fmt"
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Charts are drawn from canvas primitives. A chart is a widget whose draw
// function returns the marks for a given size plus hover targets; the widget
// shows a tooltip for the target under the mouse.

type hit struct {
	pos  fyne.Position
	size fyne.Size
	tip  string
	id   int // passed to onTap; 0 = not clickable
}

func (h hit) contains(p fyne.Position) bool {
	return p.X >= h.pos.X && p.X <= h.pos.X+h.size.Width && p.Y >= h.pos.Y && p.Y <= h.pos.Y+h.size.Height
}

type drawFunc func(size fyne.Size) ([]fyne.CanvasObject, []hit)

type chart struct {
	widget.BaseWidget
	min    fyne.Size
	draw   drawFunc
	objs   []fyne.CanvasObject
	hits   []hit
	size   fyne.Size
	tipBg  *canvas.Rectangle
	tipTxt *canvas.Text
	onTap  func(id int)
}

func newChart(min fyne.Size, draw drawFunc) *chart {
	c := &chart{min: min, draw: draw}
	c.tipBg = canvas.NewRectangle(theme.Color(theme.ColorNameOverlayBackground))
	c.tipBg.CornerRadius = 4
	c.tipBg.StrokeWidth = 1
	c.tipTxt = canvas.NewText("", theme.Color(theme.ColorNameForeground))
	c.tipTxt.TextSize = theme.CaptionTextSize() + 1
	c.tipBg.Hide()
	c.tipTxt.Hide()
	c.ExtendBaseWidget(c)
	return c
}

// setDraw swaps the draw function (new data) and repaints.
func (c *chart) setDraw(d drawFunc) {
	c.draw = d
	c.Refresh()
}

func (c *chart) CreateRenderer() fyne.WidgetRenderer { return &chartRenderer{c} }

// Tapped calls onTap with the id of the clickable target under the pointer.
func (c *chart) Tapped(e *fyne.PointEvent) {
	if c.onTap == nil {
		return
	}
	for i := len(c.hits) - 1; i >= 0; i-- {
		if h := c.hits[i]; h.id != 0 && h.contains(e.Position) {
			c.onTap(h.id)
			return
		}
	}
}

func (c *chart) MouseIn(e *desktop.MouseEvent) { c.MouseMoved(e) }
func (c *chart) MouseMoved(e *desktop.MouseEvent) {
	for i := len(c.hits) - 1; i >= 0; i-- {
		h := c.hits[i]
		if h.contains(e.Position) && h.tip != "" {
			c.tipTxt.Text = h.tip
			c.tipTxt.Color = theme.Color(theme.ColorNameForeground)
			c.tipBg.FillColor = theme.Color(theme.ColorNameOverlayBackground)
			c.tipBg.StrokeColor = cBaseline()
			ts := c.tipTxt.MinSize()
			pad := float32(6)
			w, hgt := ts.Width+2*pad, ts.Height+2*pad
			x := e.Position.X + 12
			if x+w > c.size.Width {
				x = e.Position.X - w - 8
			}
			if x < 0 {
				x = 0
			}
			y := e.Position.Y - hgt - 6
			if y < 0 {
				y = e.Position.Y + 16
			}
			c.tipBg.Move(fyne.NewPos(x, y))
			c.tipBg.Resize(fyne.NewSize(w, hgt))
			c.tipTxt.Move(fyne.NewPos(x+pad, y+pad))
			c.tipBg.Show()
			c.tipTxt.Show()
			c.tipBg.Refresh()
			c.tipTxt.Refresh()
			return
		}
	}
	c.MouseOut()
}

func (c *chart) MouseOut() {
	if c.tipBg.Visible() {
		c.tipBg.Hide()
		c.tipTxt.Hide()
	}
}

type chartRenderer struct{ c *chart }

func (r *chartRenderer) Layout(size fyne.Size) {
	// Fyne lays a widget out again whenever something in it refreshes, an
	// image finishing loading for one. The marks depend only on the size and
	// the data (Refresh), so they are redrawn only when the size changes:
	// redrawing here would make new images, whose loading would lay the
	// chart out again, endlessly (an idle Home used 3 cores this way).
	if size == r.c.size && r.c.objs != nil {
		return
	}
	r.c.size = size
	r.rebuild()
}

func (r *chartRenderer) rebuild() {
	if r.c.size.Width <= 0 || r.c.draw == nil {
		r.c.objs, r.c.hits = nil, nil
		return
	}
	r.c.objs, r.c.hits = r.c.draw(r.c.size)
}

func (r *chartRenderer) MinSize() fyne.Size { return r.c.min }
func (r *chartRenderer) Refresh() {
	r.rebuild()
	canvas.Refresh(r.c)
}
func (r *chartRenderer) Objects() []fyne.CanvasObject {
	return append(append([]fyne.CanvasObject{}, r.c.objs...), r.c.tipBg, r.c.tipTxt)
}
func (r *chartRenderer) Destroy() {}

// ------------------------------------------------------------- primitives

func text(s string, c color.Color, size float32, align fyne.TextAlign) *canvas.Text {
	t := canvas.NewText(s, c)
	t.TextSize = size
	t.Alignment = align
	return t
}

func place(o fyne.CanvasObject, x, y, w, h float32) fyne.CanvasObject {
	o.Move(fyne.NewPos(x, y))
	o.Resize(fyne.NewSize(w, h))
	return o
}

func hline(x1, x2, y float32, c color.Color) fyne.CanvasObject {
	l := canvas.NewLine(c)
	l.StrokeWidth = 1
	l.Position1, l.Position2 = fyne.NewPos(x1, y), fyne.NewPos(x2, y)
	return l
}

// bar draws a column with a 4px rounded top anchored square to the baseline.
func bar(x, y, w, h float32, c color.Color) []fyne.CanvasObject {
	if h <= 0 {
		return nil
	}
	r := canvas.NewRectangle(c)
	rad := float32(4)
	if rad > w/2 {
		rad = w / 2
	}
	if h < rad*2 {
		rad = h / 2
	}
	r.CornerRadius = rad
	out := []fyne.CanvasObject{place(r, x, y, w, h)}
	if h > rad {
		sq := canvas.NewRectangle(c)
		out = append(out, place(sq, x, y+h-rad, w, rad))
	}
	return out
}

// niceScale picks a round grid step so that max fits in at most 4 steps.
// steps lists allowed step sizes (ascending); nil means 1-2-2.5-5 × 10^n.
func niceScale(max float64, steps []float64) (top, step float64) {
	if max <= 0 {
		max = 1
	}
	if steps == nil {
		raw := max / 4
		exp := math.Pow(10, math.Floor(math.Log10(raw)))
		for _, m := range []float64{1, 2, 2.5, 5, 10} {
			if m*exp >= raw {
				step = m * exp
				break
			}
		}
	} else {
		step = steps[len(steps)-1]
		for _, s := range steps {
			if max/s <= 4 {
				step = s
				break
			}
		}
		for max/step > 4 { // beyond the table: keep doubling
			step *= 2
		}
	}
	return math.Ceil(max/step) * step, step
}

// minuteSteps are hour-friendly grid steps for minute values.
var minuteSteps = []float64{5, 10, 15, 30, 60, 120, 180, 240, 360, 480, 720}

// ------------------------------------------------------------- bar chart

type barSpec struct {
	values []float64
	labels []string // x labels (thinned to avoid collisions)
	tips   []string // per-bar tooltip
	color  color.Color
	goal   float64 // 0 = none
	fmtY   func(float64) string
	steps  []float64 // allowed grid steps (nil = 1-2-5)
	// stacked segments: when set, values is ignored
	stacks [][]float64
	colors []color.Color
}

func (b barSpec) draw(size fyne.Size) ([]fyne.CanvasObject, []hit) {
	var objs []fyne.CanvasObject
	var hits []hit
	cap := theme.CaptionTextSize()
	left, bottom, top := float32(44), float32(cap+8), float32(8)
	plotW, plotH := size.Width-left-4, size.Height-bottom-top
	if plotW <= 10 || plotH <= 10 {
		return nil, nil
	}
	n := len(b.values)
	totals := b.values
	if b.stacks != nil {
		n = len(b.stacks)
		totals = make([]float64, n)
		for i, s := range b.stacks {
			for _, v := range s {
				totals[i] += v
			}
		}
	}
	max := b.goal
	for _, v := range totals {
		if v > max {
			max = v
		}
	}
	max, step := niceScale(max, b.steps)
	y := func(v float64) float32 { return top + plotH - float32(v/max)*plotH }

	// Recessive grid: hairlines at round values.
	for v := step; v <= max+step/2; v += step {
		gy := y(v)
		objs = append(objs, hline(left, left+plotW, gy, cGrid()))
		objs = append(objs, place(text(b.fmtY(v), cMuted(), cap, fyne.TextAlignTrailing), 0, gy-cap/2-2, left-6, cap))
	}
	objs = append(objs, hline(left, left+plotW, top+plotH, cBaseline()))
	if n == 0 {
		return objs, nil
	}

	slot := plotW / float32(n)
	bw := slot * 0.7
	if bw > 28 {
		bw = 28
	}
	if gap := slot - bw; gap < 2 { // keep a 2px surface gap between bars
		bw = slot - 2
	}
	if bw < 1 {
		bw = 1
	}
	for i := 0; i < n; i++ {
		x := left + float32(i)*slot + (slot-bw)/2
		if b.stacks == nil {
			h := float32(b.values[i]/max) * plotH
			objs = append(objs, bar(x, top+plotH-h, bw, h, b.color)...)
		} else {
			base := top + plotH
			segs := b.stacks[i]
			for k, v := range segs {
				h := float32(v/max) * plotH
				if h <= 0 {
					continue
				}
				gap := float32(0)
				if base < top+plotH {
					gap = 2 // surface gap between stacked segments
				}
				r := canvas.NewRectangle(b.colors[k])
				objs = append(objs, place(r, x, base-h, bw, h-gap))
				base -= h
			}
		}
		tip := ""
		if i < len(b.tips) {
			tip = b.tips[i]
		}
		hits = append(hits, hit{pos: fyne.NewPos(left+float32(i)*slot, top), size: fyne.NewSize(slot, plotH), tip: tip})
	}
	if b.goal > 0 {
		gy := y(b.goal)
		for x := left; x < left+plotW; x += 8 { // dashed
			objs = append(objs, hline(x, x+4, gy, cMuted()))
		}
		objs = append(objs, place(text("goal", cMuted(), cap, fyne.TextAlignTrailing), left, gy-cap-3, plotW, cap))
	}
	// X labels, thinned so they never collide.
	if len(b.labels) == n {
		every := 1
		for every < n && float32(every)*slot < 34 {
			every++
		}
		for i := 0; i < n; i += every {
			cx := left + float32(i)*slot + slot/2
			objs = append(objs, place(text(b.labels[i], cMuted(), cap, fyne.TextAlignCenter), cx-30, top+plotH+3, 60, cap))
		}
	}
	return objs, hits
}

// ------------------------------------------------------------- heatmap

type heatSpec struct {
	rows, cols int
	value      func(r, c int) float64 // < 0 means "no cell"
	tip        func(r, c int) string
	rowLabel   func(r int) string
	colLabel   func(c int) string // "" to skip
	cell       float32            // max cell size (0 = fill)
}

func (h heatSpec) draw(size fyne.Size) ([]fyne.CanvasObject, []hit) {
	var objs []fyne.CanvasObject
	var hits []hit
	cap := theme.CaptionTextSize()
	left, top := float32(34), float32(cap+6)
	cw := (size.Width - left) / float32(h.cols)
	ch := (size.Height - top) / float32(h.rows)
	if h.cell > 0 {
		cw, ch = math32min(cw, h.cell), math32min(ch, h.cell)
		s := math32min(cw, ch)
		cw, ch = s, s
	}
	max := 0.0
	for r := 0; r < h.rows; r++ {
		for c := 0; c < h.cols; c++ {
			if v := h.value(r, c); v > max {
				max = v
			}
		}
	}
	for r := 0; r < h.rows; r++ {
		if lbl := h.rowLabel(r); lbl != "" {
			objs = append(objs, place(text(lbl, cMuted(), cap, fyne.TextAlignTrailing), 0, top+float32(r)*ch+(ch-cap)/2-1, left-6, cap))
		}
	}
	for c := 0; c < h.cols; c++ {
		if lbl := h.colLabel(c); lbl != "" {
			objs = append(objs, place(text(lbl, cMuted(), cap, fyne.TextAlignLeading), left+float32(c)*cw, 0, 60, cap))
		}
		for r := 0; r < h.rows; r++ {
			v := h.value(r, c)
			if v < 0 {
				continue
			}
			f := 0.0
			if max > 0 {
				f = v / max
			}
			rect := canvas.NewRectangle(seq(f))
			rect.CornerRadius = 2
			x, y := left+float32(c)*cw, top+float32(r)*ch
			objs = append(objs, place(rect, x+1, y+1, cw-2, ch-2)) // 2px surface gap
			hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(cw, ch), tip: h.tip(r, c)})
		}
	}
	return objs, hits
}

func math32min(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// ------------------------------------------------------------- horizontal bars

type hbarItem struct {
	label string
	value float64
	text  string // value label
}

func hbarDraw(items []hbarItem, c color.Color) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		var objs []fyne.CanvasObject
		var hits []hit
		ts := theme.TextSize()
		row := ts + 14
		labelW := size.Width * 0.38
		valueW := float32(40)
		for _, it := range items {
			if w := fyne.MeasureText(it.text, ts, fyne.TextStyle{}).Width + 8; w > valueW {
				valueW = w
			}
		}
		barW := size.Width - labelW - valueW - 12
		max := 0.0
		for _, it := range items {
			if it.value > max {
				max = it.value
			}
		}
		if len(items) == 0 {
			objs = append(objs, place(text("No data yet", cMuted(), ts, fyne.TextAlignLeading), 0, 0, size.Width, ts))
			return objs, nil
		}
		for i, it := range items {
			y := float32(i) * row
			lbl := text(ellipsize(it.label, int(labelW/(ts*0.55))), cInk(), ts, fyne.TextAlignLeading)
			objs = append(objs, place(lbl, 0, y+(row-ts)/2-2, labelW, ts))
			w := float32(0)
			if max > 0 {
				w = float32(it.value/max) * barW
			}
			if w > 0 {
				r := canvas.NewRectangle(c)
				r.CornerRadius = 3
				objs = append(objs, place(r, labelW+6, y+4, w, row-8))
			}
			objs = append(objs, place(text(it.text, cMuted(), ts, fyne.TextAlignTrailing), size.Width-valueW, y+(row-ts)/2-2, valueW, ts))
			hits = append(hits, hit{pos: fyne.NewPos(0, y), size: fyne.NewSize(size.Width, row), tip: it.label + ": " + it.text})
		}
		return objs, hits
	}
}

func hbarHeight(n int) float32 {
	if n == 0 {
		n = 1
	}
	return float32(n) * (theme.TextSize() + 14)
}

func ellipsize(s string, max int) string {
	r := []rune(s)
	if max < 4 || len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// ------------------------------------------------------------- ring

// ringDraw is a progress ring: track + value arc, big number in the middle.
func ringDraw(frac float64, big, small string, c color.Color) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		d := math32min(size.Width, size.Height)
		cx, cy := size.Width/2, size.Height/2
		// Arc positions are top-left in practice (not centre as documented).
		track := canvas.NewArc(0, 360, 0.84, cGrid())
		track.Move(fyne.NewPos(cx-d/2, cy-d/2))
		track.Resize(fyne.NewSize(d, d))
		objs := []fyne.CanvasObject{track}
		if frac > 0 {
			f := frac
			if f > 1 {
				f = 1
			}
			arc := canvas.NewArc(0, float32(360*f), 0.84, c)
			arc.CornerRadius = 4
			arc.Move(fyne.NewPos(cx-d/2, cy-d/2))
			arc.Resize(fyne.NewSize(d, d))
			objs = append(objs, arc)
		}
		bs := theme.TextSize() * 1.6
		bt := text(big, cInk(), bs, fyne.TextAlignCenter)
		bt.TextStyle.Bold = true
		objs = append(objs, place(bt, 0, cy-bs/2-8, size.Width, bs))
		objs = append(objs, place(text(small, cMuted(), theme.CaptionTextSize(), fyne.TextAlignCenter), 0, cy+bs/2-2, size.Width, theme.CaptionTextSize()))
		return objs, []hit{{pos: fyne.NewPos(0, 0), size: size, tip: fmt.Sprintf("%.0f%% of daily goal", frac*100)}}
	}
}

// legend renders colored swatches with labels (text stays in ink colors).
func legend(names []string, colors []color.Color) fyne.CanvasObject {
	var items []fyne.CanvasObject
	for i, n := range names {
		sw := canvas.NewRectangle(colors[i])
		sw.CornerRadius = 2
		sw.SetMinSize(fyne.NewSize(10, 10))
		items = append(items, container4(sw), widget.NewLabel(n))
	}
	return wrapRow(items...)
}
