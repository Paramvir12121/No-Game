package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/importer"
	"nogame/internal/model"
	"nogame/internal/policy"
)

var ruleKindLabels = map[model.RuleKind]string{
	model.RuleExeName: "Program name",
	model.RuleExePath: "Full path",
	model.RuleGlob:    "Pattern",
	model.RuleWebsite: "Website",
}

type listsPage struct {
	u    *UI
	root fyne.CanvasObject

	lists    []model.BlockList
	warned   map[int64]bool // lists with a rule that can't block anything
	selected int64
	sideList *widget.List

	editor   *fyne.Container
	name     *widget.Entry
	color    *colorPicker
	rules    []model.BlockRule
	progBox  *fyne.Container // program rules
	siteBox  *fyne.Container // website rules
	tabs     *container.AppTabs
	quick    map[string]*fitButton // one-click website buttons
	appBtns  []appButton           // one-click program buttons
	mostBtns []appButton           // the same for the most-used apps
	mostBox  *fyne.Container       // the most-used apps' buttons
	siteMost *fyne.Container       // the most-visited websites' buttons
	mostSite map[string]*fitButton // the same, by site
	usedBy   *widget.Label
	dirty    bool
	loading  bool        // loadEditor is filling the editor in
	saveBtn  *saveButton // orange while the list has unsaved changes
}

func newListsPage(u *UI) *listsPage {
	p := &listsPage{u: u}
	p.sideList = widget.NewList(func() int { return len(p.lists) },
		func() fyne.CanvasObject {
			sw := canvas.NewRectangle(mutedInk)
			sw.CornerRadius = 3
			sw.SetMinSize(fyne.NewSize(12, 12))
			return container.NewBorder(nil, nil, container.NewCenter(sw), widget.NewIcon(theme.WarningIcon()), widget.NewLabel(""))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			c := o.(*fyne.Container)
			l := p.lists[i]
			c.Objects[0].(*widget.Label).SetText(fmt.Sprintf("%s (%d)", l.Name, len(l.Rules)))
			sw := c.Objects[1].(*fyne.Container).Objects[0].(*canvas.Rectangle)
			sw.FillColor = parseHex(l.Color)
			sw.Refresh()
			// Marks a list with a rule that can't block anything.
			c.Objects[2].(*widget.Icon).Hidden = !p.warned[l.ID]
			c.Objects[2].Refresh()
		})
	p.sideList.OnSelected = func(i widget.ListItemID) {
		if i >= len(p.lists) || p.lists[i].ID == p.selected {
			return
		}
		// Another list: the changes to this one are saved or dropped first.
		l := p.lists[i]
		if !p.canLeave(func() { p.selected = l.ID; p.refresh() }) {
			p.selectShown() // Cancel (or while asking): the list being edited stays selected
			return
		}
		p.selected = l.ID
		p.loadEditor(l)
	}

	newBtn := widget.NewButtonWithIcon("New list", theme.ContentAddIcon(), func() {
		if !p.canLeave(p.newList) {
			return
		}
		p.newList()
	})
	presetBtn := widget.NewButtonWithIcon("Add preset…", theme.ContentCopyIcon(), func() {
		if p.canLeave(p.presetDialog) {
			p.presetDialog()
		}
	})

	p.name = widget.NewEntry()
	p.name.OnChanged = func(string) { p.checkDirty() }
	p.color = newColorPicker(func(string) { p.checkDirty() })
	p.progBox = container.NewVBox()
	p.siteBox = container.NewVBox()
	p.usedBy = widget.NewLabel("")
	p.usedBy.Importance = widget.LowImportance
	p.usedBy.Wrapping = fyne.TextWrapWord

	// Programs tab.
	value := widget.NewEntry()
	value.SetPlaceHolder("steam.exe")
	var site *widget.Entry // the Websites tab's field, made below
	var kind *widget.Select
	kind = widget.NewSelect([]string{ruleKindLabels[model.RuleExeName], ruleKindLabels[model.RuleExePath], ruleKindLabels[model.RuleGlob], ruleKindLabels[model.RuleWebsite]}, func(sel string) {
		if sel == ruleKindLabels[model.RuleWebsite] {
			// Websites have their own tab (with quick-add buttons): go there.
			kind.Selected = ruleKindLabels[model.RuleExeName]
			kind.Refresh()
			p.tabs.SelectIndex(1)
			u.w.Canvas().Focus(site)
			return
		}
		value.SetPlaceHolder(map[string]string{
			ruleKindLabels[model.RuleExeName]: "steam.exe",
			ruleKindLabels[model.RuleExePath]: `C:\Games\Game.exe`,
			ruleKindLabels[model.RuleGlob]:    "*launcher*.exe",
		}[sel])
	})
	kind.SetSelected(ruleKindLabels[model.RuleExeName])
	addRule := func() {
		k := model.RuleExeName
		for rk, l := range ruleKindLabels {
			if l == kind.Selected {
				k = rk
			}
		}
		if err := p.addRule(model.BlockRule{Kind: k, Value: value.Text}); err != nil {
			showErr(u.w, err)
			return
		}
		value.SetText("")
	}
	value.OnSubmitted = func(string) { addRule() }
	addBtn := widget.NewButtonWithIcon("Add", theme.ContentAddIcon(), addRule)
	pick := widget.NewButtonWithIcon("Pick a running app…", theme.SearchIcon(), p.pickRunning)
	browse := widget.NewButtonWithIcon("Browse for a program…", theme.FolderOpenIcon(), p.browse)
	help := widget.NewLabel("Program name matches the .exe file name exactly (not part of it). Full path matches one install exactly; one with * or ? is added as a pattern. Pattern uses * and ?, e.g. *launcher*.exe; a folder ending in \\* (C:\\Games\\*) covers its subfolders too. System programs (anything in the Windows folder) are never blocked.")
	help.Wrapping = fyne.TextWrapWord
	help.Importance = widget.LowImportance
	p.mostBox = container.NewVBox()
	programs := container.NewVBox(
		container.NewBorder(nil, nil, container.NewGridWrap(fyne.NewSize(150, 36), kind), addBtn, value),
		container.NewHBox(pick, browse),
		widget.NewLabel("Quick add:"),
		p.quickGroup("Game launchers", quickLaunchers),
		p.quickGroup("Distracting apps", quickApps),
		caption("Your most-used apps (last 30 days)"),
		p.mostBox,
		p.progBox,
		help,
	)

	// Websites tab.
	site = widget.NewEntry()
	site.SetPlaceHolder("youtube.com, or paste a link")
	addSite := func() {
		if err := p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: site.Text}); err != nil {
			showErr(u.w, err)
			return
		}
		site.SetText("")
	}
	site.OnSubmitted = func(string) { addSite() }
	addSiteBtn := widget.NewButtonWithIcon("Add website", theme.ContentAddIcon(), addSite)
	addSiteBtn.Importance = widget.HighImportance
	p.quick = map[string]*fitButton{}
	quickRow := container.NewGridWithColumns(4)
	for _, q := range quickSites {
		q := q
		b := newFitButton(q.name, func() { showErr(u.w, p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: q.domain})) })
		p.quick[q.domain] = b
		quickRow.Add(b)
	}
	siteHelp := widget.NewLabel("A website is blocked in every browser (Chrome, Edge, Firefox, Brave, Opera) while this list is blocking, " +
		"together with its subdomains: youtube.com also covers www.youtube.com and m.youtube.com. No browser extension is needed.")
	siteHelp.Wrapping = fyne.TextWrapWord
	siteHelp.Importance = widget.LowImportance
	p.siteMost = container.NewVBox()
	websites := container.NewVBox(
		container.NewBorder(nil, nil, nil, addSiteBtn, site),
		widget.NewLabel("Quick add:"),
		quickRow,
		caption("Your most-visited websites (last 30 days)"),
		p.siteMost,
		p.siteBox,
		siteHelp,
	)
	p.tabs = container.NewAppTabs(
		container.NewTabItemWithIcon("Programs", theme.ComputerIcon(), programs),
		container.NewTabItemWithIcon("Websites", iconGlobe, websites),
	)

	p.saveBtn = newSaveButton("Save", p.save)
	save := p.saveBtn.obj
	del := widget.NewButtonWithIcon("Delete list", theme.DeleteIcon(), func() {
		showConfirm("Delete list", "Schedules using this list will stop blocking. Delete it?", func(ok bool) {
			if ok {
				id := p.selected
				name := "Delete the list"
				if l, ok := u.svc.BlockList(id); ok {
					name = "Delete the list " + l.Name
				}
				withUnlock(u.w, u.svc, name, func(pw string) error { return u.svc.DeleteBlockList(id, pw) })
			}
		}, u.w)
	})
	del.Importance = widget.DangerImportance

	form := widget.NewForm(widget.NewFormItem("Name", p.name), widget.NewFormItem("Color", p.color.obj))
	// Save sits at the top so it is in view whichever tab is open.
	p.editor = container.NewVBox(
		container.NewBorder(nil, nil, nil, container.NewVBox(save, del), form),
		p.usedBy,
		p.tabs,
	)

	side := container.NewBorder(nil, container.NewVBox(newBtn, presetBtn), nil, nil, p.sideList)
	split := container.NewHSplit(card("Lists", side), card("", container.NewVScroll(container.NewPadded(p.editor))))
	split.Offset = 0.28
	p.root = u.newPageFrame("Block lists", "Reusable groups of programs and websites. Schedules, focus sessions and “Focus now” each pick a list.", nil, split)
	return p
}

func (p *listsPage) content() fyne.CanvasObject { return p.root }

// refresh shows the lists and the selected one, unless it has changes not
// saved yet: coming back to the page, reopening the window or a change
// made elsewhere must not throw them away.
func (p *listsPage) refresh() {
	p.refreshMostUsed()
	p.lists = p.u.svc.BlockLists()
	p.warned = map[int64]bool{}
	for _, l := range p.lists {
		for _, r := range l.Rules {
			if policy.RuleWarning(r.Kind, r.Value) != "" {
				p.warned[l.ID] = true
				break
			}
		}
	}
	p.sideList.Refresh()
	idx := -1
	for i, l := range p.lists {
		if l.ID == p.selected {
			idx = i
		}
	}
	keep := p.dirty && idx >= 0
	if idx < 0 && len(p.lists) > 0 {
		idx = 0
	}
	if idx >= 0 {
		p.selected = p.lists[idx].ID
		p.selectShown()
		if keep {
			p.renderRules() // the quick-add buttons were made anew
			p.checkDirty()  // the list may have been saved elsewhere
		} else {
			p.loadEditor(p.lists[idx])
		}
		p.editor.Show()
	} else {
		p.setDirty(false)
		p.editor.Hide()
	}
}

// selectShown selects the list being edited in the side list.
func (p *listsPage) selectShown() {
	for i, l := range p.lists {
		if l.ID == p.selected {
			p.sideList.Select(i)
		}
	}
}

// newList adds a list and shows it.
func (p *listsPage) newList() {
	l, err := p.u.svc.SaveBlockList(model.BlockList{Name: "New list", Color: nextColor(len(p.lists))}, "")
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	p.selected = l.ID
	p.refresh()
}

// canLeave says whether the list being edited can be left now. With
// changes not saved it asks first, and calls then once they are saved or
// discarded.
func (p *listsPage) canLeave(then func()) bool {
	if !p.dirty {
		return true
	}
	name := strings.TrimSpace(p.name.Text)
	if l, ok := p.u.svc.BlockList(p.selected); ok && name == "" {
		name = l.Name
	}
	askUnsaved("Your changes to “"+name+"” aren't saved yet.", p.saveThen, func() {
		p.setDirty(false)
		p.refresh()
	}, then, p.u.w)
	return false
}

func (p *listsPage) loadEditor(l model.BlockList) {
	p.loading = true
	p.name.SetText(l.Name)
	p.color.SetSelected(l.Color)
	p.rules = append([]model.BlockRule(nil), l.Rules...)
	p.loading = false
	p.renderRules()
	var used []string
	for _, sc := range p.u.svc.Schedules() {
		if sc.BlockListID == l.ID {
			used = append(used, "schedule “"+sc.Title+"”")
		}
	}
	if p.u.svc.Settings().FocusBlockListID == l.ID {
		used = append(used, "Pomodoro focus sessions")
	}
	if len(used) == 0 {
		p.usedBy.SetText("Not used yet.")
	} else {
		p.usedBy.SetText("Used by " + strings.Join(used, ", ") + ".")
	}
	p.setDirty(false)
}

// checkDirty turns Save orange when the editor differs from the saved list
// (name, colour or rules, in any order), and back when the change is
// undone.
func (p *listsPage) checkDirty() {
	if p.loading {
		return
	}
	l, ok := p.u.svc.BlockList(p.selected)
	if !ok {
		p.setDirty(false)
		return
	}
	rules := func(rs []model.BlockRule) map[string]int {
		m := map[string]int{}
		for _, r := range rs {
			m[string(r.Kind)+"|"+strings.ToLower(strings.TrimSpace(r.Value))]++
		}
		return m
	}
	same := strings.TrimSpace(p.name.Text) == l.Name && strings.EqualFold(p.color.Selected, l.Color) &&
		reflect.DeepEqual(rules(p.rules), rules(l.Rules))
	p.setDirty(!same)
}

// setDirty records whether the list has unsaved changes and shows it on
// the Save button.
func (p *listsPage) setDirty(on bool) {
	p.dirty = on
	if p.saveBtn != nil {
		p.saveBtn.setDirty(on)
	}
}

// quickApp is a one-click addition on the Programs tab: a name and the
// program names it adds (several where an app has used more than one).
type quickApp struct {
	name string
	exes []string
}

var quickLaunchers = []quickApp{
	{"Steam", []string{"steam.exe"}},
	{"Epic Games", []string{"epicgameslauncher.exe"}},
	{"Battle.net", []string{"battle.net.exe", "battlenet.exe"}},
	{"EA app", []string{"eadesktop.exe", "origin.exe"}},
	{"Ubisoft Connect", []string{"upc.exe", "uplay.exe"}},
	{"GOG Galaxy", []string{"goggalaxy.exe"}},
	{"Riot / League", []string{"riotclientservices.exe", "leagueclient.exe"}},
	{"Xbox", []string{"xboxpcapp.exe", "xboxapp.exe"}},
	{"Roblox", []string{"robloxplayerbeta.exe"}},
	{"Minecraft", []string{"minecraftlauncher.exe", "minecraft.exe"}},
	{"itch.io", []string{"itch.exe"}},
	{"Amazon Games", []string{"amazon games ui.exe"}},
}

var quickApps = []quickApp{
	{"Discord", []string{"discord.exe"}},
	{"Spotify", []string{"spotify.exe"}},
	{"Telegram", []string{"telegram.exe"}},
	{"WhatsApp", []string{"whatsapp.exe", "whatsapp.root.exe"}},
	{"Messenger", []string{"messenger.exe"}},
	{"Signal", []string{"signal.exe"}},
	{"Netflix", []string{"netflix.exe"}},
	{"Prime Video", []string{"primevideo.exe"}},
}

// appButton is a quick-add program button and the names it adds.
type appButton struct {
	exes []string
	b    *fitButton
}

func caption(s string) fyne.CanvasObject {
	l := widget.NewLabel(s)
	l.Importance = widget.LowImportance
	l.Wrapping = fyne.TextWrapWord
	return l
}

// quickGroup is a captioned grid of quick-add program buttons.
func (p *listsPage) quickGroup(title string, apps []quickApp) fyne.CanvasObject {
	grid := container.NewGridWithColumns(4)
	for _, a := range apps {
		b := p.appButton(a.name, a.exes)
		p.appBtns = append(p.appBtns, b)
		grid.Add(b.b)
	}
	return container.NewVBox(caption(title), grid)
}

func (p *listsPage) appButton(name string, exes []string) appButton {
	b := newFitButton(name, func() {
		for _, x := range exes {
			if err := p.addRule(model.BlockRule{Kind: model.RuleExeName, Value: x}); err != nil {
				showErr(p.u.w, err)
				return
			}
		}
	})
	return appButton{exes: exes, b: b}
}

// refreshMostUsed shows the six apps used most lately that aren't already
// offered above.
func (p *listsPage) refreshMostUsed() {
	offered := map[string]bool{}
	for _, g := range [][]quickApp{quickLaunchers, quickApps} {
		for _, a := range g {
			for _, x := range a.exes {
				offered[x] = true
			}
		}
	}
	p.mostBtns = nil
	p.mostBox.RemoveAll()
	grid := container.NewGridWithColumns(3)

	apps, err := p.u.svc.MostUsedApps(30)
	if err != nil {
		showErr(p.u.w, err)
	}
	shown := 0
	for _, exe := range apps {
		if shown == 6 {
			break
		}
		if offered[strings.ToLower(exe)] {
			continue
		}
		b := p.appButton(exe, []string{exe})
		p.mostBtns = append(p.mostBtns, b)
		grid.Add(b.b)
		shown++
	}
	p.mostBox.Add(grid)
	if shown == 0 {
		p.mostBox.Add(caption("None yet: they appear once app tracking (Settings → App tracking) has recorded some use."))
	}

	// The six websites visited most lately that aren't offered above.
	p.mostSite = map[string]*fitButton{}
	p.siteMost.RemoveAll()
	sites, err := p.u.svc.MostVisitedSites(30)
	if err != nil {
		showErr(p.u.w, err)
	}
	inQuick := map[string]bool{}
	for _, q := range quickSites {
		inQuick[q.domain] = true
	}
	siteGrid := container.NewGridWithColumns(3)
	for _, s := range sites {
		if len(p.mostSite) == 6 {
			break
		}
		if inQuick[s] {
			continue
		}
		s := s
		b := newFitButton(s, func() { showErr(p.u.w, p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: s})) })
		p.mostSite[s] = b
		siteGrid.Add(b)
	}
	p.siteMost.Add(siteGrid)
	if len(p.mostSite) == 0 {
		p.siteMost.Add(caption("None yet: they appear once website tracking (Settings → Website tracking) has recorded some."))
	}
}

// quickSites are one-click additions on the Websites tab.
var quickSites = []struct{ name, domain string }{
	{"YouTube", "youtube.com"}, {"Reddit", "reddit.com"}, {"X / Twitter", "x.com"}, {"Instagram", "instagram.com"},
	{"TikTok", "tiktok.com"}, {"Facebook", "facebook.com"}, {"Twitch", "twitch.tv"}, {"Netflix", "netflix.com"},
}

func (p *listsPage) renderRules() {
	p.progBox.RemoveAll()
	p.siteBox.RemoveAll()
	nProg, nSite := 0, 0
	have := map[string]bool{}
	for i, r := range p.rules {
		i := i
		rm := widget.NewButtonWithIcon("", theme.ContentRemoveIcon(), func() {
			p.rules = append(p.rules[:i:i], p.rules[i+1:]...)
			p.checkDirty()
			p.renderRules()
		})
		rm.Importance = widget.LowImportance
		if r.Kind == model.RuleWebsite {
			nSite++
			have[r.Value] = true
			p.siteBox.Add(container.NewBorder(nil, nil, widget.NewIcon(iconGlobe), rm, truncLabel(r.Value)))
			continue
		}
		nProg++
		if r.Kind == model.RuleExeName {
			have["exe:"+strings.ToLower(r.Value)] = true
		}
		k := widget.NewLabel(ruleKindLabels[r.Kind])
		k.Importance = widget.LowImportance
		var row fyne.CanvasObject = container.NewBorder(nil, nil, container.NewGridWrap(fyne.NewSize(120, 36), k), rm, truncLabel(r.Value))
		// A rule that can't block anything says why, under it; it is
		// still saved.
		if w := policy.RuleWarning(r.Kind, r.Value); w != "" {
			warn := widget.NewLabel(w)
			warn.Wrapping = fyne.TextWrapWord
			warn.Importance = widget.WarningImportance
			row = container.NewVBox(row, container.NewBorder(nil, nil, widget.NewIcon(theme.WarningIcon()), nil, warn))
		}
		p.progBox.Add(row)
	}
	empty := func(box *fyne.Container, msg string) {
		l := widget.NewLabel(msg)
		l.Importance = widget.LowImportance
		box.Add(l)
	}
	if nProg == 0 {
		empty(p.progBox, "No programs in this list.")
	}
	if nSite == 0 {
		empty(p.siteBox, "No websites in this list yet. Type one above or use Quick add.")
	}
	for _, a := range append(append([]appButton{}, p.appBtns...), p.mostBtns...) {
		all := true
		for _, x := range a.exes {
			all = all && have["exe:"+strings.ToLower(x)]
		}
		if all {
			a.b.Disable()
		} else {
			a.b.Enable()
		}
	}
	for d, b := range p.mostSite {
		if have[d] {
			b.Disable()
		} else {
			b.Enable()
		}
	}
	for d, b := range p.quick {
		if have[d] {
			b.Disable()
		} else {
			b.Enable()
		}
	}
	p.tabs.Items[0].Text = fmt.Sprintf("Programs (%d)", nProg)
	p.tabs.Items[1].Text = fmt.Sprintf("Websites (%d)", nSite)
	p.tabs.Refresh()
}

func (p *listsPage) addRule(r model.BlockRule) error {
	r = policy.NormalizeRule(r)
	if r.Kind == model.RuleWebsite {
		d, err := policy.NormalizeDomain(r.Value)
		if err != nil {
			return err
		}
		r.Value = d
	}
	if err := policy.ValidateRule(r); err != nil {
		return err
	}
	for _, x := range p.rules {
		if x.Kind == r.Kind && strings.EqualFold(x.Value, r.Value) {
			return nil
		}
	}
	p.rules = append(p.rules, r)
	p.checkDirty()
	p.renderRules()
	return nil
}

func (p *listsPage) save() { p.saveThen(func() {}) }

// saveThen saves the list being edited and calls then once it is saved.
func (p *listsPage) saveThen(then func()) {
	l, ok := p.u.svc.BlockList(p.selected)
	if !ok {
		return
	}
	l.Name, l.Color, l.Rules = p.name.Text, p.color.Selected, p.rules
	withUnlock(p.u.w, p.u.svc, "Take rules off the list "+l.Name, func(pw string) error {
		_, err := p.u.svc.SaveBlockList(l, pw)
		if err == nil || errors.Is(err, app.ErrQueued) {
			// Saved, or waiting to take effect (said so): the list keeps its
			// rules until then, as the editor shows again.
			if cur, ok := p.u.svc.BlockList(p.selected); ok && err != nil {
				p.loadEditor(cur)
			}
			p.setDirty(false)
			then()
		}
		return err
	})
}

func (p *listsPage) pickRunning() {
	apps, err := p.u.svc.RunningApps()
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	filter := widget.NewEntry()
	filter.SetPlaceHolder("Filter")
	shown := apps
	list := widget.NewList(func() int { return len(shown) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) { o.(*widget.Label).SetText(shown[i]) })
	added := widget.NewLabel("Tap a program to add it.")
	added.Importance = widget.LowImportance
	list.OnSelected = func(i widget.ListItemID) {
		if err := p.addRule(model.BlockRule{Kind: model.RuleExeName, Value: shown[i]}); err != nil {
			showErr(p.u.w, err)
		} else {
			added.SetText("Added " + shown[i] + ". Remember to Save.")
		}
		list.UnselectAll()
	}
	filter.OnChanged = func(s string) {
		s = strings.ToLower(s)
		shown = shown[:0:0]
		for _, a := range apps {
			if strings.Contains(a, s) {
				shown = append(shown, a)
			}
		}
		list.Refresh()
	}
	d := newCustom("Running programs", "Done", container.NewBorder(filter, added, nil, nil, list), p.u.w)
	d.Resize(fyne.NewSize(420, 520))
	d.Show()
}

func (p *listsPage) browse() {
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		r.Close()
		name := strings.ToLower(filepath.Base(r.URI().Path()))
		showErr(p.u.w, p.addRule(model.BlockRule{Kind: model.RuleExeName, Value: name}))
	}, p.u.w)
	fd.SetFilter(storage.NewExtensionFileFilter([]string{".exe", ".EXE"}))
	fd.Show()
}

func (p *listsPage) presetDialog() {
	presets := importer.Presets()
	var names []string
	for _, l := range presets {
		names = append(names, fmt.Sprintf("%s (%d)", l.Name, len(l.Rules)))
	}
	sel := widget.NewRadioGroup(names, nil)
	sel.SetSelected(names[0])
	showForm("Add a preset list", "Add", "Cancel", []*widget.FormItem{widget.NewFormItem("", sel)}, func(ok bool) {
		if !ok {
			return
		}
		for i, n := range names {
			if n == sel.Selected {
				l, err := p.u.svc.SaveBlockList(presets[i], "")
				if err != nil {
					showErr(p.u.w, err)
					return
				}
				p.selected = l.ID
				p.refresh()
			}
		}
	}, p.u.w)
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
