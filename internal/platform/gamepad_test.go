package platform

import (
	"testing"
	"time"
	"unsafe"
)

// The structures are passed to XInputGetState: they must match Win32's.
func TestXInputLayout(t *testing.T) {
	var s xinputState
	var g xinputGamepad // sizes and offsets only: the value isn't used
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"sizeof(XINPUT_STATE)", unsafe.Sizeof(s), 16},
		{"sizeof(XINPUT_GAMEPAD)", unsafe.Sizeof(g), 12},
		{"Gamepad", unsafe.Offsetof(s.Gamepad), 4},
		{"bLeftTrigger", unsafe.Offsetof(g.LeftTrigger), 2},
		{"bRightTrigger", unsafe.Offsetof(g.RightTrigger), 3},
		{"sThumbLX", unsafe.Offsetof(g.ThumbLX), 4},
		{"sThumbLY", unsafe.Offsetof(g.ThumbLY), 6},
		{"sThumbRX", unsafe.Offsetof(g.ThumbRX), 8},
		{"sThumbRY", unsafe.Offsetof(g.ThumbRY), 10},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
}

func TestGamepadHeld(t *testing.T) {
	for _, c := range []struct {
		g    xinputGamepad
		want bool
	}{
		{xinputGamepad{}, false},
		{xinputGamepad{ThumbLX: 3000, ThumbLY: -3000, ThumbRX: -8000, LeftTrigger: 30}, false}, // resting drift
		{xinputGamepad{Buttons: 0x1000}, true},                                                 // A
		{xinputGamepad{RightTrigger: 31}, true},
		{xinputGamepad{ThumbLX: -32768}, true},
		{xinputGamepad{ThumbLX: 6000, ThumbLY: 6000}, true}, // diagonal, past the dead zone together
		{xinputGamepad{ThumbRY: 32767}, true},
	} {
		if got := c.g.held(); got != c.want {
			t.Errorf("%+v held = %v, want %v", c.g, got, c.want)
		}
	}
}

func TestPadPoll(t *testing.T) {
	var p pads
	now := time.Unix(1000, 0)
	state := map[int]xinputState{}
	asked := map[int]int{}
	get := func(i int, s *xinputState) bool {
		asked[i]++
		st, ok := state[i]
		*s = st
		return ok
	}
	if p.poll(now, get) {
		t.Fatal("no controllers: not in use")
	}
	// Empty slots are left alone for a while.
	state[0] = xinputState{PacketNumber: 7}
	if p.poll(now.Add(time.Second), get) || asked[0] != 1 {
		t.Fatalf("empty slot asked again too soon: %v", asked)
	}
	now = now.Add(padRetry)
	if p.poll(now, get) {
		t.Fatal("a controller just found only sets the baseline")
	}
	if p.poll(now.Add(2*time.Second), get) {
		t.Fatal("unchanged and nothing held: not in use")
	}
	state[0] = xinputState{PacketNumber: 9}
	if !p.poll(now.Add(4*time.Second), get) {
		t.Fatal("packet number changed: in use")
	}
	state[0] = xinputState{PacketNumber: 9, Gamepad: xinputGamepad{Buttons: 1}}
	if !p.poll(now.Add(6*time.Second), get) {
		t.Fatal("button held: in use")
	}
	delete(state, 0) // unplugged
	if p.poll(now.Add(8*time.Second), get) || p[0].connected {
		t.Fatal("unplugged: not in use")
	}
}
