//go:build !windows

package video

import (
	"fmt"
	"path/filepath"
)

// openNative: other systems have only GIF (development builds).
func openNative(path string, _, _ int) (Decoder, error) {
	return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrUnsupported)
}
