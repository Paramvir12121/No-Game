package ui

import (
	"encoding/json"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// Settings is in three tabs. Appearance and Tracking & data save each
// change as it is made (nothing there is protected); Timers & blocking,
// where a change may need an unlock or wait, has Save and Revert, and
// shows each field changed but not saved in the accent colour.

// The tabs, in order.
const (
	tabAppearance = iota
	tabTimers
	tabTracking
	tabAttributions
)

const timersTitle = "Timers & blocking"

// fieldMark is a Timers & blocking field: its setting (the JSON key) and
// the theme around it that colours it while it is changed.
type fieldMark struct {
	field fyne.CanvasObject
	key   string
	look  *container.ThemeOverride
}

// changedInk is the app's theme with the text in the accent colour, for a
// field changed but not saved (on false: the app's theme as it is).
type changedInk struct{ on bool }

func (c changedInk) app() fyne.Theme { return fyne.CurrentApp().Settings().Theme() }

func (c changedInk) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if c.on && n == theme.ColorNameForeground {
		return accent()
	}
	return c.app().Color(n, v)
}
func (c changedInk) Font(s fyne.TextStyle) fyne.Resource     { return c.app().Font(s) }
func (c changedInk) Icon(n fyne.ThemeIconName) fyne.Resource { return c.app().Icon(n) }
func (c changedInk) Size(n fyne.ThemeSizeName) float32       { return c.app().Size(n) }

// mark registers field as showing setting key, and returns it in the
// theme that colours it when changed.
func (p *settingsPage) mark(field fyne.CanvasObject, key string) fyne.CanvasObject {
	look := container.NewThemeOverride(field, changedInk{})
	p.marks = append(p.marks, fieldMark{field: field, key: key, look: look})
	return look
}

// settingsJSON is st by its settings' keys, as saved.
func settingsJSON(st model.Settings) map[string]json.RawMessage {
	var out map[string]json.RawMessage
	b, _ := json.Marshal(st)
	json.Unmarshal(b, &out)
	return out
}

// showChanges colours each Timers & blocking field that differs from the
// saved settings (a number as typed, even out of range; a password typed),
// and marks the tab while any does.
func (p *settingsPage) showChanges() {
	saved, form := settingsJSON(p.u.svc.Settings()), settingsJSON(p.collect())
	for _, m := range p.marks {
		var changed bool
		switch f := m.field.(type) {
		case *keyEntry:
			changed = strings.TrimSpace(f.Text) != string(saved[m.key])
		case *noPasteEntry:
			changed = f.Text != ""
		default:
			changed = string(form[m.key]) != string(saved[m.key])
		}
		if (m.look.Theme.(changedInk)).on != changed {
			m.look.Theme = changedInk{changed}
			m.look.Refresh()
		}
	}
	if p.tabs != nil {
		title := timersTitle
		if p.saveBtn.dirty {
			title += " •"
		}
		if t := p.tabs.Items[tabTimers]; t.Text != title {
			t.Text = title
			p.tabs.Refresh()
		}
	}
}

// changed lists the settings whose fields show as changed (for tests).
func (p *settingsPage) changed() []string {
	var out []string
	for _, m := range p.marks {
		if m.look.Theme.(changedInk).on {
			out = append(out, m.key)
		}
	}
	return out
}

// saveField saves one change of the tabs that save as they change, on
// the settings as they are now (so a change waiting for Save in Timers &
// blocking stays where it is). A change to what is saved already is
// nothing to save.
func (p *settingsPage) saveField(change func(*model.Settings)) {
	if p.loading {
		return
	}
	st := p.u.svc.Settings()
	before := settingsJSON(st)
	change(&st)
	after := settingsJSON(st)
	same := len(before) == len(after)
	for k, v := range after {
		same = same && string(before[k]) == string(v)
	}
	if same {
		return
	}
	showErr(p.u.w, p.u.svc.SaveSettings(st, ""))
}

// savedNote is "✓ Saved" at the top right of the tabs that save as they
// change: shown a moment after each change, then hidden.
type savedNote struct {
	obj   *fyne.Container
	row   *fyne.Container // the header's buttons, laid out again as it shows and hides
	gen   int
	after func(time.Duration, func()) // when it hides; tests replace it
}

func newSavedNote() *savedNote {
	l := widget.NewLabel("Saved")
	l.Importance = widget.LowImportance
	n := &savedNote{obj: container.NewHBox(widget.NewIcon(theme.ConfirmIcon()), l),
		after: func(d time.Duration, f func()) { settingsLater(d, f) }}
	n.obj.Hide()
	return n
}

// keepRow lays out the shown ones of its objects in a row from the right,
// and is always as big as all of them: Save and Revert on one tab and
// "Saved" on the others take turns without the header moving.
type keepRow struct{}

func (keepRow) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for i, o := range objs {
		m := o.MinSize()
		s.Width += m.Width
		if i > 0 {
			s.Width += theme.Padding()
		}
		s.Height = max(s.Height, m.Height)
	}
	return s
}

func (keepRow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x := size.Width
	for i := len(objs) - 1; i >= 0; i-- {
		o := objs[i]
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		x -= m.Width
		o.Move(fyne.NewPos(x, (size.Height-m.Height)/2))
		o.Resize(m)
		x -= theme.Padding()
	}
}

// settingsLater runs f on the UI thread after d: "Saved" hiding, a typed
// number saving. The tests make it do nothing, so no real timer of theirs
// fires in a later test.
var settingsLater = func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }

// savedFor is how long "Saved" shows.
const savedFor = 1500 * time.Millisecond

func (n *savedNote) show() {
	n.gen++
	gen := n.gen
	n.set(true)
	n.after(savedFor, func() {
		if gen == n.gen {
			n.set(false)
		}
	})
}

func (n *savedNote) set(on bool) {
	if on {
		n.obj.Show()
	} else {
		n.obj.Hide()
	}
	if n.row != nil {
		n.row.Refresh()
	}
}

// pageTabs is a row of tabs on a frosted panel, like the cards under it,
// over the chosen tab's content: the chosen tab is filled with the accent.
// It has the parts of container.AppTabs that Settings uses.
type pageTabs struct {
	Items      []*container.TabItem
	OnSelected func(*container.TabItem)
	obj        fyne.CanvasObject
	btns       []*widget.Button
	body       *fyne.Container // the chosen tab's content
	sel        int
}

func newPageTabs(items ...*container.TabItem) *pageTabs {
	t := &pageTabs{Items: items, body: container.NewStack()}
	row := container.NewHBox()
	for i, it := range items {
		i := i
		b := widget.NewButtonWithIcon(it.Text, it.Icon, func() { t.SelectIndex(i) })
		t.btns = append(t.btns, b)
		row.Add(b)
	}
	bar := container.New(layout.NewCustomPaddedLayout(0, theme.Padding(), 0, 0), glassPad(row, 4, 4, 6, 6))
	t.obj = container.NewBorder(bar, nil, nil, nil, t.body)
	t.show()
	return t
}

// SelectIndex shows tab i, telling OnSelected if it is another.
func (t *pageTabs) SelectIndex(i int) {
	if i < 0 || i >= len(t.Items) || i == t.sel {
		return
	}
	t.sel = i
	t.show()
	if t.OnSelected != nil {
		t.OnSelected(t.Items[i])
	}
}

func (t *pageTabs) SelectedIndex() int { return t.sel }

// Refresh shows the tabs' names as they are now.
func (t *pageTabs) Refresh() {
	for i, b := range t.btns {
		if b.Text != t.Items[i].Text {
			b.SetText(t.Items[i].Text)
		}
	}
}

func (t *pageTabs) show() {
	for i, b := range t.btns {
		b.Importance = widget.LowImportance
		if i == t.sel {
			b.Importance = widget.HighImportance
		}
		b.Refresh()
	}
	t.body.Objects = []fyne.CanvasObject{t.Items[t.sel].Content}
	t.body.Refresh()
}
