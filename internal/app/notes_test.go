package app

import (
	"errors"
	"testing"
	"time"
)

func TestNotesService(t *testing.T) {
	e := newEnv(t)
	got := 0
	e.s.Subscribe(func(ev Event) {
		if ev.Kind == EvNotes {
			got++
		}
	})
	a, err := e.s.NewNote("  Plan ", "week")
	if err != nil || a.Title != "Plan" || got != 1 {
		t.Fatalf("new: %+v %v (%d events)", a, err, got)
	}
	e.now = e.now.Add(time.Minute)
	b, _ := e.s.NewNote("", "Idea")
	e.now = e.now.Add(time.Minute)
	// Saving it unchanged doesn't move it up the list.
	if err := e.s.SaveNote(a.ID, "Plan", "week"); err != nil || got != 2 {
		t.Fatalf("unchanged: %v (%d events)", err, got)
	}
	if ns, _ := e.s.Notes(""); ns[0].ID != b.ID {
		t.Fatal("newest change first")
	}
	if err := e.s.SaveNote(a.ID, "Plan", "week and weekend"); err != nil {
		t.Fatal(err)
	}
	ns, _ := e.s.Notes("")
	if ns[0].ID != a.ID || !ns[0].UpdatedAt.Equal(e.now) || ns[0].Body != "week and weekend" {
		t.Fatalf("after an edit: %+v", ns[0])
	}
	// Pinning keeps the time.
	e.now = e.now.Add(time.Minute)
	if err := e.s.PinNote(b.ID, true); err != nil {
		t.Fatal(err)
	}
	if ns, _ := e.s.Notes(""); ns[0].ID != b.ID || !ns[0].Pinned || ns[0].UpdatedAt.Equal(e.now) {
		t.Fatalf("pinned: %+v", ns[0])
	}
	// Trash and back; deleted for good after 30 days, or at once.
	if err := e.s.TrashNote(a.ID); err != nil {
		t.Fatal(err)
	}
	if ns, _ := e.s.Notes(""); len(ns) != 1 {
		t.Fatal("trashed")
	}
	if err := e.s.RestoreNote(a.ID); err != nil {
		t.Fatal(err)
	}
	e.s.TrashNote(a.ID)
	e.now = e.now.AddDate(0, 0, noteTrashDays+1)
	e.s.purgeOldNotes()
	if _, err := e.s.Note(a.ID); !errors.Is(err, ErrNoNote) {
		t.Fatalf("purged: %v", err)
	}
	if err := e.s.SaveNote(a.ID, "x", "y"); !errors.Is(err, ErrNoNote) {
		t.Fatalf("saving a deleted note: %v", err)
	}
	e.s.TrashNote(b.ID)
	if err := e.s.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	if ns, _ := e.s.TrashedNotes(); len(ns) != 0 {
		t.Fatal("emptied")
	}
}

// Empty notes aren't made, and any found at start-up are deleted.
func TestEmptyNotes(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.NewNote(" ", "\n "); !errors.Is(err, ErrEmptyNote) {
		t.Fatalf("an empty note: %v", err)
	}
	keep, _ := e.s.NewNote("", "x")
	gone, _ := e.s.NewNote("", "y")
	if err := e.s.SaveNote(gone.ID, "", "  "); err != nil {
		t.Fatal(err)
	}
	if dropped, err := e.s.DropIfEmpty(keep.ID); err != nil || dropped {
		t.Fatalf("a note with text stays: %v %v", dropped, err)
	}
	e.s.purgeOldNotes()
	if ns, _ := e.s.Notes(""); len(ns) != 1 || ns[0].ID != keep.ID {
		t.Fatalf("after start-up: %+v", ns)
	}
}
