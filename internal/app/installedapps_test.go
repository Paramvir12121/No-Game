package app

import (
	"testing"

	"nogame/internal/platform"
)

// The installed apps come from the platform (the Fake here).
func TestInstalledApps(t *testing.T) {
	e := newEnv(t)
	e.fake.Apps = []platform.InstalledApp{{Name: "Steam", Exe: "steam.exe"}}
	apps, err := e.s.InstalledApps()
	if err != nil || len(apps) != 1 || apps[0].Exe != "steam.exe" {
		t.Fatalf("%v %v", apps, err)
	}
}
