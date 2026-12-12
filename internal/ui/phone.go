package ui

import (
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"rsc.io/qr"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// Settings › Devices: pairing No-Game for Android with this computer
// (docs/android/DESIGN.md, section 6), and the phones paired. Settings ›
// Tracking & data › Phone app tracking: what the phones send.

// iconDevices is the Devices tab's icon.
var iconDevices = theme.ComputerIcon()

// phoneCard is the Phone card's live parts.
type phoneCard struct {
	p    *settingsPage
	list *fyne.Container
	// confirm asks the user whether to pair with a phone; tests replace
	// it. It runs on the sync server's goroutine and waits for the answer.
	confirm func(name string) bool
	// pairing is the pairing dialog while it shows.
	pairing *modal
	// track is Phone app tracking's summary (buildTracking).
	track *fyne.Container
	// apps is its list of the phones' most-used apps, each with its
	// category.
	apps *fyne.Container
}

// pairAnswerWait is how long the desktop waits for the user to answer
// "Pair with …?" before saying no.
const pairAnswerWait = 2 * time.Minute

func (p *settingsPage) buildPhone() fyne.CanvasObject {
	c := &phoneCard{p: p, list: container.NewVBox()}
	c.confirm = c.ask
	p.phone = c
	pair := newButtonWithIcon("Pair a phone…", theme.ContentAddIcon(), c.pair)
	c.refresh()
	return container.NewVBox(
		p.help("No-Game for Android counts the time you spend on your phone and keeps its timer, tasks and stats in step with this computer's, over your Wi-Fi: nothing goes through the internet. Pair it once: this computer shows a code, and the phone scans it."),
		c.list, container.NewHBox(pair))
}

// refresh lists the paired phones.
func (c *phoneCard) refresh() {
	peers, err := c.p.u.svc.PairedDevices()
	if err != nil {
		slog.Warn("listing the paired phones", "err", err)
	}
	c.list.RemoveAll()
	if len(peers) == 0 {
		c.list.Add(caption("No phone paired."))
	}
	for _, d := range peers {
		c.list.Add(c.row(d))
	}
	if len(peers) > 0 {
		st, err := c.p.u.svc.SyncStatus()
		if err != nil {
			slog.Warn("reading the sync status", "err", err)
		}
		for _, line := range syncProblems(st, time.Now()) {
			l := widget.NewLabel(line)
			l.Importance, l.Wrapping = widget.WarningImportance, fyne.TextWrapWord
			c.list.Add(l)
		}
	}
	c.list.Refresh()
	c.refreshTracking(peers)
}

// buildTracking is Phone app tracking: what the paired phones sent, a
// switch for showing it in Stats, and a way to forget it.
func (c *phoneCard) buildTracking() fyne.CanvasObject {
	c.track = container.NewVBox()
	svc := c.p.u.svc
	show := widget.NewCheck("Show the phone's screen time in Stats", nil)
	show.SetChecked(svc.ShowPhoneInStats()) // before OnChanged: showing it isn't a change
	show.OnChanged = func(on bool) {
		showErr(c.p.u.w, svc.SavePref(app.PrefStatsPhone, on))
		if c.p.u.stats != nil {
			c.p.u.stats.refreshSoon()
		}
	}
	del := newButtonWithIcon("Delete phone usage history", theme.DeleteIcon(), func() {
		showConfirm("Delete the phone's usage history?", "The screen time your phones sent is deleted from this computer. "+
			"Their focus sessions and pickups stay. From now on, what they send is kept again.", func(ok bool) {
			if ok {
				showErr(c.p.u.w, svc.DeletePhoneUsage())
				c.refresh()
			}
		}, c.p.u.w)
	})
	c.apps = container.NewVBox()
	peers, _ := svc.PairedDevices()
	c.refreshTracking(peers)
	return container.NewVBox(
		c.p.help("No-Game for Android counts the time you spend in each app on your phone, and how often you unlock it during focus. "+
			"It sends both to this computer when it syncs, for Stats: the phone's screen time next to this computer's."),
		c.track, show,
		subHeading(fmt.Sprintf("Most-used phone apps (top %d)", topUsage)),
		caption("Give each phone app a category: the phone's Stats uses it to show your productive and distracting time. "+
			"A category chosen here or on the phone is the same on both once they sync."),
		c.apps,
		container.NewHBox(del))
}

// refreshTracking shows, for each paired phone, what it sent.
func (c *phoneCard) refreshTracking(peers []store.Peer) {
	if c.track == nil {
		return
	}
	c.track.RemoveAll()
	var phones []store.Peer
	for _, d := range peers {
		if d.Kind == store.DeviceAndroid {
			phones = append(phones, d)
		}
	}
	if len(phones) == 0 {
		goDevices := newButtonWithIcon("Pair a phone in Devices", iconDevices, func() { c.p.tabs.SelectIndex(tabDevices) })
		c.track.Add(caption("No phone paired."))
		c.track.Add(container.NewHBox(goDevices))
		c.track.Refresh()
		return
	}
	u, err := c.p.u.svc.OtherDeviceUsage(store.DeviceAndroid, time.Now(), 1)
	if err != nil {
		slog.Warn("reading the phones' usage", "err", err)
	}
	for _, d := range phones {
		name := widget.NewLabel(d.Name)
		name.TextStyle.Bold = true
		c.track.Add(container.NewHBox(name, caption(lastSync(d.LastSyncAt, time.Now()))))
	}
	today := "Nothing from the phone yet today: it sends its use each time it syncs."
	if u.TotalSec > 0 || u.Pickups > 0 {
		today = fmt.Sprintf("Today: %s on the phone, %s during focus.", fmtDur(u.TotalSec), plural(u.Pickups, "pickup"))
		if len(u.Apps) > 0 {
			today += fmt.Sprintf(" Most used: %s (%s).", u.Apps[0].Label, fmtDur(u.Apps[0].Sec))
		}
	}
	c.track.Add(caption(today))
	c.track.Refresh()
	c.renderApps()
}

// renderApps lists the phones' most-used apps, two to a row, each with its
// category, saved as soon as it changes.
func (c *phoneCard) renderApps() {
	if c.apps == nil {
		return
	}
	u := c.p.u
	apps, err := u.svc.PhoneApps(time.Now())
	if err != nil {
		slog.Warn("reading the phones' apps", "err", err)
	}
	grid := container.NewGridWithColumns(2)
	for _, a := range apps[:min(len(apps), topUsage)] {
		pkg := a.App
		dur := widget.NewLabel(fmtDur(a.Sec))
		dur.Importance = widget.LowImportance
		pick := categoryPicker(u.w, model.Category(a.Category), func(cat model.Category) error {
			return u.svc.SetPhoneAppCategory(pkg, string(cat))
		})
		grid.Add(container.NewBorder(nil, nil, nil, container.NewHBox(dur, pick), usageName(a.Label)))
	}
	c.apps.RemoveAll()
	c.apps.Add(grid)
	if len(apps) == 0 {
		c.apps.Add(caption("Phone apps appear here once a paired phone has sent its screen time."))
	}
	c.apps.Refresh()
}

func (c *phoneCard) row(d store.Peer) fyne.CanvasObject {
	name := widget.NewLabel(d.Name)
	name.TextStyle.Bold = true
	when := caption(lastSync(d.LastSyncAt, time.Now()))
	unpair := newButtonWithIcon("Unpair", theme.DeleteIcon(), func() {
		showConfirm("Unpair "+d.Name+"?", "It won't sync with this computer any more. What it synced (its sessions and app time) stays. You can pair it again.",
			func(ok bool) {
				if ok {
					showErr(c.p.u.w, c.p.u.svc.Unpair(d.ID))
					c.refresh()
				}
			}, c.p.u.w)
	})
	return container.NewBorder(nil, nil, nil, unpair, container.NewHBox(name, when))
}

// syncProblems are what went wrong syncing, to show under the phones: the
// last failure serving them (none once a phone is served again), and the
// changes from a phone that couldn't be saved here this past week.
func syncProblems(st syncer.Status, now time.Time) []string {
	var out []string
	if st.LastError != "" {
		when := st.ErrorAt.Format("15:04")
		if y, m, d := st.ErrorAt.Date(); y != now.Year() || m != now.Month() || d != now.Day() {
			when = st.ErrorAt.Format("Jan 2, 15:04")
		}
		out = append(out, fmt.Sprintf("Sync failed at %s: %s.", when, st.LastError))
	}
	if n := st.RecentRejects(now); n > 0 {
		out = append(out, fmt.Sprintf("This week, %s from the phone couldn't be saved here and were left out (No-Game's log names them).", plural(n, "change")))
	}
	return out
}

// lastSync says when a phone last synced: "synced just now", "synced
// 5 min ago", "not synced yet".
func lastSync(at, now time.Time) string {
	switch d := now.Sub(at); {
	case at.IsZero():
		return "not synced yet"
	case d < time.Minute:
		return "synced just now"
	case d < time.Hour:
		return fmt.Sprintf("synced %d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("synced %d h ago", int(d.Hours()))
	}
	return "synced " + at.Format("Jan 2")
}

// pair shows the pairing code until the phone pairs or the dialog closes.
func (c *phoneCard) pair() {
	u := c.p.u
	invite, err := u.svc.PairPhone(func(name, _ string) bool { return c.confirm(name) })
	if err != nil {
		showErr(u.w, err)
		return
	}
	img, err := qrImage(invite)
	if err != nil {
		u.svc.StopPairing()
		showErr(u.w, err)
		return
	}
	code := canvas.NewImageFromImage(img)
	code.FillMode = canvas.ImageFillContain
	code.ScaleMode = canvas.ImageScalePixels
	code.SetMinSize(fyne.NewSize(260, 260))
	code.Resize(fyne.NewSize(260, 260))
	copyBtn := newButtonWithIcon("Copy the code instead", theme.ContentCopyIcon(), func() {
		u.a.Clipboard().SetContent(invite)
		u.toast.note("Copied. Paste it in No-Game on your phone: Settings › Pair with your computer.")
	})
	body := container.NewVBox(
		dialogText("On your phone, open No-Game, then Settings › Pair with your computer, and scan this code. The phone must be on the same Wi-Fi as this computer."),
		container.NewCenter(code),
		caption("The code works once, for 5 minutes. This computer asks you before it pairs."),
		container.NewHBox(copyBtn))
	m := newCustom("Pair a phone", "Close", body, u.w)
	m.callback = func(bool) {
		c.pairing = nil
		u.svc.StopPairing()
		c.refresh()
	}
	c.pairing = m
	m.Show()
}

// ask is the "Pair with …?" question, from the sync server's goroutine:
// shown on the UI thread, waited for here. A paired phone closes the
// pairing dialog.
func (c *phoneCard) ask(name string) bool {
	answer := make(chan bool, 1)
	fyne.Do(func() {
		showConfirm("Pair with "+name+"?",
			name+" asks to pair with this computer. Pair only a phone of your own: it will see your tasks, notes, sessions and app time.",
			func(ok bool) {
				answer <- ok
				if ok && c.pairing != nil {
					c.pairing.Hide()
					c.pairing = nil
					c.p.u.toast.note("Paired with " + name + ".")
				}
				c.refresh()
			}, c.p.u.w)
	})
	select {
	case ok := <-answer:
		return ok
	case <-time.After(pairAnswerWait):
		return false
	}
}

// qrImage draws text as a QR code: black on white, 6 px a module, with
// the quiet zone around it that scanners need.
func qrImage(text string) (image.Image, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, fmt.Errorf("making the pairing code: %w", err)
	}
	const scale, quiet = 6, 4
	side := (code.Size + 2*quiet) * scale
	img := image.NewGray(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			mx, my := x/scale-quiet, y/scale-quiet
			v := uint8(255)
			if mx >= 0 && my >= 0 && mx < code.Size && my < code.Size && code.Black(mx, my) {
				v = 0
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img, nil
}
