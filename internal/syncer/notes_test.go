package syncer

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

// noteRig is a desktop and a phone that notes are written on, the desktop
// with one note both have.
func noteRig(t *testing.T) (r *rig, uid string) {
	r = paired(t)
	if err := r.phone.MakePhoneHabits(); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1000, 0)
	if _, err := r.desk.AddNote(model.Note{Title: "Ideas", Body: "one", Pinned: true, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	if err := r.desk.DB().QueryRow(`SELECT uid FROM notes`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	return r, uid
}

func onDesk(t *testing.T, st *store.Store) string {
	t.Helper()
	ns, err := st.Notes("", false)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		out = append(out, fmt.Sprintf("%s=%s", n.Title, n.Body))
	}
	return strings.Join(out, " | ")
}

func onPhone(t *testing.T, st *store.Store) (shown string, waiting int) {
	t.Helper()
	ns, err := st.ShownNotes()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		out = append(out, fmt.Sprintf("%s=%s", n.Title, n.Body))
		if n.Waiting {
			waiting++
		}
	}
	return strings.Join(out, " | "), waiting
}

func write(t *testing.T, st *store.Store, uid string, was *store.NoteText, title, body string) {
	t.Helper()
	if err := st.WritePhoneNote(uid, was, store.NoteText{Title: title, Body: body}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, r *rig, want string) {
	t.Helper()
	shown, waiting := onPhone(t, r.phone)
	if desk := onDesk(t, r.desk); desk != want || shown != want || waiting != 0 {
		t.Fatalf("desktop %q\nphone   %q (%d waiting)\nwant    %q", desk, shown, waiting, want)
	}
}

func desk(t *testing.T, r *rig, q string, args ...any) {
	t.Helper()
	if _, err := r.desk.DB().Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// A note written on the phone, and one changed there, are on the desktop
// after a sync, once, and the pin and the day it was made stay.
func TestNotesWrittenOnThePhone(t *testing.T) {
	r, uid := noteRig(t)
	write(t, r.phone, "new1", nil, "Bus", "ask about the slope")
	write(t, r.phone, uid, &store.NoteText{Title: "Ideas", Body: "one"}, "Ideas", "one\ntwo")
	if shown, waiting := onPhone(t, r.phone); shown != "Ideas=one\ntwo | Bus=ask about the slope" || waiting != 2 {
		t.Fatalf("before the sync: %q, %d waiting", shown, waiting)
	}
	r.sync(t)
	same(t, r, "Ideas=one\ntwo | Bus=ask about the slope")
	var created int64
	if r.desk.DB().QueryRow(`SELECT created_at FROM notes WHERE uid = ?`, uid).Scan(&created); created != 1000 {
		t.Errorf("made at %d", created)
	}
	r.sync(t)
	same(t, r, "Ideas=one\ntwo | Bus=ask about the slope")
	if name, _ := r.phone.KeptNote(); name != "" {
		t.Errorf("told of %q", name)
	}
}

// Changed on both: the desktop's stays, the phone's is kept beside it.
func TestNotesChangedOnBoth(t *testing.T) {
	r, uid := noteRig(t)
	write(t, r.phone, uid, &store.NoteText{Title: "Ideas", Body: "one"}, "Ideas", "phone")
	desk(t, r, `UPDATE notes SET body = 'desk' WHERE uid = ?`, uid)
	r.sync(t)
	same(t, r, "Ideas=desk | Ideas (from the phone)=phone")
	if name, _ := r.phone.KeptNote(); name != "Ideas" {
		t.Errorf("told of %q", name)
	}
	if name, _ := r.phone.KeptNote(); name != "" {
		t.Errorf("told twice of %q", name)
	}
}

// In the trash, or deleted for good, on the desktop: it stays there, and
// what was written on the phone is kept.
func TestNotesThrownAwayOnTheDesktop(t *testing.T) {
	for _, q := range []string{`UPDATE notes SET deleted_at = 2000 WHERE uid = ?`, `DELETE FROM notes WHERE uid = ?`} {
		r, uid := noteRig(t)
		write(t, r.phone, uid, &store.NoteText{Title: "Ideas", Body: "one"}, "Ideas", "phone")
		desk(t, r, q, uid)
		r.sync(t)
		same(t, r, "Ideas (from the phone)=phone")
	}
}

// The answer never came, and the note was written on: the desktop takes
// the new words for the same note, not another one.
func TestNotesAnswerLost(t *testing.T) {
	r, uid := noteRig(t)
	lost := func() {
		t.Helper()
		all, err := r.phone.PhoneNotes()
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range all {
			if err := r.phone.SendingPhoneNote(n); err != nil {
				t.Fatal(err)
			}
			if _, err := r.desk.TakePhoneNote(n, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := &store.NoteText{Title: "Ideas", Body: "one"}
	write(t, r.phone, "new1", nil, "Bus", "a")
	write(t, r.phone, uid, base, "Ideas", "two")
	lost()
	lost()
	write(t, r.phone, "new1", nil, "Bus", "a b")
	write(t, r.phone, uid, base, "Ideas", "two three")
	r.sync(t)
	same(t, r, "Ideas=two three | Bus=a b")

	// The same, once it was kept beside a changed one.
	base = &store.NoteText{Title: "Ideas", Body: "two three"}
	write(t, r.phone, uid, base, "Ideas", "four")
	desk(t, r, `UPDATE notes SET body = 'desk' WHERE uid = ?`, uid)
	desk(t, r, `DELETE FROM notes WHERE uid = 'new1'`)
	lost()
	write(t, r.phone, uid, base, "Ideas", "four five")
	r.sync(t)
	same(t, r, "Ideas=desk | Ideas (from the phone)=four five")
}

// Written on while it was being sent: it waits for the next sync.
func TestNotesWrittenOnWhileSent(t *testing.T) {
	r, _ := noteRig(t)
	write(t, r.phone, "new1", nil, "Bus", "a")
	all, _ := r.phone.PhoneNotes()
	r.phone.SendingPhoneNote(all[0])
	r.desk.TakePhoneNote(all[0], time.Now())
	write(t, r.phone, "new1", nil, "Bus", "a b")
	if err := r.phone.PhoneNoteTaken(all[0], false); err != nil {
		t.Fatal(err)
	}
	if shown, waiting := onPhone(t, r.phone); shown != "Ideas=one | Bus=a b" || waiting != 1 {
		t.Fatalf("%q, %d waiting", shown, waiting)
	}
	r.sync(t)
	same(t, r, "Ideas=one | Bus=a b")
}

// A note row sent as a plain change by a phone is still not taken.
func TestNoteRowsNotTakenFromThePhone(t *testing.T) {
	r, uid := noteRig(t)
	if _, err := r.phone.DB().Exec(`UPDATE notes SET body = 'x' WHERE uid = ?`, uid); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	if d := onDesk(t, r.desk); d != "Ideas=one" {
		t.Errorf("desktop %q", d)
	}
}
