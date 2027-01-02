package syncer

import (
	"bytes"
	"testing"
)

func TestDPAPI(t *testing.T) {
	b, err := seal([]byte("the key"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("the key")) {
		t.Fatal("sealed, it can still be read")
	}
	if got, err := unseal(b); err != nil || string(got) != "the key" {
		t.Fatalf("opened as %q, %v", got, err)
	}
	if _, err := unseal([]byte("the key")); err == nil {
		t.Fatal("what was never sealed was opened")
	}
}
