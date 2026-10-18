package ui

import (
	"fmt"
	"os"
	"path/filepath"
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
// checking a browser, and the history). Each lists its top 20 by time, with
// a button to delete one's history.

// browserCheckDelay is the time to switch to the browser window to check.
const browserCheckDelay = 5 * time.Second

// topUsage is how many apps, and websites, the cards list.
const topUsage = 20

func activityForm(items ...*widget.FormItem) fyne.CanvasObject { return widget.NewForm(items...) }

func subHeading(s string) fyne.CanvasObject {
	return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, headingStyle)
}

// buildAppTracking is the App tracking card's content.
func (p *settingsPage) buildAppTracking() fyne.CanvasObject {
	u := p.u
	delAll := widget.NewButtonWithIcon("Delete all app history", theme.DeleteIcon(), func() {
		showConfirm("Delete app history", "Remove the recorded time of every app?", func(ok bool) {
			if ok {
				showErr(u.w, u.svc.DeleteAllAppHistory())
				p.renderUsage() // only the lists: the form may have changes not saved
			}
		}, u.w)
	})
	idleHelp := widget.NewLabel("No time is recorded after this long without keyboard, mouse or game controller input, for apps or websites. A full-screen game or video always counts.")
	idleHelp.Wrapping = fyne.TextWrapWord
	idleHelp.Importance = widget.LowImportance
	fi := widget.NewFormItem
	return container.NewVBox(
		activityForm(fi("", p.track), fi("Idle after (min)", p.idle), fi("", idleHelp)),
		subHeading(fmt.Sprintf("Most-used apps (top %d)", topUsage)),
		caption("The category is used in Stats. The bin deletes an app's recorded time."),
		p.apps,
		container.NewHBox(delAll),
	)
}

// buildWebTracking is the Website tracking card's content.
func (p *settingsPage) buildWebTracking() fyne.CanvasObject {
	u := p.u
	p.sites = widget.NewCheck("Track websites in browsers (the site only, like youtube.com, never full links)", func(on bool) {
		p.syncSiteChecks()
	})
	p.skipPriv = widget.NewCheck("Skip private and incognito windows", func(bool) { p.syncSiteChecks() })
	p.countPriv = widget.NewCheck("Still count private windows as browser time (without the site)", nil)

	p.neverBox = container.NewVBox()
	p.neverEntry = widget.NewEntry()
	p.neverEntry.SetPlaceHolder("e.g. mybank.com, or paste a link")
	addNever := func() {
		d, err := policy.NormalizeDomain(p.neverEntry.Text)
		if err != nil {
			showErr(u.w, err)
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
	addBtn := widget.NewButtonWithIcon("Add", theme.ContentAddIcon(), addNever)

	siteHelp := widget.NewLabel("Works with Chrome, Edge, Brave, Opera, Vivaldi and Firefox by reading the browser's address bar, " +
		"the way screen readers do. A site's time is part of its browser's time. When a window can't be read, or looks private, " +
		"no site is recorded. Changes here apply when you press Save settings.")
	siteHelp.Wrapping = fyne.TextWrapWord
	siteHelp.Importance = widget.LowImportance
	check := widget.NewButtonWithIcon("Check a browser window…", theme.SearchIcon(), p.checkBrowser)
	if !u.svc.CanReadBrowsers() {
		check.Disable()
	}
	delAll := widget.NewButtonWithIcon("Delete all website history", theme.DeleteIcon(), func() {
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
		caption("The category is used in Stats; on a categorised site the browser's time counts as the site's. "+
			"A site without its own category has its parent site's (m.youtube.com has youtube.com's). The bin deletes a website's recorded time, its subdomains included."),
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

// renderNever lists the sites never recorded, each with a remove button.
func (p *settingsPage) renderNever() {
	p.neverBox.RemoveAll()
	for i, s := range p.never {
		i := i
		rm := widget.NewButtonWithIcon("", theme.ContentRemoveIcon(), func() {
			p.never = append(p.never[:i:i], p.never[i+1:]...)
			p.renderNever()
		})
		rm.Importance = widget.LowImportance
		p.neverBox.Add(container.NewBorder(nil, nil, widget.NewIcon(iconGlobe), rm, widget.NewLabel(s)))
	}
	if len(p.never) == 0 {
		p.neverBox.Add(caption("None: every site is recorded."))
	}
	p.checkDirty()
}

func (p *settingsPage) refreshActivity() {
	st := p.u.svc.Settings()
	p.sites.SetChecked(st.TrackSites)
	p.skipPriv.SetChecked(st.SkipPrivate)
	p.countPriv.SetChecked(st.CountPrivate)
	p.never = append([]string(nil), st.NeverSites...)
	p.renderNever()
	p.syncSiteChecks()
	p.renderUsage()
}

// renderUsage lists the top apps (with their category) and websites, each
// with a button that deletes its recorded time.
func (p *settingsPage) renderUsage() {
	u := p.u
	apps, sites, err := u.svc.RecordedUsage()
	if err != nil {
		showErr(u.w, err)
	}
	cats := map[string]model.Category{}
	if known, err := u.svc.Apps(); err == nil {
		for _, a := range known {
			cats[a.ExeName] = a.Category
		}
	}
	siteCats, _ := u.svc.SiteCategories()
	del := func(name string, f func(string) error) *widget.Button {
		b := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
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

	// category is a Productive / Neutral / Distracting picker saved as soon
	// as it changes.
	opts := []string{categoryLabels[model.CategoryProductive], categoryLabels[model.CategoryNeutral], categoryLabels[model.CategoryDistracting]}
	category := func(c model.Category, save func(model.Category) error) fyne.CanvasObject {
		sel := widget.NewSelect(opts, nil)
		sel.SetSelected(categoryLabels[c])
		if sel.Selected == "" {
			sel.SetSelected(categoryLabels[model.CategoryNeutral])
		}
		sel.OnChanged = func(s string) {
			for c, l := range categoryLabels {
				if l == s {
					showErr(u.w, save(c))
				}
			}
		}
		return container.NewGridWrap(fyne.NewSize(124, 36), sel)
	}
	name := func(s string) fyne.CanvasObject {
		l := widget.NewLabel(s)
		l.Truncation = fyne.TextTruncateEllipsis
		return l
	}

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
