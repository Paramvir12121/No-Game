package platform

import "time"

// XInput's structures and the logic that turns its readings into "in use".
// Only Windows reads controllers; the rest is here so it can be tested
// anywhere.

// xinputGamepad is XINPUT_GAMEPAD (12 bytes).
type xinputGamepad struct {
	Buttons      uint16
	LeftTrigger  uint8
	RightTrigger uint8
	ThumbLX      int16
	ThumbLY      int16
	ThumbRX      int16
	ThumbRY      int16
}

// xinputState is XINPUT_STATE (16 bytes).
type xinputState struct {
	PacketNumber uint32
	Gamepad      xinputGamepad
}

const (
	xinputMaxPads          = 4    // XUSER_MAX_COUNT
	xinputLeftDeadZone     = 7849 // XINPUT_GAMEPAD_LEFT_THUMB_DEADZONE
	xinputRightDeadZone    = 8689 // XINPUT_GAMEPAD_RIGHT_THUMB_DEADZONE
	xinputTriggerThreshold = 30   // XINPUT_GAMEPAD_TRIGGER_THRESHOLD
	// padRetry is how long an empty slot is left alone: asking XInput about
	// one is far slower than about a connected controller.
	padRetry = 8 * time.Second
)

// held reports whether a button is down, or a trigger or stick is pushed
// past its dead zone.
func (g xinputGamepad) held() bool {
	return g.Buttons != 0 || g.LeftTrigger > xinputTriggerThreshold || g.RightTrigger > xinputTriggerThreshold ||
		pastDeadZone(g.ThumbLX, g.ThumbLY, xinputLeftDeadZone) || pastDeadZone(g.ThumbRX, g.ThumbRY, xinputRightDeadZone)
}

func pastDeadZone(x, y int16, dz int64) bool {
	X, Y := int64(x), int64(y)
	return X*X+Y*Y > dz*dz
}

// pads remembers what each controller slot last reported.
type pads [xinputMaxPads]struct {
	connected bool
	packet    uint32
	retry     time.Time // when to look at an empty slot again
}

// poll reads every slot with get (false: no controller there) and reports
// whether one is in use: its packet number changed since the last poll
// (the state changed in between), or something is held now. A controller
// just found only sets the baseline.
func (p *pads) poll(now time.Time, get func(i int, s *xinputState) bool) bool {
	used := false
	for i := range p {
		pad := &p[i]
		if !pad.connected && now.Before(pad.retry) {
			continue
		}
		var s xinputState
		if !get(i, &s) {
			pad.connected, pad.retry = false, now.Add(padRetry)
			continue
		}
		if pad.connected && s.PacketNumber != pad.packet || s.Gamepad.held() {
			used = true
		}
		pad.connected, pad.packet = true, s.PacketNumber
	}
	return used
}
