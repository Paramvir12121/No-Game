//go:build !windows

package platform

// longPath: short (8.3) names are Windows' only.
func longPath(path string) string { return path }
