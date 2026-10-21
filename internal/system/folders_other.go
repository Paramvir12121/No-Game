//go:build !windows

package system

import "os"

func configDir() (string, error) { return os.UserConfigDir() }
func cacheDir() (string, error)  { return os.UserCacheDir() }
