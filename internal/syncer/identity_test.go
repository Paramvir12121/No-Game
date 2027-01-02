package syncer

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"nogame/internal/store"
)

// The key is sealed in the database once Voxel Study has said that it can
// read it so, and is the same key after. One sealed elsewhere is said to
// be, and only pairing makes another.
func TestIdentitySealed(t *testing.T) {
	wasSeal, wasOpen := seal, unseal
	t.Cleanup(func() { seal, unseal = wasSeal, wasOpen })
	turn := func(b []byte) []byte {
		out := make([]byte, len(b))
		for i, c := range b {
			out[i] = c ^ 0x55
		}
		return out
	}
	seal = func(b []byte) ([]byte, error) { return turn(b), nil }
	unseal = func(b []byte) ([]byte, error) { return turn(b), nil }

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	raw := func() (s savedIdentity) {
		t.Helper()
		v, _, _ := st.GetKV(kvIdentity)
		if err := json.Unmarshal([]byte(v), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	load := func() string {
		t.Helper()
		id, err := LoadIdentity(st)
		if err != nil {
			t.Fatal(err)
		}
		return id.Fingerprint
	}
	first := load()
	if s := raw(); !strings.Contains(s.Key, "PRIVATE KEY") || s.Sealed != "" {
		t.Fatalf("sealed though Voxel Study can't read it: %+v", s)
	}
	if v, _, _ := st.GetKV(kvSealedNoGame); v != "1" {
		t.Fatal("No-Game hasn't said that it can read it sealed")
	}
	st.SetKV(kvSealedVoxel, "1")
	for range 2 {
		if fp := load(); fp != first {
			t.Fatalf("another identity: %s, was %s", fp, first)
		}
		if s := raw(); s.Key != "" || s.Sealed == "" {
			t.Fatalf("not sealed: %+v", s)
		}
	}

	unseal = func([]byte) ([]byte, error) { return nil, errors.New("another user's") }
	if _, err := LoadIdentity(st); !errors.Is(err, ErrSealedElsewhere) {
		t.Fatalf("opened elsewhere: %v", err)
	}
	if raw().Sealed == "" {
		t.Fatal("it was replaced without being asked")
	}
	id, err := RenewIdentity(st)
	if err != nil || id.Fingerprint == first {
		t.Fatalf("made anew: %v, %v", id.Fingerprint, err)
	}
}
