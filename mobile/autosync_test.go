package mobile

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"nogame/internal/model"
)

// Linked, records move by themselves: a task added on the desktop shows
// on the phone at once (the desktop says so on the timer's stream), and
// one added on the phone reaches the desktop a few seconds later.
func TestSyncsByItself(t *testing.T) {
	desk, c := desktopService(t)
	c.StartLink()
	waitFor(t, "the link", c.Linked)

	if _, err := desk.SaveTask(model.Task{Title: "From the desktop"}); err != nil {
		t.Fatal(err)
	}
	phoneHas := func(title string) bool {
		var items []FullTask
		js, _ := c.AllTasksJSON()
		json.Unmarshal([]byte(js), &items)
		return slices.ContainsFunc(items, func(i FullTask) bool { return i.Title == title })
	}
	waitLong(t, "the desktop's task on the phone", func() bool { return phoneHas("From the desktop") })

	if err := c.AddTask("From the phone"); err != nil {
		t.Fatal(err)
	}
	deskHas := func(title string) bool {
		ts, _ := desk.Tasks()
		return slices.ContainsFunc(ts, func(t model.Task) bool { return t.Title == title })
	}
	waitLong(t, "the phone's task on the desktop", func() bool { return deskHas("From the phone") })

	// What a sync brings starts at most one more: then the phone is quiet.
	waitLong(t, "quiet", func() bool {
		c.auto.mu.Lock()
		defer c.auto.mu.Unlock()
		return !c.auto.syncing && !c.auto.again && !c.auto.due
	})
}

// waitLong waits for what syncing by itself takes: a few seconds, and
// more under the race detector.
func waitLong(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s", what)
		}
	}
}

// Back on a network, Reconnect drops the open try and links again at
// once; with the desktop gone, a sync by itself that fails is tried again
// later, waiting longer each time.
func TestReconnectAndRetry(t *testing.T) {
	desk, c := desktopService(t)
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	c.Reconnect()
	waitLong(t, "linked again", c.Linked)

	desk.Shutdown() // the desktop off
	if err := c.AddTask("While it's off"); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "a retry set", func() bool {
		c.auto.mu.Lock()
		defer c.auto.mu.Unlock()
		return c.auto.retry == retryFirst && c.auto.due
	})
}
