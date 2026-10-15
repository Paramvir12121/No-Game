package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/policy"
	"nogame/internal/system"
)

// The Activity tracking card: apps, websites in browsers (the site only),
// private windows, sites never recorded, checking a browser, and deleting
// the history of one app or website.

// browserCheckDelay is the time to switch to the browser window to check.
const browserCheckDelay = 5 * time.Second

func (p *settingsPage) buildActivity() fyne.CanvasObject {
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

	delSome := widget.NewButtonWithIcon("Delete an app's or website's history…", theme.DeleteIcon(), p.deleteHistoryDialog)
	delAll := widget.NewButtonWithIcon("Delete all activity history", theme.DeleteIcon(), func() {
		showConfirm("Delete activity history", "Remove all recorded app and website use?", func(ok bool) {
			if ok {
				showErr(u.w, u.svc.DeleteActivityHistory())
				p.refresh()
			}
		}, u.w)
	})

	form := func(items ...*widget.FormItem) fyne.CanvasObject { return widget.NewForm(items...) }
	fi := widget.NewFormItem
	sub := func(s string) fyne.CanvasObject {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, headingStyle)
	}
	return container.NewVBox(
		form(fi("", p.track), fi("Idle after (min)", p.idle)),
		sub("Websites"),
		form(fi("", p.sites), fi("", p.skipPriv), fi("", p.countPriv),
			fi("Never record", container.NewVBox(container.NewBorder(nil, nil, nil, addBtn, p.neverEntry), p.neverBox)),
			fi("", siteHelp), fi("", container.NewHBox(check))),
		sub("App categories (used in Stats)"),
		p.apps,
		sub("History"),
		container.NewHBox(delSome, delAll),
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
}

func (p *settingsPage) refreshActivity() {
	st := p.u.svc.Settings()
	p.sites.SetChecked(st.TrackSites)
	p.skipPriv.SetChecked(st.SkipPrivate)
	p.countPriv.SetChecked(st.CountPrivate)
	p.never = append([]string(nil), st.NeverSites...)
	p.renderNever()
	p.syncSiteChecks()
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

// deleteHistoryDialog lists every app and website with recorded time, each
// with a button that deletes its history.
func (p *settingsPage) deleteHistoryDialog() {
	u := p.u
	body := container.NewVBox()
	var fill func()
	row := func(name string, secs int, del func() error) fyne.CanvasObject {
		b := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			showConfirm("Delete history", fmt.Sprintf("Remove all recorded time of %s?", name), func(ok bool) {
				if ok {
					showErr(u.w, del())
					fill()
					p.refresh()
				}
			}, u.w)
		})
		b.Importance = widget.LowImportance
		t := widget.NewLabel(fmtDur(secs))
		t.Importance = widget.LowImportance
		return container.NewBorder(nil, nil, nil, container.NewHBox(t, b), widget.NewLabel(name))
	}
	fill = func() {
		body.RemoveAll()
		apps, sites, err := u.svc.RecordedUsage()
		if err != nil {
			showErr(u.w, err)
			return
		}
		section := func(title string, items []app.UsageItem, del func(string) error, empty string) {
			body.Add(widget.NewLabelWithStyle(title, fyne.TextAlignLeading, headingStyle))
			if len(items) == 0 {
				body.Add(caption(empty))
			}
			for _, it := range items {
				it := it
				body.Add(row(it.Name, it.Seconds, func() error { return del(it.Name) }))
			}
		}
		section("Apps", apps, u.svc.DeleteAppHistory, "No app use recorded.")
		section("Websites", sites, u.svc.DeleteSiteHistory, "No website use recorded.")
	}
	fill()
	d := newCustom("Delete an app's or website's history", "Close", container.NewVScroll(body), u.w)
	d.Resize(fyne.NewSize(520, 480))
	d.Show()
}
