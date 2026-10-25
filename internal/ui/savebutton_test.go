package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

func TestSettingsSaveButtonShowsUnsavedChanges(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	p := u.settings
	p.tabs.SelectIndex(tabTimers)
	b := p.saveBtn
	if b.dirty || b.Importance != widget.HighImportance {
		t.Fatal("nothing to save after opening the page")
	}
	// A change turns it orange…
	p.focus.SetText("50")
	if !b.dirty || b.Importance != widget.WarningImportance {
		t.Fatal("an unsaved change turns the button orange")
	}
	// …undoing it puts it back…
	p.focus.SetText("25")
	if b.dirty {
		t.Fatal("back to the saved value: nothing to save")
	}
	// …checks count too…
	p.autoFocus.SetChecked(!p.autoFocus.Checked)
	if !b.dirty {
		t.Fatal("a ticked box is a change")
	}
	// …but not tracking, which saves as it changes.
	test.Type(p.neverEntry, "bank.com")
	p.neverEntry.OnSubmitted(p.neverEntry.Text)
	if got := u.svc.Settings().NeverSites; len(got) != 1 || got[0] != "bank.com" {
		t.Fatalf("a site never to record is saved at once: %v", got)
	}
	// …and saving clears it.
	u.toast.after = func(time.Duration, func()) {}
	p.save()
	if b.dirty || b.Importance != widget.HighImportance {
		t.Fatal("saved: the button is back to normal")
	}
	// Appearance saves by itself, so it never needs the button.
	p.clock12.SetChecked(!p.clock12.Checked)
	if b.dirty {
		t.Fatal("appearance changes are saved at once")
	}
	// Revert drops the changes.
	p.goal.SetText("200")
	for _, btn := range deepFind[*widget.Button](p.root) {
		if btn.Text == "Revert" {
			test.Tap(btn)
		}
	}
	if b.dirty || p.goal.Text == "200" {
		t.Fatal("reverted: nothing to save")
	}
}

func TestBlockListSaveButtonShowsUnsavedChanges(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageLists)
	p := u.lists
	if p.saveBtn.dirty {
		t.Fatal("a list just opened has nothing to save")
	}
	if err := p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: "news.example"}); err != nil {
		t.Fatal(err)
	}
	if !p.saveBtn.dirty || p.saveBtn.Importance != widget.WarningImportance {
		t.Fatal("an added website is an unsaved change")
	}
	p.save()
	if p.saveBtn.dirty || p.saveBtn.Importance != widget.HighImportance {
		t.Fatal("saved: back to normal")
	}
	p.name.SetText("Renamed")
	if !p.saveBtn.dirty {
		t.Fatal("a new name is a change")
	}
	p.refresh() // opening the list again keeps the edit
	if !p.saveBtn.dirty || p.name.Text != "Renamed" {
		t.Fatal("refreshed: the new name is still there to save")
	}
	p.name.SetText("Games")
	if p.saveBtn.dirty {
		t.Fatal("the name typed back: nothing to save")
	}
}

func TestSavingSettingsShowsNoMessage(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	u.settings.goal.SetText("90")
	u.settings.save()
	if top := u.w.Canvas().Overlays().Top(); top != nil {
		t.Fatal("no dialog after saving")
	}
	if u.svc.Settings().DailyGoalMin != 90 || u.settings.saveBtn.dirty {
		t.Fatal("saved")
	}
}
