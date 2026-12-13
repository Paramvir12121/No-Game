package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/sound"
	"nogame/internal/update"
)

// The Settings page's timers never fire in tests: one left from a test
// would run in a later one. Tests that need them replace them.
func init() { settingsLater = func(time.Duration, func()) {} }

func settingsUI(t *testing.T) (*UI, *settingsPage) {
	t.Helper()
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	u.settings.saved.after = func(time.Duration, func()) {} // "Saved" stays to be seen
	return u, u.settings
}

// Settings is in eight tabs, the most used first: Save and Revert are on Timers and Blocking
// only, and the tab last used is opened again, remembered by name (one
// remembered by its place before Timers and Blocking were apart opens as
// it was).
func TestSettingsTabs(t *testing.T) {
	u, p := settingsUI(t)
	var titles []string
	for _, it := range p.tabs.Items {
		titles = append(titles, it.Text)
	}
	if strings.Join(titles, ", ") != "Timers, Blocking, General, Appearance, Tracking & data, Devices, Instructions, Attributions" {
		t.Fatalf("tabs %v", titles)
	}
	for tab, want := range map[int]bool{tabGeneral: false, tabAppearance: false, tabTimers: true, tabBlocking: true, tabTracking: false, tabDevices: false, tabInstructions: false, tabAttributions: false} {
		p.tabs.SelectIndex(tab)
		if p.saveBtn.obj.Visible() != want || p.revert.Visible() != want {
			t.Errorf("tab %d: Save shown %v, want %v", tab, p.saveBtn.obj.Visible(), want)
		}
	}
	p.tabs.SelectIndex(tabTimers)
	p.tabs.SelectIndex(tabTracking)
	var saved string
	u.svc.LoadPref("settings.tabName", &saved)
	if saved != "tracking" || p.lastTab() != tabTracking {
		t.Fatalf("the tab used is remembered: %q", saved)
	}

	u, p = settingsUI(t)
	for old, want := range map[int]int{0: tabAppearance, 1: tabTimers, 2: tabTracking, 3: tabAttributions, 7: tabAppearance} {
		u.svc.SavePref("settings.tab", old)
		if got := p.lastTab(); got != want {
			t.Errorf("remembered as place %d: tab %d, want %d", old, got, want)
		}
	}
}

// General's sub-task option saves as it changes, and shows the setting.
func TestSettingsGeneralSubtasks(t *testing.T) {
	u, p := settingsUI(t)
	p.tabs.SelectIndex(tabGeneral)
	if !p.subtasksDone.Checked || !u.svc.Settings().SubtasksCompleteTask {
		t.Fatal("on by default")
	}
	p.subtasksDone.SetChecked(false)
	if u.svc.Settings().SubtasksCompleteTask {
		t.Fatal("not saved off")
	}
	p.subtasksDone.SetChecked(true)
	if !u.svc.Settings().SubtasksCompleteTask {
		t.Fatal("not saved on")
	}
	// The volume is on General, not Appearance.
	in := func(tab int) bool {
		for _, f := range findAll[*widget.Form](p.scrolls[tab].Content) {
			if fyne.CanvasObject(f) == p.volume.obj {
				return true
			}
		}
		return false
	}
	if !in(tabGeneral) || in(tabAppearance) {
		t.Fatalf("volume on General %v, on Appearance %v", in(tabGeneral), in(tabAppearance))
	}
}

// A field of Timers or Blocking that differs from what is saved shows in
// the accent colour, and its tab says it has changes, until they are
// saved or reverted; Revert takes back the tab shown's only.
func TestSettingsChangedFieldsInTheAccent(t *testing.T) {
	_, p := settingsUI(t)
	p.tabs.SelectIndex(tabTimers)
	if len(p.changed()) != 0 || p.tabs.Items[tabTimers].Text != "Timers" || p.tabs.Items[tabBlocking].Text != "Blocking" {
		t.Fatalf("nothing changed yet: %v", p.changed())
	}
	p.focus.SetText("50")
	p.breaks.SetChecked(!p.breaks.Checked)
	p.password.SetText("secret")
	p.goal.SetText("9999") // out of range: still a change
	got := strings.Join(p.changed(), ",")
	if got != "focus_min,block_during_breaks,daily_goal_min,password" {
		t.Fatalf("changed %s", got)
	}
	if p.tabs.Items[tabTimers].Text != "Timers •" || p.tabs.Items[tabBlocking].Text != "Blocking •" || !p.saveBtn.dirty {
		t.Fatalf("tabs %q, %q", p.tabs.Items[tabTimers].Text, p.tabs.Items[tabBlocking].Text)
	}
	for _, m := range p.marks {
		if m.key == "focus_min" && m.look.Theme.Color("foreground", 0) != accent() {
			t.Fatal("a changed field is drawn in the accent colour")
		}
	}
	// Back to the saved value: not a change.
	p.focus.SetText("25")
	if strings.Contains(strings.Join(p.changed(), ","), "focus_min") {
		t.Fatal("focus is as saved again")
	}
	test.Tap(p.revert)
	if got := strings.Join(p.changed(), ","); got != "block_during_breaks,password" || p.tabs.Items[tabTimers].Text != "Timers" || p.saveBtn.dirty {
		t.Fatalf("Timers reverted: %s", got)
	}
	p.tabs.SelectIndex(tabBlocking)
	if !p.saveBtn.dirty {
		t.Fatal("Blocking's Save shows its changes")
	}
	test.Tap(p.revert)
	if len(p.changed()) != 0 || p.tabs.Items[tabBlocking].Text != "Blocking" || p.saveBtn.dirty || p.unsaved() {
		t.Fatalf("Blocking reverted: %v", p.changed())
	}
}

// Each tab's Save saves its own changes only: a timer change doesn't ask
// for the unlock a looser Blocking change needs. Leaving with changes on
// both asks once, naming both, and Save saves both.
func TestTimersAndBlockingSaveApart(t *testing.T) {
	u, p := settingsUI(t)
	st := u.svc.Settings()
	st.ChallengeLen = 10 // loosening asks for an unlock
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	p.tabs.SelectIndex(tabTimers)
	p.focus.SetText("40")
	p.tabs.SelectIndex(tabBlocking)
	p.poll.SetText("5") // checking apps less often: an unlock
	p.tabs.SelectIndex(tabTimers)
	test.Tap(p.saveBtn.kbButton)
	if dialogShown(u) != nil {
		t.Fatal("saving Timers asked for something")
	}
	if got := u.svc.Settings(); got.FocusMin != 40 || got.PollSeconds == 5 {
		t.Fatalf("Timers saved alone: focus %d, poll %d", got.FocusMin, got.PollSeconds)
	}
	if p.dirty[tabTimers] || !p.dirty[tabBlocking] || p.poll.Text != "5" {
		t.Fatal("Blocking's change stays, unsaved")
	}
	p.tabs.SelectIndex(tabTimers)
	p.goal.SetText("150")
	u.closeSheet()
	if u.current != pageSettings || !strings.Contains(labelsText(dialogShown(u)), "Your changes to Timers and Blocking aren't saved yet.") {
		t.Fatalf("leaving: %q", labelsText(dialogShown(u)))
	}
	test.Tap(dialogButton(t, u, "Save"))
	answerUnlock(t, u, "")
	if got := u.svc.Settings(); got.DailyGoalMin != 150 || got.PollSeconds != 5 || u.current == pageSettings {
		t.Fatalf("both saved: goal %d, poll %d, still open %v", got.DailyGoalMin, got.PollSeconds, u.current == pageSettings)
	}
}

// Tracking saves as it changes, on the settings as they are: Timers' and
// Blocking's unsaved changes stay as they are, unsaved. "Idle after"
// saves a number in range and says what range otherwise.
func TestTrackingSavesAsItChanges(t *testing.T) {
	u, p := settingsUI(t)
	p.tabs.SelectIndex(tabTimers)
	p.focus.SetText("50") // not saved
	p.tabs.SelectIndex(tabTracking)

	was := u.svc.Settings().TrackActivity
	p.track.SetChecked(!was)
	st := u.svc.Settings()
	if st.TrackActivity == was || st.FocusMin == 50 {
		t.Fatalf("tracking saved (%v), focus not (%d)", st.TrackActivity, st.FocusMin)
	}
	if p.focus.Text != "50" || !p.unsaved() {
		t.Fatal("the unsaved focus change stays")
	}
	if !p.saved.obj.Visible() {
		t.Fatal("Saved shows on the tab")
	}

	p.idle.SetText("")
	test.Type(p.idle, "50")
	if u.svc.Settings().IdleMin != 50 {
		t.Fatalf("idle %d", u.svc.Settings().IdleMin)
	}
	p.idle.SetText("99")
	if u.svc.Settings().IdleMin != 50 || !p.idleErr.Visible() {
		t.Fatal("out of range: not saved, and it says so")
	}
	p.idle.SetText("7")
	if u.svc.Settings().IdleMin != 7 || p.idleErr.Visible() {
		t.Fatal("back in range: saved")
	}

	p.checkU.SetChecked(!p.checkU.Checked)
	if u.svc.Settings().CheckUpdates != p.checkU.Checked {
		t.Fatal("the update check saves at once")
	}
	for _, b := range deepFind[*widget.Button](p.root) {
		if b.Text == "Back up…" {
			return // the Data card is on this tab
		}
	}
	t.Fatal("the Data card belongs to Tracking & data")
}

// Appearance changes say "Saved" too, and never wait for Save.
func TestAppearanceSaysSaved(t *testing.T) {
	u, p := settingsUI(t)
	p.tabs.SelectIndex(tabAppearance)
	p.clock12.SetChecked(!p.clock12.Checked)
	if !p.saved.obj.Visible() || p.saveBtn.dirty || u.svc.Settings().Clock12h != p.clock12.Checked {
		t.Fatal("saved at once, and says so")
	}
}

// Every ambient sound is credited under Settings > Attributions; the ocean
// waves, CC BY, with its author, license and source.
func TestAttributions(t *testing.T) {
	for _, s := range sound.Catalog {
		if soundCredits[s.ID] == "" {
			t.Errorf("no credit for the sound %q", s.ID)
		}
	}
	w := soundCredits["waves"]
	for _, must := range []string{"Luftrum", "https://creativecommons.org/licenses/by/3.0/", "Wikimedia Commons",
		"https://commons.wikimedia.org/wiki/File:Oceanwavescrushing.ogg"} {
		if !strings.Contains(w, must) {
			t.Errorf("the waves' credit lacks %q", must)
		}
	}
	_, p := settingsUI(t)
	p.tabs.SelectIndex(tabAttributions)
	var text []string
	for _, r := range deepFind[*widget.RichText](p.root) {
		text = append(text, r.String())
	}
	all := strings.Join(text, "\n")
	for _, b := range app.BuiltinBackgrounds {
		if imageCredits[b.File] == "" {
			t.Errorf("no credit for the photo %q", b.File)
		}
	}
	for _, must := range []string{"Ocean waves", "Luftrum", "CC BY 3.0", "IBM Plex Sans", "IBM Plex Mono", "Fyne", "regional_weather",
		"Dusk sky", "freezydreamin", "Unsplash", "Autumn lake", "Pixabay"} {
		if !strings.Contains(all, must) {
			t.Errorf("the tab doesn't show %q", must)
		}
	}
}

// The current task's two settings are on Timers, on by
// default: changed, they show in the accent colour and wait for Save.
func TestCurrentTaskSettings(t *testing.T) {
	u, p := settingsUI(t)
	p.tabs.SelectIndex(tabTimers)
	if !p.topTask.Checked || !p.nextTask.Checked {
		t.Fatal("both on by default")
	}
	p.topTask.SetChecked(false)
	p.nextTask.SetChecked(false)
	if got := strings.Join(p.changed(), ","); got != "focus_takes_top_task,next_task_on_done" {
		t.Fatalf("changed %s", got)
	}
	if st := u.svc.Settings(); !st.FocusTakesTopTask || !st.NextTaskOnDone {
		t.Fatal("not saved before Save")
	}
	p.save()
	if st := u.svc.Settings(); st.FocusTakesTopTask || st.NextTaskOnDone || len(p.changed()) != 0 {
		t.Fatalf("saved: %v %v, changed %v", st.FocusTakesTopTask, st.NextTaskOnDone, p.changed())
	}
}

// Settings → Timers → Notifications: the name and tone, with an example
// that follows them as they are typed and chosen, saved with the tab.
func TestNotificationSettings(t *testing.T) {
	u := newTestUI(t)
	p := u.settings
	p.reload()
	if p.userName.Text != "" || p.tone.Selected != "Calm" || !strings.Contains(p.toneExample.Text, "Well done ·") {
		t.Fatalf("at first: %q %q %q", p.userName.Text, p.tone.Selected, p.toneExample.Text)
	}
	p.userName.SetText("Sam ")
	p.tone.SetSelected("Encouraging")
	if !strings.Contains(p.toneExample.Text, "Sam") || !strings.Contains(p.toneExample.Text, "Essay draft") {
		t.Fatalf("example %q", p.toneExample.Text)
	}
	if ch := strings.Join(p.changed(), ","); ch != "user_name,notify_tone" || !p.unsaved() {
		t.Fatalf("changed %q", ch)
	}
	p.save()
	if st := u.svc.Settings(); st.UserName != "Sam" || st.NotifyTone != model.ToneEncouraging {
		t.Fatalf("saved %q %q", st.UserName, st.NotifyTone)
	}
	p.reload()
	if len(p.changed()) != 0 || p.unsaved() {
		t.Fatalf("after saving: %v", p.changed())
	}
}

// A Microsoft Store build has no Check for updates button or startup
// check: the Store updates it. A download has both.
func TestStoreBuildLeavesUpdatesToTheStore(t *testing.T) {
	defer func(c string) { update.Channel = c }(update.Channel)
	for _, store := range []bool{false, true} {
		update.Channel = map[bool]string{true: "store"}[store]
		_, p := settingsUI(t)
		var found bool
		for _, b := range deepFind[*kbButton](p.tabs.Items[tabTracking].Content) {
			found = found || b.Text == "Check for updates"
		}
		if found == store {
			t.Fatalf("store build %v: Check for updates shown %v", store, found)
		}
	}
}
