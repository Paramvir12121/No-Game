//go:build !windows

package webblock

import "errors"

// NewSystemProxy returns the system proxy setter for this OS. Website
// blocking changes the Windows proxy setting; elsewhere (development) it
// reports that it isn't supported, and the local proxy can still be
// pointed at by hand.
func NewSystemProxy() SystemProxy { return unsupported{} }

// ErrUnsupported is returned where the system proxy can't be set.
var ErrUnsupported = errors.New("website blocking works on Windows")

type unsupported struct{}

func (unsupported) Install(string) (Upstream, error) { return Upstream{}, ErrUnsupported }
func (unsupported) Current() (string, error)         { return "", nil }
func (unsupported) Uninstall() error                 { return nil }
