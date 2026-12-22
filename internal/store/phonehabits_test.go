package store

import (
	"encoding/json"
	"testing"
)

// A phone's habit entries on the computer: kept once for Voxel Study to do,
// dropped once its value says it did them; nothing of Voxel Study's own is
// written, and without Voxel Study's table nothing is kept or made.
func TestTakesPhoneHabits(t *testing.T) {
	s, err := Open(t.TempDir() + "/nogame.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	op := func(seq int64, js string) PhoneHabit { return PhoneHabit{Seq: seq, Op: json.RawMessage(js)} }
	sent := []PhoneHabit{op(1, `{"k":"tap"}`), op(2, `{"k":"tap"}`), op(3, `{`)}
	if doc, err := s.TakePhoneHabits("pixel", sent); err != nil || doc != "" {
		t.Fatalf("without Voxel Study: %q %v", doc, err)
	}
	if ok, _ := s.HasPhoneHabits(); ok {
		t.Fatal("No-Game made Voxel Study's table")
	}
	if err := s.MakePhoneHabits(); err != nil { // as Voxel Study's migrations make them
		t.Fatal(err)
	}
	write := func(doc string) {
		t.Helper()
		if _, err := s.db.Exec(`INSERT INTO vs_kv (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, habitsKey, doc); err != nil {
			t.Fatal(err)
		}
	}
	check := func(device string, seqs ...int64) {
		t.Helper()
		got, err := s.PhoneHabits(device)
		if err != nil || len(got) != len(seqs) {
			t.Fatalf("%s's entries: %+v %v, want %v", device, got, err, seqs)
		}
		for i := range got {
			if got[i].Seq != seqs[i] {
				t.Fatalf("%s's entries: %+v, want %v", device, got, seqs)
			}
		}
	}
	const first = `{"habits":[],"goals":[],"seen":{}}`
	write(first)
	for range 2 {
		if doc, err := s.TakePhoneHabits("pixel", sent); err != nil || doc != first {
			t.Fatalf("%q %v", doc, err)
		}
	}
	s.TakePhoneHabits("tablet", sent[:1])
	check("pixel", 1, 2)
	check("tablet", 1)
	write(`{"seen":{"pixel":1}}`)
	if _, err := s.TakePhoneHabits("pixel", sent); err != nil {
		t.Fatal(err)
	}
	check("pixel", 2)
	check("tablet", 1)
	if doc, _ := s.HabitsDoc(); doc != `{"seen":{"pixel":1}}` {
		t.Fatalf("Voxel Study's value was written: %s", doc)
	}
}
