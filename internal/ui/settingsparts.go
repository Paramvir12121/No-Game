package ui

import (
	"encoding/json"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// Settings is in tabs. General, Appearance and Tracking & data save each change as
// it is made (nothing there is protected). Timers and Blocking wait for
// Save, each its own (Revert too): a change to the timer doesn't ask for
// the unlock a change on Blocking needs. Each field changed but not saved
// shows in the accent colour, and its tab's name gets a dot.

// The tabs, in order: the most used first (Timers, Blocking), the read
// once last (Instructions, Attributions).
const (
	tabTimers = iota
	tabBlocking
	tabGeneral
	tabAppearance
	tabTracking
	tabDevices
	tabInstructions
	tabAttributions
)

// tabNames name the tabs in the preference Settings reopens on (by name:
// a tab added later doesn't move it). The preference used to be the tab's
// place, before Timers and Blocking were apart: oldTabs reads it.
var (
	tabNames = []string{"timers", "blocking", "general", "appearance", "tracking", "devices", "instructions", "attributions"}
	oldTabs  = []int{tabAppearance, tabTimers, tabTracking, tabAttributions}
)

// formTabs are the tabs that wait for Save, with their names.
var (
	formTabs   = []int{tabTimers, tabBlocking}
	formTitles = map[int]string{tabTimers: "Timers", tabBlocking: "Blocking"}
)

// isFormTab reports whether tab i waits for Save.
func isFormTab(i int) bool { return formTitles[i] != "" }

// blockingSettings are the settings on Blocking (focus blocking, the
// protection, what keeps No-Game running); the form's others are on
// Timers.
var blockingSettings = map[string]bool{
	"focus_block_list_id": true, "focus_action": true, "block_during_breaks": true, "block_between_sessions": true,
	"password": true, "require_password": true, "allow_overrides": true, "max_override_min": true,
	"daily_override_budget": true, "protection_level": true, "wait_sec": true, "challenge_len": true,
	"challenge_max_len": true, "require_reason": true, "reason_min_words": true, "protect_lead_min": true,
	"cool_off_min": true, "strict_cool_off_min": true, "limits_next_day": true, "clock_guard": true,
	"autostart": true, "watchdog": true, "poll_seconds": true,
}

// formTabOf is the tab the setting key is saved from.
func formTabOf(key string) int {
	if blockingSettings[key] {
		return tabBlocking
	}
	return tabTimers
}

// fieldMark is a Timers or Blocking field: its setting (the JSON key) and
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
	p.fieldTab[field] = formTabOf(key)
	return look
}

// settingsJSON is st by its settings' keys, as saved.
func settingsJSON(st model.Settings) map[string]json.RawMessage {
	var out map[string]json.RawMessage
	b, _ := json.Marshal(st)
	json.Unmarshal(b, &out)
	return out
}

// showChanges colours each Timers and Blocking field that differs from the
// saved settings (a number as typed, even out of range; a password typed),
// and marks its tab while any does.
func (p *settingsPage) showChanges() {
	saved, form := settingsJSON(p.u.svc.Settings()), settingsJSON(p.collect())
	for _, m := range p.marks {
		var changed bool
		switch f := m.field.(type) {
		case *keyEntry:
			changed = strings.TrimSpace(f.Text) != string(saved[m.key])
			if f == p.flowEarn { // minutes, the setting seconds
				sec, ok := halfMinSec(f.Text)
				changed = !ok || strconv.Itoa(sec) != string(saved[m.key])
			}
			if raw := saved[m.key]; len(raw) > 0 && raw[0] == '"' { // text: as the form would save it
				changed = string(form[m.key]) != string(raw)
			}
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
		for _, t := range formTabs {
			title := formTitles[t]
			if p.dirty[t] {
				title += " •"
			}
			if it := p.tabs.Items[t]; it.Text != title {
				it.Text = title
				p.tabs.Refresh()
			}
		}
	}
}

// saveField saves one change of the tabs that save as they change, on
// the settings as they are now (so a change waiting for Save on Timers or
// Blocking stays where it is). A change to what is saved already is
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
	btns       []*kbButton
	body       *fyne.Container // the chosen tab's content
	sel        int
}

func newPageTabs(items ...*container.TabItem) *pageTabs {
	t := &pageTabs{Items: items, body: container.NewStack()}
	var bar fyne.CanvasObject
	t.btns, bar = tabBar(len(items), func(i int) (string, fyne.Resource) { return items[i].Text, items[i].Icon }, t.SelectIndex)
	t.obj = container.NewBorder(bar, nil, nil, nil, t.body)
	t.show()
	return t
}

// tabBar is the app's one look of tabs: a row of buttons on a frosted
// panel, the chosen one filled with the accent (see markTab). Settings,
// the Tasks page and the block list editor use it. tab names and icons
// tab i; tap is told the one tapped.
func tabBar(n int, tab func(i int) (string, fyne.Resource), tap func(i int)) ([]*kbButton, fyne.CanvasObject) {
	row := flowRow(theme.Padding())
	var btns []*kbButton
	for i := 0; i < n; i++ {
		i := i
		name, icon := tab(i)
		b := newButtonWithIcon(name, icon, func() { tap(i) })
		btns = append(btns, b)
		row.Add(b)
	}
	// In a window too narrow for every tab (Settings has eight), the tabs
	// go on onto a second row: nothing scrolls sideways.
	return btns, container.New(layout.NewCustomPaddedLayout(0, theme.Padding(), 0, 0), glassPad(row, 4, 4, 6, 6))
}

// flowRow is a row that goes on onto the next line where it runs out of
// width, rather than scrolling sideways or widening the window; when its
// number of lines changes, the window is laid out again for its height.
func flowRow(gap float32, objs ...fyne.CanvasObject) *fyne.Container {
	l := &wrapLayout{gap: gap}
	row := container.New(l, objs...)
	l.changed = func() { relayoutWindow(row) }
	return row
}

// relayoutWindow lays out again the window o is in (soon: the app's
// running loop queues fyne.Do, so not during the layout under way): an
// object's height changed with its width.
func relayoutWindow(o fyne.CanvasObject) {
	fyne.Do(func() {
		c := fyne.CurrentApp().Driver().CanvasForObject(o)
		if c == nil {
			return
		}
		if c.Content() != nil {
			c.Content().Refresh()
		}
		for _, ov := range c.Overlays().List() { // Block and Settings are over the window
			ov.Refresh()
		}
	})
}

// markTab fills the chosen tab's button.
func markTab(btns []*kbButton, sel int) {
	for i, b := range btns {
		imp := widget.LowImportance
		if i == sel {
			imp = widget.HighImportance
		}
		if b.Importance != imp {
			b.Importance = imp
			b.Refresh()
		}
	}
}

// viewTabs chooses one of a few views of a page with the app's tabs, as a
// widget.RadioGroup does: Selected, SetSelected and OnChanged.
type viewTabs struct {
	obj       fyne.CanvasObject
	Options   []string
	Selected  string
	OnChanged func(string)
	btns      []*kbButton
}

func newViewTabs(options []string, icons []fyne.Resource) *viewTabs {
	v := &viewTabs{Options: options}
	v.btns, v.obj = tabBar(len(options), func(i int) (string, fyne.Resource) { return options[i], icons[i] },
		func(i int) { v.SetSelected(options[i]) })
	markTab(v.btns, -1)
	return v
}

// SetSelected shows view s, telling OnChanged if it is another.
func (v *viewTabs) SetSelected(s string) {
	if s == v.Selected {
		return
	}
	v.Selected = s
	markTab(v.btns, slices.Index(v.Options, s))
	if v.OnChanged != nil {
		v.OnChanged(s)
	}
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
	markTab(t.btns, t.sel)
	t.body.Objects = []fyne.CanvasObject{t.Items[t.sel].Content}
	t.body.Refresh()
}
