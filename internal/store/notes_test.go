package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"nogame/internal/model"
)

// The single note of earlier versions becomes the first note; an empty
// one leaves no note behind. The old setting goes either way.
func TestOldNoteMoves(t *testing.T) {
	for _, c := range []struct{ old, want string }{{`"Buy milk\nCall Sam"`, "Buy milk\nCall Sam"}, {`"  "`, ""}} {
		path := filepath.Join(t.TempDir(), "n.db")
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		undoSync(t, s.DB())
		for _, q := range []string{`DELETE FROM schema_version WHERE version >= 13`, `DROP TABLE notes`,
			`DROP TABLE music_playlist_tracks`, `DROP TABLE music_playlists`, `DROP TABLE break_returns`} {
			if _, err := s.DB().Exec(q); err != nil {
				t.Fatal(q, err)
			}
		}
		if err := s.SetKV(oldNoteKey, c.old); err != nil {
			t.Fatal(err)
		}
		s.Close()
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		notes, err := s.Notes("", false)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case c.want == "" && len(notes) != 0:
			t.Errorf("an empty note was kept: %+v", notes)
		case c.want != "" && (len(notes) != 1 || notes[0].Title != "Notes" || notes[0].Body != c.want):
			t.Errorf("moved: %+v", notes)
		}
		if _, ok, _ := s.GetKV(oldNoteKey); ok {
			t.Error("the old setting stays")
		}
		s.Close()
	}
}

func TestNotes(t *testing.T) {
	s := open(t)
	at := func(m int) time.Time { return time.Unix(1_800_000_000+int64(m)*60, 0) }
	add := func(title, body string, m int) model.Note {
		n, err := s.AddNote(model.Note{Title: title, Body: body, CreatedAt: at(m), UpdatedAt: at(m)})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	shop := add("Shopping", "milk, 100% juice", 1)
	idea := add("", "An idea_for later", 2)
	plan := add("Plan", "week", 3)
	names := func(ns []model.Note) (out []string) {
		for _, n := range ns {
			out = append(out, n.Name())
		}
		return out
	}
	got, _ := s.Notes("", false)
	if want := []string{"Plan", "An idea_for later", "Shopping"}; !slices.Equal(names(got), want) {
		t.Fatalf("newest first: %v", names(got))
	}
	shop.Pinned, shop.UpdatedAt = true, at(4)
	if err := s.SaveNote(shop); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Notes("", false); got[0].ID != shop.ID {
		t.Fatal("pinned first")
	}
	// Search: title or text, any case; % and _ are only themselves.
	for q, want := range map[string][]string{"PLAN": {"Plan"}, "milk": {"Shopping"}, "100%": {"Shopping"},
		"a_f": {"An idea_for later"}, "%": {"Shopping"}, "x_y": nil} {
		if got, _ := s.Notes(q, false); !slices.Equal(names(got), want) {
			t.Errorf("search %q: %v", q, names(got))
		}
	}
	// Trash: out of the list, back again, purged once old.
	if err := s.TrashNote(idea.ID, at(10)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Notes("", false); len(got) != 2 {
		t.Fatal("trashed notes aren't listed")
	}
	if got, _ := s.Notes("", true); len(got) != 1 || got[0].ID != idea.ID || !got[0].DeletedAt.Equal(at(10)) {
		t.Fatalf("trash: %+v", got)
	}
	s.TrashNote(plan.ID, at(20))
	if n, err := s.PurgeNotes(at(15)); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, err := s.Note(idea.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("purged for good")
	}
	if err := s.TrashNote(plan.ID, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Note(plan.ID); !got.DeletedAt.IsZero() {
		t.Fatal("restored")
	}
	if err := s.SaveNote(model.Note{ID: 999}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing note: %v", err)
	}
}
