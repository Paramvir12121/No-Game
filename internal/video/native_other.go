//go:build !windows || !(amd64 || arm64)

package video

import (
	"fmt"
	"path/filepath"
)

// openNative: other systems (and 32-bit Windows) have only GIF.
func openNative(path string, _ Options) (Decoder, error) {
	return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrUnsupported)
}
