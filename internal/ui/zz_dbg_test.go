package ui

import (
	"testing"

	"fyne.io/fyne/v2"
)

func TestZZDbg(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	t.Logf("idle %v run %v tabs %v step %v start %v cycle %v", d.idleView.MinSize(), d.runView.MinSize(), d.flow.tabs.MinSize(), d.stepLbl.MinSize(), d.startBtn.MinSize(), d.cycle.MinSize())
	t.Logf("phase %v countdown %v working %v lift %v", d.phase.MinSize(), d.countdown.MinSize(), d.workingOn.MinSize(), d.lift.MinSize())
	t.Logf("flow idle %v", d.flow.idle.MinSize())
	for _, s := range d.steppers { t.Logf("stepper %v", s.obj.MinSize()) }
	t.Logf("today parts: grid %v next %v", d.statGrid.MinSize(), d.next.MinSize())
	t.Logf("notes %v sounds %v", d.board.item("notes").content.MinSize(), d.board.item("sounds").content.MinSize())
}
