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

	"nogame/internal/store"
)

// Settings › Tracking & data › Phone: pairing No-Game for Android with
// this computer (docs/android/DESIGN.md, section 6), and the phones
// paired.

// phoneCard is the Phone card's live parts.
type phoneCard struct {
	p    *settingsPage
	list *fyne.Container
	// confirm asks the user whether to pair with a phone; tests replace
	// it. It runs on the sync server's goroutine and waits for the answer.
	confirm func(name string) bool
	// pairing is the pairing dialog while it shows.
	pairing *modal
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
	c.list.Refresh()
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
