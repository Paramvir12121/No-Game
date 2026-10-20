package video

import (
	"fmt"
	"path/filepath"
)

// openNative opens a video with Windows Media Foundation.
func openNative(path string, _, _ int) (Decoder, error) {
	return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrUnsupported)
}
