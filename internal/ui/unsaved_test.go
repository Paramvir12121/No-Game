package ui

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// dialogTitle is the title of the dialog on top, or "".
func dialogTitle(u *UI) string {
	top := u.w.Canvas().Overlays().Top()
	if top == nil {
		return ""
	}
	for _, x := range deepFind[*canvas.Text](top) {
		if x.TextSize == dialogTitleSize {
			return x.Text
		}
	}
	return ""
}

func hasRule(p *listsPage, value string) bool {
	for _, r := range p.rules {
		if r.Value == value {
			return true
		}
	}
	return false
}

// Leaving Block lists with changes not saved asks first; Cancel stays,
// Discard drops them, Save keeps them.
func TestBlockListAsksBeforeLeaving(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageLists)
	p := u.lists
	if err := p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: "news.example"}); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageDash)
	if dialogTitle(u) != "Unsaved changes" || u.current != pageLists {
		t.Fatalf("leaving asks first: dialog %q, page %d", dialogTitle(u), u.current)
	}
	test.Tap(dialogButton(t, u, "Cancel"))
	if u.current != pageLists || !hasRule(p, "news.example") || !p.saveBtn.dirty {
		t.Fatal("Cancel stays on the list, with the change")
	}

	// Reopening the window, the page or a change to the lists elsewhere
	// keeps the change.
	u.Show()
	u.showPage(pageLists)
	if _, err := u.svc.SaveBlockList(model.BlockList{Name: "Other", Color: "#2a78d6"}, ""); err != nil {
		t.Fatal(err)
	}
	u.lists.refresh() // what the lists' change event does
	if !hasRule(p, "news.example") || !p.saveBtn.dirty || dialogShown(u) != nil {
		t.Fatal("refreshing keeps the change, without asking")
	}

	// Picking another list asks too.
	other := -1
	for i, l := range p.lists {
		if l.Name == "Other" {
			other = i
		}
	}
	p.sideList.Select(other)
	if dialogTitle(u) != "Unsaved changes" || p.lists[other].ID == p.selected {
		t.Fatal("switching lists asks first")
	}
	test.Tap(dialogButton(t, u, "Discard"))
	if p.lists[other].ID != p.selected || p.name.Text != "Other" || p.saveBtn.dirty {
		t.Fatalf("Discard opens the other list: %q", p.name.Text)
	}
	for _, l := range u.svc.BlockLists() {
		for _, r := range l.Rules {
			if r.Value == "news.example" {
				t.Fatal("discarded, not saved")
			}
		}
	}

	// Save saves, then goes.
	if err := p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: "news.example"}); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageStats)
	test.Tap(dialogButton(t, u, "Save"))
	if u.current != pageStats {
		t.Fatal("saved, then on Stats")
	}
	if l, _ := u.svc.BlockList(p.selected); len(l.Rules) != 1 || l.Rules[0].Value != "news.example" {
		t.Fatalf("saved list %+v", l)
	}
}

// Undoing a change to a list puts its Save button back to normal.
func TestBlockListUndoneChangeIsNotUnsaved(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showPage(pageLists)
	p := u.lists
	n := len(p.rules)
	if err := p.addRule(model.BlockRule{Kind: model.RuleExeName, Value: "zzz.exe"}); err != nil {
		t.Fatal(err)
	}
	rms := deepFind[*removeX](p.progBox)
	test.Tap(rms[len(rms)-1])
	if len(p.rules) != n || p.saveBtn.dirty {
		t.Fatalf("the rule added and removed: dirty=%v", p.saveBtn.dirty)
	}
	p.name.SetText(p.name.Text + "x")
	p.name.SetText(strings.TrimSuffix(p.name.Text, "x"))
	if p.saveBtn.dirty {
		t.Fatal("a letter typed and deleted: nothing to save")
	}
	old := p.color.Selected
	p.color.pick("#000000")
	p.color.pick(old)
	if p.saveBtn.dirty {
		t.Fatal("the colour picked back: nothing to save")
	}
}

// Settings changes survive reopening the window and deleting history, and
// leaving the page asks what to do with them.
func TestSettingsKeepUnsavedChanges(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	p := u.settings
	p.focus.SetText("50")
	test.Type(p.neverEntry, "mybank.com")
	p.neverEntry.OnSubmitted(p.neverEntry.Text)

	u.Show() // the tray's Open, a second launch, "Check a browser window…"
	p.tabs.SelectIndex(tabTracking)
	for _, b := range deepFind[*widget.Button](p.root) {
		if b.Text == "Delete all app history" {
			test.Tap(b)
		}
	}
	test.Tap(dialogButton(t, u, "Yes"))
	if p.focus.Text != "50" || len(p.never) != 1 || !p.unsaved() {
		t.Fatalf("changes lost: focus %q, never %v", p.focus.Text, p.never)
	}

	u.showPage(pageTasks)
	if dialogTitle(u) != "Unsaved changes" || u.current != pageSettings {
		t.Fatal("leaving asks first")
	}
	test.Tap(dialogButton(t, u, "Save"))
	if u.current != pageTasks || u.svc.Settings().FocusMin != 50 || p.unsaved() {
		t.Fatalf("saved, then on Tasks: page %d, focus %d", u.current, u.svc.Settings().FocusMin)
	}
	u.showPage(pageSettings)
	p.goal.SetText("200")
	u.showPage(pageDash)
	test.Tap(dialogButton(t, u, "Discard"))
	if u.current != pageDash || p.goal.Text == "200" || u.svc.Settings().DailyGoalMin == 200 {
		t.Fatalf("discarded, then Home: page %d, goal %q", u.current, p.goal.Text)
	}
}

// A value out of range is a change (Save turns orange) and isn't saved:
// the line under the field says its range, as it is typed and on Save
// (no dialog).
func TestSettingsOutOfRange(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	p := u.settings
	p.tabs.SelectIndex(tabAppearance)
	p.focus.SetText("300") // a typo for 30
	if !p.unsaved() {
		t.Fatal("Focus 300 is a change")
	}
	under := p.fieldErr[p.focus]
	if !under.Visible() || !strings.Contains(under.Text, "“Focus” must be a whole number from 1 to 240") {
		t.Fatalf("said as typed: %q", under.Text)
	}
	p.save()
	if u.svc.Settings().FocusMin != 25 || dialogShown(u) != nil || p.tabs.SelectedIndex() != tabTimers ||
		u.w.Canvas().Focused() != p.focus {
		t.Fatalf("saved %d, a dialog %v, tab %d", u.svc.Settings().FocusMin, dialogShown(u) != nil, p.tabs.SelectedIndex())
	}
	p.focus.SetText("30")
	if under.Visible() {
		t.Fatal("put right: nothing said")
	}
	p.focus.SetText("")
	if !p.unsaved() {
		t.Fatal("an emptied field is a change")
	}

	// The form's ranges are the ones the settings keep when loaded.
	p.reload()
	for _, f := range p.numberFields() {
		for v, ok := range map[int]bool{f.lo: true, f.hi: true, f.lo - 1: false, f.hi + 1: false} {
			old := f.e.Text
			f.e.SetText(strconv.Itoa(v))
			st := p.collect()
			kept := st
			kept.NeverSites = append([]string(nil), st.NeverSites...)
			kept.Sanitize()
			if (p.validate() == nil) != ok || reflect.DeepEqual(kept, st) != ok {
				t.Errorf("%s = %d: form accepts %v, Sanitize keeps %v", f.name, v, p.validate() == nil, reflect.DeepEqual(kept, st))
			}
			f.e.SetText(old)
		}
	}
}
