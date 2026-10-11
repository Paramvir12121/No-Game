package tracker

import (
	"testing"
	"time"

	"nogame/internal/platform"
)

type sink struct{ got map[string]map[string]int }

func (s *sink) AddAppUsage(day string, m map[string]int) error {
	if s.got == nil {
		s.got = map[string]map[string]int{}
	}
	if s.got[day] == nil {
		s.got[day] = map[string]int{}
	}
	for k, v := range m {
		s.got[day][k] += v
	}
	return nil
}

func TestSampling(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "code.exe"}, Path: `C:\Apps\Code.exe`})
	f.Foreground = 5
	s := &sink{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	tr := New(f, s, func() time.Time { return now })

	tr.Sample(2 * time.Second) // disabled: ignored
	tr.Configure(true, 2*time.Minute)
	for i := 0; i < 30; i++ {
		tr.Sample(2 * time.Second)
	}
	f.Idle = 3 * time.Minute // away from keyboard
	tr.Sample(2 * time.Second)
	if tr.Current() != "" {
		t.Fatal("idle should clear current app")
	}
	f.Idle = 0
	f.Foreground = 0 // desktop / unknown
	tr.Sample(2 * time.Second)
	if err := tr.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := s.got["2026-10-06"]["code.exe"]; got != 60 {
		t.Fatalf("code.exe = %d, all %v", got, s.got)
	}
	tr.Flush() // nothing pending: no double count
	if got := s.got["2026-10-06"]["code.exe"]; got != 60 {
		t.Fatalf("double count: %d", got)
	}
}
