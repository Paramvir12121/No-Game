// Package backgrounds holds the photos No-Game comes with (NAME.jpg),
// credited in Settings > Attributions; see CREDITS.md. Each has a small
// copy (thumbs/NAME.jpg, 192 px wide) for Settings' recent images, so the
// photo itself needn't be read to show it there.
//
// It is a package of its own, apart from assets (Fyne's resources), so
// the core that the phone app shares (internal/app) doesn't pull in Fyne.
package backgrounds

import "embed"

// FS is the photos and their thumbnails.
//
//go:embed *.jpg thumbs/*.jpg
var FS embed.FS
