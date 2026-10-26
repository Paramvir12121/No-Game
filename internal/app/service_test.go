package app

import (
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
	"nogame/internal/stats"
	"nogame/internal/store"
)

type notes struct {
	mu  sync.Mutex
	got []string
}

func (n *notes) Notify(title, body string) {
	n.mu.Lock()
	n.got = append(n.got, title+": "+body)
	n.mu.Unlock()
}

type env struct {
	s    *Service
	st   *store.Store
	fake *platform.Fake
	now  time.Time
	n    *notes
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &env{st: st, fake: platform.NewFake(), now: time.Date(2026, 10, 6, 9, 59, 0, 0, time.Local), n: &notes{}}
	e.s, err = New(Options{Store: st, Controller: e.fake, Notifier: e.n, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatal(err)
	}
	relax(t, e.s)
	return e
}

// relax sets the protection as it was before it could be tuned (no
// countdown, no characters to type, no reason, no waits): only the tests
// of those set them. It is a loosening: it is set as a restore would.
func relax(t *testing.T, s *Service) {
	t.Helper()
	set := s.Settings()
	set.ProtectionLevel, set.WaitSec = model.LevelCustom, 0
	set.ChallengeLen, set.RequireReason, set.ProtectLeadMin, set.CoolOffMin, set.StrictCoolOffMin = 0, false, 0, 0, 0
	set.LimitsNextDay = false
	s.setMu.Lock()
	defer s.setMu.Unlock()
	if err := s.applySettings(set); err != nil {
		t.Fatal(err)
	}
}

// unlockFor unlocks a, typing the characters shown, the password set and
// a reason, and returns the token.
func (e *env) unlockFor(t *testing.T, a Action) string {
	t.Helper()
	return unlockService(t, e.s, a)
}

func unlockService(t *testing.T, s *Service, a Action) string {
	t.Helper()
	ch := s.NewChallenge(a)
	if ch.Wait > 0 { // the countdown over, as if waited for
		s.unlock.mu.Lock()
		s.unlock.started = s.unlock.started.Add(-ch.Wait)
		s.unlock.mu.Unlock()
	}
	tok, err := s.Unlock(a, "", ch.Text, s.Settings().Password, "a good enough reason for it")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// run moves the clock on by d as the service does, ticking the timer every
// 30 s on the way (a jump with no ticks reads as sleep).
func (e *env) run(d time.Duration) {
	for d > 0 {
		step := min(d, 30*time.Second)
		e.now, d = e.now.Add(step), d-step
		e.s.timer.Tick()
	}
}

func (e *env) games(t *testing.T) model.BlockList {
	for _, l := range e.s.BlockLists() {
		if l.Name == "Games" {
			return l
		}
	}
	t.Fatal("Games list should be seeded")
	return model.BlockList{}
}

func TestScheduleBlocksAndRecordsTime(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 600, EndMin: 660, BlockListID: g.ID, Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 50, Exe: "steam.exe"}})
	e.s.enf.Tick()
	if !e.fake.Alive(50) {
		t.Fatal("not blocked before the schedule starts")
	}
	e.now = e.now.Add(2 * time.Minute) // 10:01
	e.s.syncSchedules(e.now)
	e.s.enf.Tick()
	if e.fake.Alive(50) {
		t.Fatal("steam should be killed during the schedule")
	}
	if len(e.n.got) < 2 {
		t.Fatalf("expected start + block notifications, got %v", e.n.got)
	}
	for i := 0; i < 60; i++ { // the loop runs every second; minutes will do
		e.now = e.now.Add(time.Minute) // until 11:01, ended at 11:00
		e.s.syncSchedules(e.now)
	}
	r, _ := e.s.Report(e.now, e.now.AddDate(0, 0, 1))
	if r.ScheduledSec[0] != 3540 || r.TotalBlocks != 1 || r.BlocksBySource[0].Name != sc.Title {
		t.Fatalf("scheduled %v blocks %d by source %+v", r.ScheduledSec, r.TotalBlocks, r.BlocksBySource)
	}
}

func TestOverridesPasswordBudgetAndStrict(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	st := e.s.Settings()
	st.Password, st.RequirePassword, st.DailyOverrideBudget = "1234", true, 1
	e.s.SaveSettings(st, "")
	if err := e.s.StartManualFocus(g.ID, 60, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	if !e.s.FrictionOn() || !errors.Is(e.s.CanQuit(""), ErrUnlock) || e.s.CanQuit(e.unlockFor(t, ActQuit)) != nil {
		t.Fatal("password should guard quitting while blocking")
	}
	if err := e.s.PauseAll(10, "nope"); !errors.Is(err, ErrUnlock) {
		t.Fatalf("got %v", err)
	}
	if err := e.s.PauseAll(10, e.unlockFor(t, ActPause)); err != nil {
		t.Fatal(err)
	}
	if !e.s.Policy().Empty() {
		t.Fatal("pause should suspend blocking")
	}
	e.s.ResumeBlocking()
	if e.s.Policy().Empty() {
		t.Fatal("resume should restore blocking")
	}
	src := e.s.Policy().Active[0]
	if err := e.s.RequestOverride(src, 5, e.unlockFor(t, ActPause), ""); !errors.Is(err, ErrBudget) {
		t.Fatalf("budget of 1 used by pause, got %v", err)
	}

	// Strict "focus now": nothing can stop it.
	e.s.StopManualFocus(e.unlockFor(t, ActStopFocus))
	if err := e.s.StartManualFocus(g.ID, 30, model.ActionTerminate, true); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(e.s.CanQuit(e.unlockFor(t, ActQuit)), ErrStrict) || !errors.Is(e.s.StopManualFocus(e.unlockFor(t, ActStopFocus)), ErrStrict) ||
		!errors.Is(e.s.PauseAll(5, e.unlockFor(t, ActPause)), ErrStrict) || !errors.Is(e.s.DeleteBlockList(g.ID, e.unlockFor(t, ActChange)), ErrStrict) {
		t.Fatal("strict block must refuse quit/stop/pause/delete")
	}
	g.Rules = g.Rules[1:]
	if _, err := e.s.SaveBlockList(g, e.unlockFor(t, ActChange)); !errors.Is(err, ErrStrict) {
		t.Fatalf("removing rules from a strict list must fail, got %v", err)
	}
	e.now = e.now.Add(31 * time.Minute)
	e.s.refreshOverrides(e.now)
	if e.s.CanQuit(e.unlockFor(t, ActQuit)) != nil {
		t.Fatal("after the strict block ends quitting works")
	}
}

func TestStrictScheduleCannotBeEdited(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	sc, _ := e.s.SaveSchedule(model.Schedule{Title: "Exam", DaysMask: model.AllDays, StartMin: 9 * 60, EndMin: 11 * 60, BlockListID: g.ID, Enabled: true, Strict: true}, "")
	sc.Enabled = false
	if _, err := e.s.SaveSchedule(sc, ""); !errors.Is(err, ErrStrict) {
		t.Fatalf("got %v", err)
	}
	if err := e.s.DeleteSchedule(sc.ID, ""); !errors.Is(err, ErrStrict) {
		t.Fatalf("got %v", err)
	}
	if err := e.s.RequestOverride(policy.Source{Kind: model.SourceSchedule, ID: sc.ID, Strict: true}, 5, "", ""); !errors.Is(err, ErrStrict) {
		t.Fatalf("got %v", err)
	}
}

func TestFocusBlocksAndTasks(t *testing.T) {
	e := newEnv(t)
	task, err := e.s.QuickAdd("Vocab ~2 *daily")
	if err != nil {
		t.Fatal(err)
	}
	e.s.FocusStart(task.ID)
	if pol := e.s.Policy(); pol.Empty() || pol.Active[0].Kind != model.SourceFocus {
		t.Fatal("focus should block the seeded Games list")
	}
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 7, Exe: "epicgameslauncher.exe"}})
	e.s.enf.Tick()
	if e.fake.Alive(7) {
		t.Fatal("focus should kill games")
	}
	e.run(25 * time.Minute)
	if e.s.Focus().Phase != model.PhaseShortBreak || !e.s.Policy().Empty() {
		t.Fatal("break should not block")
	}
	today, err := e.s.Today()
	if err != nil || today.FocusSec != 1500 || today.Pomodoros != 1 {
		t.Fatalf("today %+v err %v", today, err)
	}
	if err := e.s.CompleteTask(task.ID); err != nil {
		t.Fatal(err)
	}
	// A daily task stays one task: it is done for today only.
	all, _ := e.s.Tasks()
	done, _ := e.s.DailyDone(e.now)
	if len(all) != 1 || all[0].Status != model.TaskTodo || !done[task.ID] {
		t.Fatalf("daily task should be done today and still open: %+v %v", all, done)
	}
}

func TestStopwatchAndCrashRecovery(t *testing.T) {
	e := newEnv(t)
	if err := e.s.StartStopwatch(0); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(90 * time.Second)
	e.s.heartbeat(e.now)
	e.now = e.now.Add(10 * time.Minute) // crash: no stop, no more heartbeats
	e.s.FocusStart(0)
	e.now = e.now.Add(3 * time.Minute)
	e.s.timer.Tick()

	// Restart on the same database.
	s2, err := New(Options{Store: e.st, Controller: e.fake, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := s2.EntriesOn(e.now)
	if len(entries) != 1 || entries[0].Seconds != 90 {
		t.Fatalf("dangling stopwatch should close at its heartbeat: %+v", entries)
	}
	if fs := s2.Focus(); fs.Phase != model.PhaseFocus {
		t.Fatalf("running focus should resume, got %+v", fs)
	}
}

func TestImportPythonAndValidation(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.SaveBlockList(model.BlockList{Name: "x", Rules: []model.BlockRule{{Value: "explorer.exe"}}}, ""); err == nil {
		t.Fatal("system processes must be rejected")
	}
	if _, err := e.s.SaveSchedule(model.Schedule{Title: "x"}, ""); err == nil {
		t.Fatal("schedule without days must be rejected")
	}
	if err := e.s.AddManualEntry(0, e.now.Add(time.Hour), time.Minute); err == nil {
		t.Fatal("future entries must be rejected")
	}
}

func TestLooseningNeedsPasswordWhileBlocking(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	st := e.s.Settings()
	st.Password, st.RequirePassword = "1234", true
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err) // nothing blocking yet: no password needed
	}
	sc, _ := e.s.SaveSchedule(model.Schedule{Title: "Now", DaysMask: model.AllDays, StartMin: 9 * 60, EndMin: 11 * 60, BlockListID: g.ID, Enabled: true}, "")
	sc.Enabled = false
	if _, err := e.s.SaveSchedule(sc, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("disabling an active schedule needs the password, got %v", err)
	}
	if _, err := e.s.SaveSchedule(sc, e.unlockFor(t, ActChange)); err != nil {
		t.Fatal(err)
	}
	sc.Enabled = true
	e.s.SaveSchedule(sc, e.unlockFor(t, ActChange))
	st.RequirePassword = false
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("turning the password off while blocking needs it, got %v", err)
	}
	st.RequirePassword, st.DailyGoalMin = true, 60
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatalf("harmless change should not need the password: %v", err)
	}
	g.Rules = append(g.Rules, model.BlockRule{Value: "extra.exe"})
	if _, err := e.s.SaveBlockList(g, ""); err != nil {
		t.Fatalf("adding rules is always allowed: %v", err)
	}
	g.Rules = g.Rules[:1]
	if _, err := e.s.SaveBlockList(g, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("removing rules from an active list needs the password, got %v", err)
	}
	if err := e.s.DeleteBlockList(g.ID, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("deleting an active list needs the password, got %v", err)
	}
}

func TestStrictActiveReadOnly(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	if on, _ := StrictActive(e.st, e.now); on {
		t.Fatal("nothing strict yet")
	}
	e.s.StartManualFocus(g.ID, 30, model.ActionTerminate, true)
	if on, err := StrictActive(e.st, e.now); err != nil || !on {
		t.Fatalf("strict focus-now should be seen from the database: %v %v", on, err)
	}
	if on, _ := StrictActive(e.st, e.now.Add(31*time.Minute)); on {
		t.Fatal("expired strict block must not count")
	}
	// A strict block about to start counts (within the protected hour).
	if _, err := e.s.SaveSchedule(model.Schedule{Title: "Later", DaysMask: model.AllDays, StartMin: 11 * 60, EndMin: 12 * 60,
		BlockListID: g.ID, Enabled: true, Strict: true}, ""); err != nil {
		t.Fatal(err)
	}
	if on, _ := StrictActive(e.st, e.now.Add(31*time.Minute)); on {
		t.Fatal("protection lead 0 (the test env): 10:30 is too early")
	}
	tune(t, e, func(st *model.Settings) { st.ProtectLeadMin = 60 })
	if on, _ := StrictActive(e.st, e.now.Add(31*time.Minute)); !on {
		t.Fatal("10:30, before an 11:00 strict block: protected")
	}
}

// TestConcurrentUse runs the engine goroutines while the "UI" calls the API.
func TestConcurrentUse(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fake := platform.NewFake()
	s, err := New(Options{Store: st, Controller: fake})
	if err != nil {
		t.Fatal(err)
	}
	var events int
	var mu sync.Mutex
	s.Subscribe(func(Event) { mu.Lock(); events++; mu.Unlock() })
	s.Start()
	g := s.BlockLists()[0]
	deadline := time.Now().Add(1500 * time.Millisecond)
	var wg sync.WaitGroup
	for w := 0; w < 3; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; time.Now().Before(deadline); i++ {
				switch (i + w) % 6 {
				case 0:
					s.FocusStart(-1)
				case 1:
					s.FocusPause()
				case 2:
					s.StartManualFocus(g.ID, 5, model.ActionTerminate, false)
				case 3:
					s.StopManualFocus("")
				case 4:
					fake.Add(platform.FakeProc{Proc: platform.Proc{PID: uint32(1000 + i), Exe: "steam.exe"}})
				case 5:
					s.Today()
				}
				s.Policy()
				time.Sleep(5 * time.Millisecond)
			}
		}(w)
	}
	wg.Wait()
	s.Shutdown()
	mu.Lock()
	defer mu.Unlock()
	if events == 0 {
		t.Fatal("expected events")
	}
}

// A task whose title has quick-add words is found by its title, not made
// again as "prep" due Saturday; otherwise the text is read as quick add,
// where quotes keep words as typed.
func TestResolveTaskByExactTitle(t *testing.T) {
	e := newEnv(t)
	sat, _ := e.s.SaveTask(model.Task{Title: "SAT prep"})
	if id, _ := e.s.ResolveTask("sat PREP"); id != sat.ID {
		t.Fatalf("typing an existing task's title made task %q", e.s.TaskTitle(id))
	}
	id, _ := e.s.ResolveTask(`"Sun cream" tomorrow`)
	if task, _ := e.s.Task(id); task.Title != "Sun cream" || task.DueAt.IsZero() {
		t.Fatalf("quoted title: %+v", task)
	}
	if again, _ := e.s.ResolveTask("Sun cream"); again != id {
		t.Fatal("the quoted task should be found by its title")
	}
}

func TestResolveTaskAndChecklist(t *testing.T) {
	e := newEnv(t)
	id, err := e.s.ResolveTask("  ")
	if err != nil || id != 0 {
		t.Fatalf("empty text → no task, got %d %v", id, err)
	}
	a, _ := e.s.ResolveTask("Speaking tâche 3")
	b, _ := e.s.ResolveTask("speaking TÂCHE 3")
	if a == 0 || a != b {
		t.Fatalf("same title should reuse the open task: %d %d", a, b)
	}
	if e.s.TaskTitle(a) != "Speaking tâche 3" {
		t.Fatalf("title %q", e.s.TaskTitle(a))
	}
	c, _ := e.s.ResolveTask("Anki grammar")
	e.s.CompleteTask(c)
	d, _ := e.s.ResolveTask("Anki grammar")
	if d == c {
		t.Fatal("a done task is not reused; a new one is created")
	}
	// Home: today's daily tasks first, then open to-dos and the ones
	// ticked off today. e.now is a Tuesday.
	gym, _ := e.s.QuickAdd("Gym *tue *thu")
	e.s.QuickAdd("Swim *mon") // not today
	e.s.CompleteTask(gym.ID)
	list, _ := e.s.Checklist()
	var got []string
	for _, it := range list {
		got = append(got, fmt.Sprintf("%s:%v", it.Task.Title, it.Done))
	}
	if strings.Join(got, ",") != "Gym:true,Speaking tâche 3:false,Anki grammar:true,Anki grammar:false" {
		t.Fatalf("checklist %v", got)
	}
}

// A 4×2 lossless WebP (the format many wallpaper sites serve).
const tinyWebP = "UklGRh4AAABXRUJQVlA4TBEAAAAvA0AAAAdQs86Uuf+BiOh/AAA="

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestBackgroundIsCopiedAndCleaned(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	dir := t.TempDir()
	s, err := New(Options{Store: st, Controller: platform.NewFake(), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	noPhotos(t, s)
	src := filepath.Join(t.TempDir(), "Room.PNG") // upper-case extension
	writePNG(t, src, 64, 40)
	if err := s.SetBackground(filepath.Join(dir, "x.txt")); err == nil {
		t.Fatal("non-image files must be rejected")
	}
	bad := filepath.Join(t.TempDir(), "broken.jpg")
	os.WriteFile(bad, []byte("not really a jpeg"), 0o644)
	if err := s.SetBackground(bad); err == nil || s.Settings().BackgroundImage != "" {
		t.Fatalf("an unreadable image must be rejected with a message, got %v", err)
	}
	if err := s.SetBackground(src); err != nil {
		t.Fatal(err)
	}
	first := s.Settings().BackgroundImage
	if !strings.HasPrefix(first, filepath.Join(dir, "backgrounds")) || filepath.Ext(first) != ".jpg" {
		t.Fatalf("background should be a JPEG in the data dir: %s", first)
	}
	os.Remove(src) // original moved away: copy still works

	webp := filepath.Join(t.TempDir(), "cozy room.webp")
	raw, _ := base64.StdEncoding.DecodeString(tinyWebP)
	os.WriteFile(webp, raw, 0o644)
	if err := s.SetBackground(webp); err != nil {
		t.Fatalf("webp: %v", err)
	}
	if _, err := os.Stat(first); err != nil || !slices.Contains(s.Settings().RecentBackgrounds, first) {
		t.Fatal("the previous copy is kept, to pick again")
	}

	// Huge photos are scaled down but still cover a large window.
	big := filepath.Join(t.TempDir(), "big.png")
	writePNG(t, big, 6000, 3000)
	if err := s.SetBackground(big); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(s.Settings().BackgroundImage)
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != 3200 || cfg.Height != 1600 {
		t.Fatalf("scaled to %dx%d (%v), want 3200x1600", cfg.Width, cfg.Height, err)
	}

	if err := s.ClearBackground(); err != nil || s.Settings().BackgroundImage != "" {
		t.Fatal("clear failed")
	}
}

func TestMostUsedApps(t *testing.T) {
	e := newEnv(t)
	day := func(d int) string { return e.now.AddDate(0, 0, -d).Format("2006-01-02") }
	if err := e.st.AddAppUsage(day(0), map[string]int{"code.exe": 100, "discord.exe": 300, "nogame.exe": 900, "explorer.exe": 800}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.AddAppUsage(day(3), map[string]int{"code.exe": 400, "spotify.exe": 50}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.AddAppUsage(day(40), map[string]int{"old.exe": 9999}); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.MostUsedApps(30)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"code.exe", "discord.exe", "spotify.exe"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v (busiest first, no system apps, no No-Game, last 30 days)", got, want)
	}
}

// If saving the timer state fails after a phase was finished, the saved
// state still shows that phase running. Starting the app again must not
// finish it a second time (with 0 s, or as a second time entry).
func TestStaleFocusStateIsNotFinishedTwice(t *testing.T) {
	for _, later := range []time.Duration{time.Hour, 5 * time.Minute} {
		e := newEnv(t)
		e.s.FocusStart(0)
		running := e.s.Focus()
		e.now = e.now.Add(10 * time.Minute)
		if err := e.s.FocusStop("phone", ""); err != nil {
			t.Fatal(err)
		}
		e.st.SetJSON(kvFocusState, running) // the save after Stop failed
		e.now = e.now.Add(later)
		s2, err := New(Options{Store: e.st, Controller: e.fake, Now: func() time.Time { return e.now }})
		if err != nil {
			t.Fatal(err)
		}
		if st := s2.Focus(); st.Active() {
			t.Fatalf("%v: a finished phase must not run again: %+v", later, st)
		}
		day := stats.StartOfDay(e.now)
		fs, _ := e.st.FocusSessionsBetween(day, stats.AddDays(day, 1))
		if len(fs) != 1 || fs[0].ActualSec != 600 || fs[0].InterruptReason != "phone" {
			t.Fatalf("%v: sessions %+v", later, fs)
		}
		if es, _ := e.st.TimeEntriesOverlapping(day, stats.AddDays(day, 1)); len(es) != 1 || es[0].Seconds != 600 {
			t.Fatalf("%v: entries %+v", later, es)
		}
	}
}

// A schedule's time entry ends with its block, or when the computer went
// to sleep, not when the app next looks after waking up.
func TestScheduleEntryEndsAtBlockEndOrSleep(t *testing.T) {
	for _, c := range []struct {
		name  string
		sleep time.Duration // after 10:31
		want  int
	}{
		{"slept past the end", 7*time.Hour + 29*time.Minute, 30 * 60}, // asleep at 10:31
		{"loop late after the end", 0, 59 * 60},                       // awake until 11:00
	} {
		e := newEnv(t)
		g := e.games(t)
		if _, err := e.s.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 600, EndMin: 660, BlockListID: g.ID, Enabled: true}, ""); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.Add(2 * time.Minute) // 10:01
		e.s.syncSchedules(e.now)
		for i := 0; i < 30; i++ {
			e.now = e.now.Add(time.Minute)
			e.s.syncSchedules(e.now)
		}
		if c.sleep > 0 {
			e.now = e.now.Add(c.sleep)
		} else {
			for e.now.Before(time.Date(2026, 10, 6, 10, 58, 30, 0, time.Local)) { // last pass at 10:59
				e.now = e.now.Add(time.Minute)
				e.s.syncSchedules(e.now)
			}
			e.now = e.now.Add(90 * time.Second) // one late pass, after 11:00
		}
		e.s.syncSchedules(e.now)
		r, _ := e.s.Report(stats.StartOfDay(e.now), stats.AddDays(stats.StartOfDay(e.now), 1))
		if r.ScheduledSec[0] != c.want {
			t.Errorf("%s: scheduled %d s, want %d", c.name, r.ScheduledSec[0], c.want)
		}
	}
}

// Deleting the focus list clears Settings' focus list even while a strict
// block is on (the settings guard used to refuse silently), and a new list
// never gets a deleted list's ID.
func TestDeleteFocusListClearsItAndIDsAreNotReused(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	other, err := e.s.SaveBlockList(model.BlockList{Name: "Social", Rules: []model.BlockRule{{Value: "discord.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	extra, err := e.s.SaveBlockList(model.BlockList{Name: "Extra", Rules: []model.BlockRule{{Value: "x.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartManualFocus(other.ID, 60, model.ActionTerminate, true); err != nil { // strict, another list
		t.Fatal(err)
	}
	e.s.FocusStart(0) // focus blocks Games
	if err := e.s.DeleteBlockList(g.ID, ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if id := e.s.Settings().FocusBlockListID; id != 0 {
		t.Fatalf("FocusBlockListID = %d, still the deleted list", id)
	}
	stored, _ := e.st.Settings()
	if stored.FocusBlockListID != 0 {
		t.Fatal("the cleared focus list must be saved")
	}
	if err := e.s.DeleteBlockList(extra.ID, ""); err != nil { // the highest ID
		t.Fatal(err)
	}
	nl, err := e.s.SaveBlockList(model.BlockList{Name: "Homework apps", Rules: []model.BlockRule{{Value: "notion.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if nl.ID == g.ID || nl.ID == extra.ID {
		t.Fatalf("new list got a deleted list's ID %d", nl.ID)
	}
	sc, _ := e.s.SaveSchedule(model.Schedule{Title: "A", DaysMask: model.AllDays, StartMin: 0, EndMin: 1, Enabled: true}, "")
	e.s.DeleteSchedule(sc.ID, "")
	if sc2, _ := e.s.SaveSchedule(model.Schedule{Title: "B", DaysMask: model.AllDays, StartMin: 0, EndMin: 1, Enabled: true}, ""); sc2.ID == sc.ID {
		t.Fatalf("new schedule got a deleted schedule's ID %d", sc.ID)
	}
}

// The daily averages count the days since the user started: saved on
// first run, or for an older database worked out from what it recorded.
func TestAverageSinceFirstUse(t *testing.T) {
	e := newEnv(t)
	if got := e.s.FirstUse(); !got.Equal(e.now.Truncate(time.Second)) {
		t.Fatalf("first use %v, want the first run at %v", got, e.now)
	}
	day := stats.StartOfDay(e.now)
	if err := e.s.AddManualEntry(0, day.Add(8*time.Hour), time.Hour); err != nil {
		t.Fatal(err)
	}
	r, err := e.s.Report(stats.AddDays(day, -364), stats.AddDays(day, 1))
	if err != nil {
		t.Fatal(err)
	}
	if r.AvgDays != 1 || r.AvgFocusPerDay != 3600 {
		t.Errorf("first day: average %d s over %d days, want 3600 over 1", r.AvgFocusPerDay, r.AvgDays)
	}
	e.now = stats.AddDays(e.now, 11)
	r, _ = e.s.Report(stats.AddDays(day, -353), stats.AddDays(day, 12))
	if r.AvgDays != 12 || r.AvgFocusPerDay != 300 {
		t.Errorf("12 days in: average %d s over %d days, want 300 over 12", r.AvgFocusPerDay, r.AvgDays)
	}
	// A range within the time since: all of it.
	r, _ = e.s.Report(stats.AddDays(day, 5), stats.AddDays(day, 12))
	if r.AvgDays != 7 {
		t.Errorf("7 days after starting: over %d days", r.AvgDays)
	}

	// A database from before first use was saved: the earliest record.
	e.st.DeleteKV(kvFirstUse)
	old := stats.AddDays(day, -30).Add(10 * time.Hour)
	e.st.AddSiteUsage(stats.AddDays(day, -40).Format(stats.DayLayout), map[string]int{"example.com": 60})
	e.st.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: old, End: old.Add(time.Hour), Seconds: 3600})
	if got := e.s.FirstUse(); stats.StartOfDay(got) != stats.AddDays(day, -40) {
		t.Fatalf("first use %v, want the day of the earliest website time", got)
	}
	e.st.AddSiteUsage(stats.AddDays(day, -50).Format(stats.DayLayout), map[string]int{"example.com": 60})
	if got := e.s.FirstUse(); stats.StartOfDay(got) != stats.AddDays(day, -40) {
		t.Fatalf("first use moved to %v; it is worked out once", got)
	}
}
