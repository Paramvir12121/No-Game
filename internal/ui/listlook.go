package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/policy"
)

// The Block page's pieces: a card per list, a row per rule, and what the
// list is doing now.

// ---------------------------------------------------------------- line text

// lineText is one line of text, shortened with "…" to its width.
type lineText struct {
	widget.BaseWidget
	text  string
	size  float32 // 0: the theme's text size
	bold  bool
	muted bool
}

func newLineText(size float32, bold, muted bool) *lineText {
	l := &lineText{size: size, bold: bold, muted: muted}
	l.ExtendBaseWidget(l)
	return l
}

func (l *lineText) SetText(s string) {
	if s != l.text {
		l.text = s
		l.Refresh()
	}
}

func (l *lineText) textSize() float32 {
	if l.size > 0 {
		return l.size
	}
	return theme.TextSize()
}

func (l *lineText) CreateRenderer() fyne.WidgetRenderer {
	r := &lineTextRenderer{l: l, txt: canvas.NewText("", nil)}
	r.Refresh()
	return r
}

// The renderer keeps no size of its own (see rowsRenderer).
type lineTextRenderer struct {
	l   *lineText
	txt *canvas.Text
}

func (r *lineTextRenderer) Layout(fyne.Size) {
	l := r.l
	ts, style := l.textSize(), fyne.TextStyle{Bold: l.bold}
	r.txt.Text = ellipsizeTo(l.text, l.Size().Width, ts, style)
	r.txt.TextSize, r.txt.TextStyle = ts, style
	r.txt.Resize(fyne.NewSize(l.Size().Width, fyne.MeasureText("Hg", ts, style).Height))
}

func (r *lineTextRenderer) MinSize() fyne.Size {
	return fyne.NewSize(20, fyne.MeasureText("Hg", r.l.textSize(), fyne.TextStyle{Bold: r.l.bold}).Height)
}

func (r *lineTextRenderer) Refresh() {
	r.txt.Color = cInk()
	if r.l.muted {
		r.txt.Color = cMuted()
	}
	r.Layout(r.l.Size())
	r.txt.Refresh()
}

func (r *lineTextRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.txt} }
func (r *lineTextRenderer) Destroy()                     {}

// ---------------------------------------------------------------- pill

// pill is a small rounded label: "Blocking now", "Paused".
type pill struct {
	obj *fyne.Container
	bg  *canvas.Rectangle
	txt *canvas.Text
}

func newPill() *pill {
	p := &pill{bg: canvas.NewRectangle(color.Transparent), txt: canvas.NewText("", nil)}
	p.bg.CornerRadius = 8
	p.txt.TextSize = theme.CaptionTextSize()
	p.txt.TextStyle.Bold = true
	p.obj = container.NewStack(p.bg, container.New(layout.NewCustomPaddedLayout(2, 2, 7, 7), p.txt))
	p.obj.Hide()
	return p
}

// set shows text, in blocking's colour (ember) if strong, or hides the
// pill.
func (p *pill) set(text string, strong bool) {
	if text == "" {
		p.obj.Hide()
		return
	}
	p.txt.Text = text
	if strong {
		p.bg.FillColor, p.txt.Color = cBlocks(), theme.Color(theme.ColorNameForeground) // 5:1
	} else {
		p.bg.FillColor, p.txt.Color = tileFill(), cMuted()
	}
	p.obj.Show()
	p.obj.Refresh()
}

// ---------------------------------------------------------------- list card

// listCard is a list in the side list: its colour, name, what it holds,
// where it is used, and whether it is blocking now.
type listCard struct {
	widget.BaseWidget
	swatch             *canvas.Rectangle
	name, holds, where *lineText
	state              *pill
	warn               *widget.Icon // a rule that can't block anything
	content            *fyne.Container
}

func newListCard() *listCard {
	c := &listCard{swatch: canvas.NewRectangle(mutedInk), state: newPill(), warn: widget.NewIcon(theme.WarningIcon())}
	c.swatch.CornerRadius = 3
	c.swatch.SetMinSize(fyne.NewSize(12, 12))
	small := theme.CaptionTextSize() + 1
	c.name, c.holds, c.where = newLineText(0, true, false), newLineText(small, false, true), newLineText(small, false, true)
	left := container.New(layout.NewCustomPaddedLayout(5, 0, 0, 4), container.NewVBox(c.swatch))
	// The pill sits beside the name only, so the lines under it have the
	// card's whole width ("Used by focus sessions" isn't cut short).
	head := container.NewBorder(nil, nil, nil, container.NewHBox(c.state.obj, c.warn), c.name)
	c.content = container.New(layout.NewCustomPaddedLayout(6, 6, 2, 2),
		container.NewBorder(nil, nil, left, nil, container.NewVBox(head, c.holds, c.where)))
	c.ExtendBaseWidget(c)
	return c
}

func (c *listCard) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(c.content) }

// show fills the card in for l.
func (c *listCard) show(l model.BlockList, info listInfo, warned bool) {
	c.swatch.FillColor = parseHex(l.Color)
	c.swatch.Refresh()
	c.name.SetText(l.Name)
	c.holds.SetText(holdsText(info.programs, info.sites))
	c.where.SetText(info.where)
	switch {
	case len(info.status.On) > 0:
		c.state.set("Blocking now", true)
	case len(info.status.Paused) > 0:
		c.state.set("Paused", false)
	default:
		c.state.set("", false)
	}
	c.warn.Hidden = !warned
	c.warn.Refresh()
	c.content.Refresh() // laid out again: the pill's width changes with its text
}

// listInfo is what a list's card says.
type listInfo struct {
	programs, sites int
	where           string // where it is used, briefly
	status          app.ListStatus
}

// holdsText is "12 programs · 3 websites".
func holdsText(programs, sites int) string {
	plural := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	switch {
	case programs == 0 && sites == 0:
		return "Empty"
	case sites == 0:
		return plural(programs, "program")
	case programs == 0:
		return plural(sites, "website")
	}
	return plural(programs, "program") + " · " + plural(sites, "website")
}

// ---------------------------------------------------------------- rule rows

// ruleRow is a rule in the editor: what kind it is, its name (and file),
// and a ✕ to take it off that shows while the pointer is on the row.
type ruleRow struct {
	widget.BaseWidget
	bg      *canvas.Rectangle
	x       *removeX
	content fyne.CanvasObject
	hovered bool
}

func newRuleRow(r model.BlockRule, tips *tipLayer, remove func()) *ruleRow {
	row := &ruleRow{bg: canvas.NewRectangle(color.Transparent)}
	row.bg.CornerRadius = 6
	row.x = newRemoveX(row, tips, remove)
	title, sub := newLineText(0, false, false), newLineText(theme.CaptionTextSize()+1, false, true)
	if name := friendlyName(r); name != "" {
		title.SetText(name)
		sub.SetText(r.Value)
	} else {
		title.SetText(r.Value)
		sub.SetText(ruleNouns[r.Kind])
	}
	icon := widget.NewIcon(ruleIcon(r.Kind))
	var body fyne.CanvasObject = container.New(layout.NewCustomPaddedLayout(4, 4, 6, 2),
		container.NewBorder(nil, nil, container.NewCenter(icon), container.NewCenter(row.x),
			container.New(layout.NewCustomPaddedLayout(0, 0, 4, 0), container.NewVBox(title, sub))))
	// A rule that can't block anything says why, under it; it is still
	// saved.
	if w := policy.RuleWarning(r.Kind, r.Value); w != "" {
		warn := widget.NewLabel(w)
		warn.Wrapping = fyne.TextWrapWord
		warn.Importance = widget.WarningImportance
		body = container.NewVBox(body, container.NewBorder(nil, nil, widget.NewIcon(theme.WarningIcon()), nil, warn))
	}
	row.content = container.NewStack(row.bg, body)
	row.ExtendBaseWidget(row)
	return row
}

func (r *ruleRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.content) }

func (r *ruleRow) MouseIn(*desktop.MouseEvent)    { r.hovered = true; r.restyle() }
func (r *ruleRow) MouseMoved(*desktop.MouseEvent) {}
func (r *ruleRow) MouseOut()                      { r.hovered = false; r.restyle() }

// restyle shows the hover: a tinted row and its ✕. Moving onto the ✕
// leaves the row, so the ✕ stays while either has the pointer.
func (r *ruleRow) restyle() {
	r.bg.FillColor = color.Transparent
	if r.hovered || r.x.hovered {
		r.bg.FillColor = theme.Color(theme.ColorNameHover)
	}
	r.bg.Refresh()
	r.x.Refresh()
}

// removeX is a rule row's ✕. It is always there to click, but drawn only
// while the pointer is on its row.
type removeX struct {
	widget.BaseWidget
	keyFocus
	row     *ruleRow
	tips    *tipLayer
	onTap   func()
	hovered bool
}

func newRemoveX(row *ruleRow, tips *tipLayer, onTap func()) *removeX {
	x := &removeX{row: row, tips: tips, onTap: onTap}
	x.ExtendBaseWidget(x)
	return x
}

func (x *removeX) shown() bool { return x.hovered || x.row.hovered }

func (x *removeX) Tapped(*fyne.PointEvent) {
	x.tips.hide(x)
	x.onTap()
}
func (x *removeX) Cursor() desktop.Cursor { return desktop.PointerCursor }
func (x *removeX) MouseIn(*desktop.MouseEvent) {
	x.hovered = true
	x.tips.showFor(x, "Take off the list")
	x.row.restyle()
}
func (x *removeX) MouseMoved(*desktop.MouseEvent) {}
func (x *removeX) MouseOut() {
	x.hovered = false
	x.tips.hide(x)
	x.row.restyle()
}

func (x *removeX) CreateRenderer() fyne.WidgetRenderer {
	x.focusable(x, func() string { return "Remove" }, func() { x.Tapped(nil) })
	return focusRinged(&x.keyFocus, x.drawn(), 100)
}

func (x *removeX) drawn() fyne.WidgetRenderer {
	r := &removeXRenderer{x: x, bg: canvas.NewCircle(color.Transparent),
		img: canvas.NewImageFromResource(theme.NewColoredResource(theme.CancelIcon(), theme.ColorNameForeground))}
	r.img.FillMode = canvas.ImageFillContain
	r.Refresh()
	return r
}

type removeXRenderer struct {
	x   *removeX
	bg  *canvas.Circle
	img *canvas.Image
}

const removeXD = 28

func (r *removeXRenderer) Layout(size fyne.Size) {
	x, y := (size.Width-removeXD)/2, (size.Height-removeXD)/2
	r.bg.Move(fyne.NewPos(x, y))
	r.bg.Resize(fyne.NewSize(removeXD, removeXD))
	const pad = 7
	r.img.Move(fyne.NewPos(x+pad, y+pad))
	r.img.Resize(fyne.NewSize(removeXD-2*pad, removeXD-2*pad))
}

func (r *removeXRenderer) MinSize() fyne.Size { return fyne.NewSize(removeXD+4, removeXD+4) }

func (r *removeXRenderer) Refresh() {
	r.Layout(r.x.Size()) // a remade renderer is never laid out (see rowsRenderer)
	r.bg.FillColor = color.Transparent
	if r.x.hovered {
		r.bg.FillColor = theme.Color(theme.ColorNamePressed)
	}
	r.img.Hidden = !r.x.shown()
	r.bg.Refresh()
	r.img.Refresh()
}

func (r *removeXRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.bg, r.img} }
func (r *removeXRenderer) Destroy()                     {}

// ruleNouns say what an unnamed rule is, under it.
var ruleNouns = map[model.RuleKind]string{
	model.RuleExeName: "Program",
	model.RuleExePath: "Full path",
	model.RuleGlob:    "Pattern",
	model.RuleWebsite: "Website",
}

func ruleIcon(k model.RuleKind) fyne.Resource {
	switch k {
	case model.RuleExePath:
		return theme.FolderIcon()
	case model.RuleGlob:
		return theme.SearchIcon()
	case model.RuleWebsite:
		return iconGlobe
	}
	return theme.ComputerIcon()
}

// friendlyName is the name of an app or website the quick-add buttons
// know ("Steam" for steam.exe), or "".
func friendlyName(r model.BlockRule) string {
	switch r.Kind {
	case model.RuleExeName:
		for _, g := range [][]quickApp{quickLaunchers, quickApps} {
			for _, a := range g {
				if contains(a.exes, r.Value) {
					return a.name
				}
			}
		}
	case model.RuleWebsite:
		for _, q := range quickSites {
			if strings.EqualFold(q.domain, r.Value) {
				return q.name
			}
		}
	}
	return ""
}

// ---------------------------------------------------------------- status

// listStatusText is what a list is doing now ("Blocking now: Study until
// 12:00.") and what taking rules off it takes.
// blockingHeadline is the headline of a list that blocks now: until when
// (the latest of what blocks it, if all of them end).
func blockingHeadline(st app.ListStatus, h12 bool) string {
	var last time.Time
	for _, s := range st.On {
		if s.Until.IsZero() {
			return "Blocking now"
		}
		if s.Until.After(last) {
			last = s.Until
		}
	}
	if last.IsZero() {
		return "Blocking now"
	}
	return "Blocking until " + hhmm(last, h12)
}

func listStatusText(st app.ListStatus, h12 bool) (now, change string) {
	until := func(srcs []policy.Source) string {
		var parts []string
		for _, s := range srcs {
			part := s.Title
			if !s.Until.IsZero() {
				part += " until " + hhmm(s.Until, h12)
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, ", ")
	}
	var sentences []string
	if len(st.On) > 0 {
		sentences = append(sentences, "Blocking now: "+until(st.On)+".")
	}
	if len(st.Paused) > 0 {
		var names []string
		for _, s := range st.Paused {
			names = append(names, s.Title)
		}
		sentences = append(sentences, "Paused: "+strings.Join(names, ", ")+".")
	}
	for _, s := range st.Soon {
		sentences = append(sentences, s.Title+" starts at "+hhmm(s.Start, h12)+".")
	}
	if len(sentences) == 0 {
		sentences = append(sentences, "Not blocking now.")
	}
	now = strings.Join(sentences, " ")

	wait := ""
	if st.Wait > 0 {
		wait = mins(st.Wait.Round(time.Minute))
	}
	switch {
	case st.Refused:
		change = "Saving adds items at once. A strict block is using this list: nothing can be taken off it until that block ends."
	case st.Unlock && wait != "":
		change = "Saving adds items at once; taking items off needs an unlock, then waits " + wait + "."
	case wait != "":
		change = "Saving adds items at once; taking items off waits " + wait + "."
	case st.Unlock && st.Timer:
		change = "Focus sessions block this list: saving adds items at once; taking items off needs an unlock."
	case st.Unlock:
		change = "Saving adds items at once; taking items off needs an unlock."
	default:
		change = "Changes apply as soon as you save."
	}
	return now, change
}
