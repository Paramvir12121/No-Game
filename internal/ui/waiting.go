package ui

import (
	"fmt"
	"image/color"
	"time"

	"nogame/internal/focus"
	"nogame/internal/policy"
)

// After a break, the timer waits for the next focus session (focus.Wait).
// Home shows it: the timer panel counts the time since the break ended
// (or down to focus starting on its own), says what coming back earns, and
// offers Start now and Done for now; the line under the clock says it too,
// in ember once it has gone on a while, and the scene cools.

// driftWarn is how long after a break the wait shows in ember.
const driftWarn = 5 * time.Minute

// pitchEvery is how often the timer panel asks again what coming back
// earns (the day's numbers change as other things are recorded).
const pitchEvery = 30 * time.Second

// driftInk is the wait's colour d after the break: amber (focus next),
// ember once it has gone on a while.
func driftInk(d time.Duration) color.Color {
	if d >= driftWarn {
		return cBlocks()
	}
	return focusInk
}

// showWait shows the wait after a break in the timer panel. at is the
// app's time.
func (p *dashPage) showWait(fs focus.State, at time.Time) {
	w := fs.Wait
	p.idleView.Hide()
	p.runView.Show()
	p.controls.Hide()
	p.startBtn.Hide()
	p.waitCtl.Show()
	label, num, ink := "BREAK OVER", clock(at.Sub(w.EndedAt)), driftInk(at.Sub(w.EndedAt))
	if !w.RestartAt.IsZero() {
		label, num, ink = "BACK TO FOCUS IN", clock(w.RestartAt.Sub(at)), focusInk
	}
	if p.phase.Text != label || p.phase.Color != ink {
		p.phase.Text, p.phase.Color = label, ink
		p.phase.Refresh()
	}
	if p.countdown.Text != num {
		p.countdown.Text = num
		p.countdown.Refresh()
	}
	line := ""
	if pitch := p.returnPitch(w, at); len(pitch) > 0 {
		line = pitch[0]
	}
	if w := p.runView.Size().Width; w > 0 {
		line = fitText(line, p.workingOn.TextSize, true, w)
	}
	if p.workingOn.Text != line {
		p.workingOn.Text = line
		p.workingOn.Refresh()
	}
	if p.lift.Visible() || !p.workingOn.Visible() {
		p.lift.Hidden, p.workingOn.Hidden = true, false
		p.runView.Refresh()
	}
}

// returnPitch is what coming back earns, asked of the service when the
// wait begins and every pitchEvery after.
func (p *dashPage) returnPitch(w focus.Wait, at time.Time) []string {
	if !w.EndedAt.Equal(p.pitchFor) || at.Sub(p.pitchAt) >= pitchEvery || at.Before(p.pitchAt) {
		p.pitch, p.pitchFor, p.pitchAt = p.u.svc.ReturnPitch(), w.EndedAt, at
	}
	return p.pitch
}

// waitLine is the line under the clock while the timer waits after a
// break: how long ago the break ended (and that blocking carries on), or
// when focus starts on its own.
func (p *dashPage) waitLine(fs focus.State, at time.Time) (string, color.Color) {
	w := fs.Wait
	if !w.RestartAt.IsZero() {
		return fmt.Sprintf("Back to focus in %d s", int(max(w.RestartAt.Sub(at), 0).Seconds()+0.99)), focusInk
	}
	d := at.Sub(w.EndedAt)
	text := "Break ended " + minutesAgo(d)
	for _, src := range p.u.svc.Policy().Active {
		if src.Title == policy.BetweenSessions {
			name := src.Title
			if l, ok := p.u.svc.BlockList(src.ListID); ok {
				name = l.Name
			}
			text += " · " + name + " blocked" // the panel at the top says until when
		}
	}
	ink := cMuted()
	if d >= driftWarn {
		ink = cBlocks()
	}
	return text, ink
}

// minutesAgo is how long ago, in minutes: "just now", "4 min ago",
// "1 h 5 min ago".
func minutesAgo(d time.Duration) string {
	m := int(d.Minutes())
	switch {
	case m < 1:
		return "just now"
	case m < 60:
		return fmt.Sprintf("%d min ago", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h ago", m/60)
	}
	return fmt.Sprintf("%d h %d min ago", m/60, m%60)
}

// doneForNow ends the wait after a break: no more focus for now. While
// blocking carries on between sessions it asks the unlock stopping a
// session does.
func (u *UI) doneForNow() {
	withUnlock(u.w, u.svc, "Done for now", u.svc.FocusDoneForNow)
}
