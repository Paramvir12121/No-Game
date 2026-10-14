//go:build !windows && !linux && !darwin

package sound

import (
	"errors"
	"io"
)

func openDevice(io.Reader) (Device, error) {
	return nil, errors.New("ambient sounds aren't supported on this system")
}
