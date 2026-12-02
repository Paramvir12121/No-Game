package mobile

import (
	"testing"

	"nogame/internal/app"
)

// taskIDByTitle is the task called title in svc's own numbering.
func taskIDByTitle(t *testing.T, svc *app.Service, title string) int64 {
	t.Helper()
	ts, err := svc.Tasks()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ts {
		if x.Title == title {
			return x.ID
		}
	}
	t.Fatalf("no task %q", title)
	return 0
}

// The task being worked on is the same task on both devices, though each
// numbers its tasks its own way: chosen on the phone, it's that task on
// the desktop, and chosen on the desktop, it's that task on the phone.
func TestActiveTaskAcrossDevices(t *testing.T) {
	desk, c := desktopService(t)
	// The phone's own task first: from here the two number differently.
	if err := c.AddTask("Phone first"); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Essay", "Call the bank"} {
		if _, err := desk.QuickAdd(title); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.SyncNow(); err != nil {
		t.Fatal(err)
	}
	deskEssay, phoneEssay := taskIDByTitle(t, desk, "Essay"), taskIDByTitle(t, c.svc, "Essay")
	deskBank, phoneBank := taskIDByTitle(t, desk, "Call the bank"), taskIDByTitle(t, c.svc, "Call the bank")
	if deskEssay == phoneEssay && deskBank == phoneBank {
		t.Fatal("the test needs the devices to number the tasks differently")
	}

	c.StartLink()
	waitFor(t, "the link", c.Linked)

	// Chosen on the phone: the same task on the desktop.
	if err := c.Command(app.CmdSetTask, phoneBank); err != nil {
		t.Fatal(err)
	}
	if got := desk.Focus().TaskID; got != deskBank {
		t.Fatalf("chose Call the bank on the phone; the desktop works on task %d (%q)", got, desk.TaskTitle(got))
	}
	waitFor(t, "the phone showing it", func() bool { return timerOf(t, c).TaskID == phoneBank })

	// Chosen on the desktop: the same task on the phone.
	if err := desk.TimerCommand(app.CmdSetTask, deskEssay, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the desktop's choice on the phone", func() bool { return timerOf(t, c).TaskID == phoneEssay })
	if tm := timerOf(t, c); tm.TaskTitle != "Essay" {
		t.Fatalf("the phone shows %+v", tm)
	}

	// Started on the phone with a task: that task on the desktop.
	if err := c.Command(app.CmdStart, phoneBank); err != nil {
		t.Fatal(err)
	}
	if got := desk.Focus().TaskID; got != deskBank {
		t.Fatalf("started with Call the bank on the phone; the desktop works on task %d", got)
	}
}

// A task just made on the phone, which the desktop hasn't had yet, is
// synced over and chosen there all the same.
func TestActiveTaskMadeOnThePhone(t *testing.T) {
	desk, c := desktopService(t)
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	if err := c.AddTask("Brand new"); err != nil {
		t.Fatal(err)
	}
	if err := c.Command(app.CmdSetTask, taskIDByTitle(t, c.svc, "Brand new")); err != nil {
		t.Fatal(err)
	}
	if got := desk.Focus().TaskID; got == 0 || desk.TaskTitle(got) != "Brand new" {
		t.Fatalf("the desktop works on task %d (%q)", got, desk.TaskTitle(got))
	}
}
