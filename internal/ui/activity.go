package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/stats"
	"nogame/internal/system"
)

// Two Settings cards: App tracking (the app in the foreground, its
// category in Stats, its history) and, below it, Website tracking (the site
// in the browser's address bar only, private windows, sites never recorded,
// checking a browser, and the history). Each lists its top 30 by time, with
// a button to delete one's history.

// browserCheckDelay is the time to switch to the browser window to check.
const browserCheckDelay = 5 * time.Second

// topUsage is how many apps, and websites, the cards list.
const topUsage = 30

func activityForm(items ...*widget.FormItem) fyne.CanvasObject { return widget.NewForm(items...) }

func subHeading(s string) fyne.CanvasObject {
	return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, headingStyle)
}

// buildAppTracking is the App tracking card's content.
func (p *settingsPage) buildAppTracking() fyne.CanvasObject {
	u := p.u
	delAll := newButtonWithIcon("Delete all app history", theme.DeleteIcon(), func() {
		showConfirm("Delete app history", "Remove the recorded time of every app?", func(ok bool) {
			if ok {
				showErr(u.w, u.svc.DeleteAllAppHistory())
				p.renderUsage() // only the lists: the form may have changes not saved
			}
		}, u.w)
	})
	idleHelp := p.help("If there's no keyboard, mouse or game controller input for this long, No-Game stops recording time for apps and websites until you're back. A full-screen game or video always counts as in use.")
	p.idleErr = widget.NewLabel("")
	p.idleErr.Importance = widget.DangerImportance
	p.idleErr.Hide()
	fi := widget.NewFormItem
	return container.NewVBox(
		activityForm(fi("", p.track), fi("Idle after", container.NewVBox(shortField(p.idle, "minutes (1–60)"), p.idleErr)), fi("", idleHelp)),
		subHeading(fmt.Sprintf("Most-used apps (top %d)", topUsage)),
		caption("Give each app a category: Stats uses it to show your productive and distracting time. The bin deletes that app's recorded time."),
		p.apps,
		container.NewHBox(delAll),
	)
}

// buildWebTracking is the Website tracking card's content.
func (p *settingsPage) buildWebTracking() fyne.CanvasObject {
	u := p.u
	p.sites = newCheck("Track websites in browsers (the site only, like youtube.com, never full links)", func(on bool) {
		p.syncSiteChecks()
	})
	p.skipPriv = newCheck("Skip private and incognito windows", func(bool) { p.syncSiteChecks() })
	p.countPriv = newCheck("Still count private windows as browser time (without the site)", nil)

	p.neverBox = container.NewVBox()
	p.neverEntry = newEntry()
	p.neverEntry.SetPlaceHolder("e.g. mybank.com, or paste a link")
	addNever := func() {
		d, err := policy.NormalizeDomain(p.neverEntry.Text)
		if err != nil {
			showErrAt(u.w, "Add the website", err)
			return
		}
		for _, x := range p.never {
			if x == d {
				p.neverEntry.SetText("")
				return
			}
		}
		p.never = append(p.never, d)
		p.neverEntry.SetText("")
		p.renderNever()
	}
	p.neverEntry.OnSubmitted = func(string) { addNever() }
	addBtn := newButtonWithIcon("Add", theme.ContentAddIcon(), addNever)

	siteHelp := p.help("Works with Chrome, Edge, Brave, Opera, Vivaldi and Firefox: No-Game reads the address bar the " +
		"same way screen readers do. A site's time is counted within its browser's time. If a window can't be read, or " +
		"looks private, no site is recorded for it. Check a browser window… shows what No-Game can read.")
	check := newButtonWithIcon("Check a browser window…", theme.SearchIcon(), p.checkBrowser)
	if !u.svc.CanReadBrowsers() {
		check.Disable()
	}
	delAll := newButtonWithIcon("Delete all website history", theme.DeleteIcon(), func() {
		showConfirm("Delete website history", "Remove the recorded time of every website?", func(ok bool) {
			if ok {
				showErr(u.w, u.svc.DeleteAllSiteHistory())
				p.renderUsage() // only the lists: the form may have changes not saved
			}
		}, u.w)
	})
	p.siteRows = container.NewVBox()
	fi := widget.NewFormItem
	return container.NewVBox(
		activityForm(fi("", p.sites), fi("", p.skipPriv), fi("", p.countPriv),
			fi("Never record", container.NewVBox(container.NewBorder(nil, nil, nil, addBtn, p.neverEntry), p.neverBox)),
			fi("", siteHelp), fi("", container.NewHBox(check))),
		subHeading(fmt.Sprintf("Most-visited websites (top %d)", topUsage)),
		caption("Give each website a category for Stats; time in the browser on that site then counts in the site's "+
			"category. A site without its own category uses its parent site's (m.youtube.com uses youtube.com's). "+
			"The bin deletes a website's recorded time, including its subdomains."),
		p.siteRows,
		container.NewHBox(delAll),
	)
}

// syncSiteChecks enables the private-window options only when they apply.
func (p *settingsPage) syncSiteChecks() {
	if p.sites.Checked {
		p.skipPriv.Enable()
	} else {
		p.skipPriv.Disable()
	}
	if p.sites.Checked && p.skipPriv.Checked {
		p.countPriv.Enable()
	} else {
		p.countPriv.Disable()
	}
}

// renderNever lists the sites never recorded, each with a remove button,
// and saves the list (nothing to save if it is as saved).
func (p *settingsPage) renderNever() {
	p.neverBox.RemoveAll()
	for i, s := range p.never {
		i := i
		rm := newIconButton("Remove", theme.ContentRemoveIcon(), func() {
			p.never = append(p.never[:i:i], p.never[i+1:]...)
			p.renderNever()
		})
		rm.Importance = widget.LowImportance
		p.neverBox.Add(container.NewBorder(nil, nil, widget.NewIcon(iconGlobe), rm, widget.NewLabel(s)))
	}
	if len(p.never) == 0 {
		p.neverBox.Add(caption("None: every site is recorded."))
	}
	never := append([]string(nil), p.never...)
	p.saveField(func(st *model.Settings) { st.NeverSites = never })
}

// refreshActivity shows the tracking settings as saved (they save as they
// change), and the recorded apps and websites.
func (p *settingsPage) refreshActivity() {
	st := p.u.svc.Settings()
	was := p.loading
	p.loading = true // shown, not changed: nothing to save
	p.track.SetChecked(st.TrackActivity)
	p.checkU.SetChecked(st.CheckUpdates)
	// Not under the typing: a number being typed stays as it is.
	if p.u.w.Canvas().Focused() != p.idle && atoi(p.idle.Text, -1) != st.IdleMin {
		p.idle.SetText(fmt.Sprint(st.IdleMin))
		p.idleErr.Hide()
	}
	p.sites.SetChecked(st.TrackSites)
	p.skipPriv.SetChecked(st.SkipPrivate)
	p.countPriv.SetChecked(st.CountPrivate)
	p.never = append([]string(nil), st.NeverSites...)
	p.renderNever()
	p.loading = was
	p.syncSiteChecks()
	p.renderUsage()
}

// idleMin bounds "Idle after", as model.Settings.Sanitize does.
const idleMinLo, idleMinHi = 1, 60

// watchTracking saves each tracking setting, and the update check, as it
// changes. "Idle after" saves once typing rests (or on Enter), if it is in
// range: otherwise it says what is.
func (p *settingsPage) watchTracking() {
	if p.after == nil {
		p.after = func(d time.Duration, f func()) { settingsLater(d, f) }
	}
	check := func(c *kbCheck, set func(*model.Settings, bool)) {
		prev := c.OnChanged
		c.OnChanged = func(on bool) {
			if prev != nil {
				prev(on)
			}
			p.saveField(func(st *model.Settings) { set(st, on) })
		}
	}
	check(p.track, func(st *model.Settings, on bool) { st.TrackActivity = on })
	check(p.sites, func(st *model.Settings, on bool) { st.TrackSites = on })
	check(p.skipPriv, func(st *model.Settings, on bool) { st.SkipPrivate = on })
	check(p.countPriv, func(st *model.Settings, on bool) { st.CountPrivate = on })
	check(p.checkU, func(st *model.Settings, on bool) { st.CheckUpdates = on })

	saveIdle := func() {
		v, err := strconv.Atoi(strings.TrimSpace(p.idle.Text))
		if err != nil || v < idleMinLo || v > idleMinHi {
			p.idleErr.SetText(fmt.Sprintf("A whole number from %d to %d", idleMinLo, idleMinHi))
			p.idleErr.Show()
			return
		}
		p.idleErr.Hide()
		p.saveField(func(st *model.Settings) { st.IdleMin = v })
	}
	p.idle.OnChanged = func(string) {
		if p.loading {
			return
		}
		p.idleGen++
		gen := p.idleGen
		p.after(idleRest, func() {
			if gen == p.idleGen {
				saveIdle()
			}
		})
	}
	p.idle.OnSubmitted = func(string) {
		p.idleGen++ // no save left waiting
		saveIdle()
	}
}

// idleRest is how long typing in "Idle after" rests before it is saved.
const idleRest = 800 * time.Millisecond

// renderUsage lists the top apps (with their category) and websites, each
// with a button that deletes its recorded time.
func (p *settingsPage) renderUsage() {
	u := p.u
	apps, sites, err := u.svc.RecordedUsage()
	if err != nil {
		showErrAt(u.w, "Show the recorded time", err)
	}
	cats := map[string]model.Category{}
	if known, err := u.svc.Apps(); err == nil {
		for _, a := range known {
			cats[a.ExeName] = a.Category
		}
	}
	siteCats, _ := u.svc.SiteCategories()
	del := func(name string, f func(string) error) *namedButton {
		b := newIconButton("Delete", theme.DeleteIcon(), func() {
			showConfirm("Delete history", fmt.Sprintf("Remove all recorded time of %s?", name), func(ok bool) {
				if ok {
					showErr(u.w, f(name))
					p.renderUsage()
				}
			}, u.w)
		})
		b.Importance = widget.LowImportance
		return b
	}
	dur := func(secs int) fyne.CanvasObject {
		t := widget.NewLabel(fmtDur(secs))
		t.Importance = widget.LowImportance
		return t
	}

	category := func(c model.Category, save func(model.Category) error) fyne.CanvasObject {
		return categoryPicker(u.w, c, save)
	}
	name := usageName

	// Two to a row.
	appGrid := container.NewGridWithColumns(2)
	for _, a := range apps[:min(len(apps), topUsage)] {
		exe := a.Name
		right := container.NewHBox(dur(a.Seconds), category(cats[exe], func(c model.Category) error { return u.svc.SetAppCategory(exe, c) }),
			del(exe, u.svc.DeleteAppHistory))
		appGrid.Add(container.NewBorder(nil, nil, nil, right, name(exe)))
	}
	p.apps.RemoveAll()
	p.apps.Add(appGrid)
	if len(apps) == 0 {
		p.apps.Add(caption("Apps appear here once app tracking has recorded some use."))
	}

	siteGrid := container.NewGridWithColumns(2)
	for _, w := range sites[:min(len(sites), topUsage)] {
		site := w.Name
		// A site without its own category shows the one it takes from its
		// parent domain, and says so. Changing one can change the others.
		c, from, _ := stats.SiteCategory(siteCats, site)
		right := container.NewHBox(dur(w.Seconds), category(c, func(c model.Category) error {
			err := u.svc.SetSiteCategory(site, c)
			if err == nil {
				p.renderUsage()
			}
			return err
		}), del(site, u.svc.DeleteSiteHistory))
		label := name(site)
		if from != "" && from != site {
			hint := canvas.NewText("Category from "+from, cMuted())
			hint.TextSize = theme.CaptionTextSize()
			label = container.NewBorder(nil, newFitLabel(false, hint).obj, nil, nil, label)
		}
		siteGrid.Add(container.NewBorder(nil, nil, widget.NewIcon(iconGlobe), right, label))
	}
	p.siteRows.RemoveAll()
	p.siteRows.Add(siteGrid)
	if len(sites) == 0 {
		p.siteRows.Add(caption("Websites appear here once website tracking has recorded some use."))
	}
}

// categoryPicker is a Productive / Neutral / Distracting picker saved as
// soon as it changes.
func categoryPicker(w fyne.Window, c model.Category, save func(model.Category) error) fyne.CanvasObject {
	opts := []string{categoryLabels[model.CategoryProductive], categoryLabels[model.CategoryNeutral], categoryLabels[model.CategoryDistracting]}
	sel := widget.NewSelect(opts, nil)
	sel.SetSelected(categoryLabels[c])
	if sel.Selected == "" {
		sel.SetSelected(categoryLabels[model.CategoryNeutral])
	}
	sel.OnChanged = func(s string) {
		for c, l := range categoryLabels {
			if l == s {
				showErr(w, save(c))
			}
		}
	}
	return container.NewGridWrap(fyne.NewSize(124, 36), sel)
}

// usageName is an app's or a website's name in the most-used lists.
func usageName(s string) fyne.CanvasObject {
	l := widget.NewLabel(s)
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}

// checkBrowser saves what the address bar reader sees in a browser window,
// to check that it finds the address and recognises private windows.
func (p *settingsPage) checkBrowser() {
	u := p.u
	msg := fmt.Sprintf("Press Start, then switch to the browser window to check (a private window too, if you like) within %d seconds. "+
		"No-Game reads it the way it does when tracking and saves what it finds to a text file on this computer.", int(browserCheckDelay.Seconds()))
	newModal("Check a browser window", "Start", "Cancel", dialogText(msg), func(ok bool) {
		if !ok {
			return
		}
		go func() {
			time.Sleep(browserCheckDelay)
			report, _ := u.svc.BrowserReport()
			dir, err := system.DataDir()
			path := filepath.Join(dir, "browser-check.txt")
			if err == nil {
				err = os.WriteFile(path, []byte(report), 0o600)
			}
			fyne.Do(func() {
				if err != nil {
					showErr(u.w, err)
					return
				}
				lines := strings.SplitN(report, "\n", 8)
				if len(lines) > 7 {
					lines = lines[:7]
				}
				u.Show()
				showInfo("Browser checked", strings.Join(lines, "\n")+"\n\nThe full report is in "+path, u.w)
			})
		}()
	}, u.w).Show()
}
