//go:build !windows && !linux

package platform

import "time"

type other struct{}

// New returns a controller that does nothing on unsupported platforms.
func New() Controller { return other{} }

func osFolders() folders { return folders{} }

func (other) Snapshot() ([]Proc, error)            { return nil, ErrUnsupported }
func (other) ImagePath(uint32) (string, error)     { return "", ErrUnsupported }
func (other) CreateTime(uint32) (time.Time, error) { return time.Time{}, ErrUnsupported }
func (other) Terminate(uint32) error               { return ErrUnsupported }
func (other) Minimize(uint32) (int, error)         { return 0, ErrUnsupported }
func (other) ForegroundPID() uint32                { return 0 }
func (other) IdleTime() time.Duration              { return 0 }
func (other) GamepadInput() bool                   { return false }
func (other) FullScreen() bool                     { return false }
func (other) OnBattery() bool                      { return false }
func (other) ReduceMotion() bool                   { return false }
func (other) ScreenRoom() (int, int, bool)         { return 0, 0, false }
func (other) Beep()                                {}
