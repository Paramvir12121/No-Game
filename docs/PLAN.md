# No-Game: Build Plan

A Windows productivity app that blocks distracting apps and also gives you a Pomodoro timer, task lists, scheduled focus blocks, work-time tracking and a stats dashboard.

- **Backend:** Go, which replaces the Python/psutil engine from `No-Game-Python`.
- **UI:** Wails v2 with React, Tailwind and Radix. This repo already has that scaffold.

---

## 1. What to take from No-Game-Python

`No-Game-Python` shows that the idea works. Keep the product ideas and rebuild the engine.

| Python piece | What it does | Keep / change in Go |
|---|---|---|
| `core/process_monitor.py` | Lists every process with `psutil.process_iter(['pid','name','exe','cmdline'])` every 5 s | **Change.** Use one Win32 `CreateToolhelp32Snapshot` call. Only examine PIDs that are new since the last snapshot. |
| `core/blocker.py` `_enforce_schedule` | Matches blocked identifiers against `cmdline[0]`, then the process name, then the exe path, all by **substring** | **Change.** Match the exe name exactly (case-insensitive). Add optional full-path and glob rules. |
| `core/blocker.py` actions | `terminate`, plus `minimize` and `notify`, which are stubs that only log | **Keep all three and implement them.** Terminate the whole process tree, minimize through `EnumWindows`/`ShowWindow`, and send real toast notifications. |
| Overrides and password | `set_override(schedule_id, minutes)` with a max duration; a password is needed to stop blocking | **Keep the idea.** Store the password in plain text in the local `settings` table, and store overrides in the DB so they survive a restart. |
| `core/models.py` | Schedules, days of week, blocked apps, exceptions, block events, `UserStats`, `ActiveSession` | **Keep the concepts, simplify the schema** (§9). |
| `Go/` prototype in that repo | Go port that calls `tasklist`, `taskkill` and a PowerShell minimize | **Reuse the config and schedule types and the overnight-window logic.** Replace the shell-outs with direct syscalls. |
| `service.py` tray and background mode | pystray tray icon, `--background` flag | **Keep.** Close-to-tray and start at login. |

### Problems in the Python version to avoid

I found these while reading the code. Each one becomes a test case in the Go version.

1. **Substring matching causes false kills.** The check `app_lower in process_exe` (`core/blocker.py:288`) matches any process whose full path contains the identifier. A short entry such as `code` or `origin` can kill unrelated programs.
2. **Overnight schedules never fire.** The SQL query requires `start_time <= now AND end_time >= now` (`core/database_manager.py:679-680`), so a 22:00–02:00 schedule is never active. The Go prototype handles the time wrap. However, it checks the *current* weekday for the part after midnight, which should belong to the previous day's schedule.
3. **User data is committed to git.** `data/config.json` is tracked in the repo, including `"override_password": 1234`. The Go version keeps all data in `%APPDATA%`, outside the repo. The password stays plain text because the app is local only.
4. **Block stats are inflated.** `record_block_event` runs for every match on every 5 s tick. Under `notify` or `minimize` the process keeps running, so it is counted again on every tick. It also runs even when termination failed.
5. **Sessions are left open after a crash.** `ActiveSession` rows end only on a clean stop. After a crash or power loss they stay `is_active=True`, and their duration is lost.
6. **Shell-outs are slow and flash windows.** The Go prototype runs `tasklist`, `taskkill` and `powershell` as child processes on every tick. Each one takes tens to hundreds of ms and can flash a console window.
7. **Only the parent process is killed.** Launchers such as Steam leave child processes (`steamwebhelper.exe`) running.
8. **Single-instance detection uses port scanning** (`main.py:41`). Wails has a built-in `SingleInstanceLock` for this.
9. **Too much timezone code.** About 150 lines handle Windows timezone conversion. Store UTC timestamps, use the OS local zone, and let Go's `time` package do the rest.

---

## 2. Tech stack

| Concern | Choice | Why |
|---|---|---|
| Desktop shell | **Wails v2** (already set up: `wails.json`, `main.go`) | Native Go↔JS bindings and a small binary. Uses WebView2, which ships with Windows 10 and 11. |
| UI | React 18 + Tailwind + Radix/shadcn (already in `frontend/package.json`) | Already set up. Moving to TypeScript is worth it because Wails generates `.d.ts` files for the Go bindings. |
| UI libraries to add | `react-router`, `zustand` (state), `recharts` (charts), `@fullcalendar/react` (schedule calendar, same as the Python UI), `@dnd-kit` (task ordering), `date-fns` | Small and well-maintained. |
| Win32 | `golang.org/x/sys/windows` (+ `windows/registry`, `windows/svc` later) | Direct syscalls, no cgo. |
| Database | SQLite via **`modernc.org/sqlite`** (pure Go) | No cgo, so cross-compiling from Linux CI to Windows stays simple. |
| Migrations | Embedded `.sql` files plus a `schema_version` table (or `pressly/goose`) | Simple. |
| Notifications | `git.sr.ht/~jackmordaunt/toast` (native WinRT toast, no PowerShell) | Fast. |
| System tray | Spike needed (§12). Wails v2 has no tray API. Options are `fyne.io/systray` or `energye/systray` on a locked OS thread, or Wails v3 if it is stable by then. | |
| Logging | `log/slog` writing to a rotating file in `%LOCALAPPDATA%\NoGame\logs` | Standard library. |

All data lives in `%APPDATA%\NoGame\nogame.db` (`os.UserConfigDir()`), never in the repo.

---

## 3. Architecture

```
┌──────────────────────── Wails process (No-Game.exe) ────────────────────────┐
│  React UI (WebView2)                                                         │
│    Dashboard · Focus · Tasks · Schedules · Block lists · Stats · Settings    │
│        ▲ bound Go methods (Promise)            ▲ runtime.EventsOn(...)       │
├────────┼───────────────────────────────────────┼─────────────────────────────┤
│  app/  (thin Wails façade: validation, DTOs, emits events)                   │
│    │                                                                         │
│    ├─ focus/      Pomodoro state machine (wall-clock based)                  │
│    ├─ tasks/      tasks, projects, recurrence                                │
│    ├─ schedule/   schedule rules → "is active at t?" (pure)                  │
│    ├─ policy/     Resolve(now, schedules, focus, overrides) → Policy (pure)  │
│    ├─ enforcer/   loop: snapshot → diff → match → act → record               │
│    ├─ tracker/    foreground app + idle sampling → usage rows                │
│    ├─ stats/      aggregate queries for dashboard                            │
│    ├─ store/      SQLite repo layer + migrations                             │
│    └─ platform/   interface ProcessController                                │
│         ├─ platform_windows.go  (Toolhelp32, TerminateProcess, EnumWindows)  │
│         └─ platform_fake.go     (tests / Linux dev)                          │
└──────────────────────────────────────────────────────────────────────────────┘
          (Phase 5, optional) enforcer/ moves into a Windows service
          running as LocalSystem; UI talks to it over a named pipe.
```

The core design rule: **`policy`, `schedule`, `focus` and `stats` are pure Go with no Windows imports.** All Windows-specific calls live behind `platform.ProcessController`. That lets 90 % of the logic be unit-tested on Linux CI, and the enforcer can later move into a service without being rewritten.

### Proposed layout

```
No-Game/
  main.go, app.go           (Wails entry + bound façade)
  internal/
    platform/  enforcer/  policy/  schedule/  focus/
    tasks/  tracker/  stats/  store/ (migrations/*.sql)  notify/  autostart/
  frontend/src/
    pages/ components/ stores/ lib/
  docs/PLAN.md
```

---

## 4. Blocking engine (the performance-critical part)

### 4.1 Process detection

The snippet below has been cross-compiled successfully with `GOOS=windows`. Error handling is trimmed.

```go
func Snapshot() ([]Proc, error) {
    h, _ := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
    defer windows.CloseHandle(h)
    var e windows.ProcessEntry32
    e.Size = uint32(unsafe.Sizeof(e))
    var out []Proc
    for err := windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
        out = append(out, Proc{e.ProcessID, e.ParentProcessID,
            strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))})
    }
    return out, nil
}
```

- **One snapshot costs about 1 ms** for a few hundred processes. psutil also reads `cmdline` for every process, which is far more expensive.
- **Diff by PID.** Keep a `map[pid]Proc` from the previous tick and only examine new PIDs. Steady-state work is close to zero.
- **Resolve full paths lazily.** Call `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` + `QueryFullProcessImageName` only for processes whose name already matched a rule that needs a path.
- **Adaptive polling:**
  - No policy active: don't scan at all. Sleep until the next schedule boundary or a focus or override change, using a `time.Timer` on the next transition.
  - Policy active: scan every **1 s**. The Python version used 5 s, which gives a game 5 s to load.
- **Optional later step:** use event-driven detection with WMI `Win32_ProcessStartTrace` or ETW, which needs admin rights. Polling Toolhelp at 1 s is cheap enough that this is not needed for v1.

### 4.2 Matching rules

```go
type Rule struct {
    Kind  RuleKind // ExeName (default) | ExePath | Glob
    Value string   // "steam.exe", `C:\Games\*`, "*launcher*.exe"
}
```

- `ExeName` is an exact, case-insensitive match on the image name, compiled into a `map[string]RuleRef` for O(1) lookup.
- `ExePath` and `Glob` are only checked against new PIDs.
- **Safety list.** Never kill `explorer.exe`, `csrss.exe`, `winlogon.exe`, `svchost.exe`, `dwm.exe`, `No-Game.exe` or anything under `C:\Windows\System32`. Reject such rules in the UI too.

### 4.3 Actions

| Method | Implementation |
|---|---|
| `terminate` | Use the PPID map from the snapshot to collect the process tree. Call `TerminateProcess` on each process, children first. |
| `minimize` | `EnumWindows` → `GetWindowThreadProcessId` == pid && `IsWindowVisible` → `ShowWindow(SW_MINIMIZE)`. Repeat when the window regains focus. |
| `notify` | Show a toast once per PID, with a cooldown per exe. |
| `delay` (new) | Show a "Still want to open X? Wait 30 s" overlay. The app is killed unless the user confirms and then takes an override. This is a softer mode that often works better than a hard block. |

**Dedupe:** record a `block_event` only once per `(pid, process create time)` and only when the action succeeded.

### 4.4 Policy resolution

The policy is a pure function, so it is easy to test:

```go
type Policy struct {
    Rules   map[string]Action   // exe → strongest action
    Sources []Source            // which schedule / focus session caused it
    Until   time.Time           // next time the policy may change
}
func Resolve(now time.Time, sch []Schedule, focus *FocusState, ov []Override) Policy
```

Sources are combined as a union. If several sources block the same app, the strongest action wins: `terminate > delay > minimize > notify`.

1. **Scheduled blocks.** Recurring calendar windows, including overnight ones, with date ranges and exceptions.
2. **Pomodoro focus phases.** Blocking switches on automatically during focus, and optionally during breaks.
3. **Manual "Focus now for N min".**
4. **Overrides** remove a source until a set time. They respect `max_override_minutes`, a daily override budget and the password or strict-mode rules.

Overnight rule: a window `22:00 → 02:00` defined for Tuesday is active from Tue 22:00 to **Wed 02:00**. It is evaluated by asking whether `now` falls in `[day+start, day+end(+24h))` for `day ∈ {today, yesterday}`. Table-driven tests cover the DST transitions.

### 4.5 Tamper resistance, in tiers

Be honest in the UI: **a Windows administrator can always bypass a user-mode blocker.** The tiers raise the effort a user needs to bypass it:

1. **v1:**
   - Starts at login through `HKCU\...\Run`.
   - Closing the window sends the app to the tray.
   - Quitting or stopping during an active block needs the password, or is impossible in **Strict mode**, which has no override until the block ends.
2. **v1.x:** a tiny watchdog that restarts the app if it is killed, plus a "strict" uninstall lock.
3. **Phase 5:** the enforcer runs as a **Windows service** (`golang.org/x/sys/windows/svc`, LocalSystem), which a standard user cannot kill from Task Manager. The UI becomes a client over a named pipe (`github.com/Microsoft/go-winio`). The installer needs admin rights for this. The NSIS script already exists in `build/windows/installer`.

---

## 5. Pomodoro / focus timer

The timer runs in **Go, not in JS.** WebView timers are throttled when the window is hidden or minimized, and the timer must keep running when the UI is closed to the tray.

- **States:** `Idle → Focus → ShortBreak → Focus → … → LongBreak` (long break every N focus phases).
- **Settings:**
  - focus, short-break and long-break lengths (default 25/5/15)
  - number of focus phases before a long break (default 4)
  - auto-start breaks or focus
  - sound
  - whether to block during breaks
  - daily goal (minutes or pomodoros)
- **Wall-clock based.** Store `phase_started_at` and `phase_ends_at`; never decrement a counter. After sleep or hibernate, recompute from `time.Now()`. If the phase ended while the machine slept, cap the credited time at the planned length.
- **Persist after every transition** so a crash or restart resumes the same phase.
- **Events to the UI:**
  - `focus:state` on every transition, carrying `{phase, endsAt, taskId, cycle}`.
  - The UI animates the countdown locally from `endsAt`, so no per-second IPC is needed.
- **Controls:** start, pause/resume (pause time is tracked), skip, stop, "+5 min", and attach or detach a task.
- **Interruptions:** stopping a focus phase early asks for an optional reason ("phone", "got blocked", "meeting"). The reasons are shown on the dashboard.
- **Mini mode:** a small always-on-top window, and the tray tooltip shows the remaining time.

---

## 6. Tasks and scheduled tasks

- **Tasks:**
  - Fields: title, notes, project/tag, priority, estimate (in pomodoros), due date and time, status (`todo/doing/done/archived`), manual sort order.
  - Recurring tasks use a simple RRULE subset (daily, weekdays, weekly on days, every N days). When one is completed, the next occurrence is generated.
- **Views:** Today, Upcoming, Projects, Completed. Quick-add parses the title, e.g. `Read ch.4 #french !2 ~3 tomorrow 9am`.
- **Scheduled tasks are focus blocks.** You can put a task on the calendar for a time slot. When the slot starts:
  - a toast appears ("French study starts now"),
  - optionally the Pomodoro starts automatically with that task attached,
  - optionally a block list is applied for the duration.

  This turns the Python app's "schedules" into **study sessions** rather than only block windows. Plain block-only schedules remain supported.
- **Reminders:** due-time notifications are driven by the same `next transition` timer as the enforcer.

---

## 7. Work-time recording

Three sources write to one `time_entries` table, so all stats come from one place:

| Source | How |
|---|---|
| `pomodoro` | One entry per completed or partial focus phase (actual seconds, task_id). |
| `manual` | A start/stop stopwatch on a task, plus "add time" after the fact. |
| `schedule` | Time spent inside a scheduled focus block, which replaces the Python `ActiveSession`. |

**Activity tracking (optional, on by default and stored only locally):**

- `tracker/` samples the **foreground window's process** every 2 s (`GetForegroundWindow` → `GetWindowThreadProcessId`).
- When idle time exceeds 2 min (`GetLastInputInfo`), samples are dropped and the open focus phase is marked "away".
- Samples are aggregated in memory and written as `app_usage(day, exe, seconds)` once a minute, which keeps writes low.
- Apps can be categorized as productive, neutral or distracting, which powers the "productive vs distracting time" charts.

**Crash safety:** write a heartbeat timestamp for an open entry every 60 s. On startup, close any dangling entry at its last heartbeat. This fixes Python problem #5.

---

## 8. Stats dashboard

All stats are computed with SQL aggregates over `time_entries`, `focus_sessions`, `block_events` and `app_usage`, bucketed by **local day** in Go. Data volumes are small, so no rollup tables are needed at first.

**Dashboard (today):**

- Focus time against the daily goal (progress ring)
- Pomodoros done
- Tasks completed
- Current streak
- Blocks prevented today
- Next scheduled block or task

**Stats page:**

- Focus minutes per day: bar chart with 7, 30 and 90-day ranges, plus a goal line.
- Year heatmap (GitHub-style) of focus minutes, with the current and longest streak.
- Hour-of-day × weekday heatmap showing when you actually focus.
- Time split by project or tag (donut) and per task (estimated vs actual pomodoros).
- Focus completion rate (completed vs interrupted phases) and the top interruption reasons.
- Blocking: attempts per app and per day, and which schedules triggered most.
- App usage: productive vs distracting time per day and top apps.
- Weekly summary card comparing this week with last week (Δ%).
- CSV/JSON export of `time_entries` and `focus_sessions`.

Charts use Recharts. Respect light and dark themes using Tailwind CSS variables.

---

## 9. Data model (SQLite)

```sql
-- apps & block lists
CREATE TABLE apps (id INTEGER PRIMARY KEY, display_name TEXT, exe_name TEXT NOT NULL,
                   exe_path TEXT, category TEXT CHECK(category IN ('productive','neutral','distracting')),
                   icon_png BLOB, UNIQUE(exe_name, exe_path));
CREATE TABLE block_lists (id INTEGER PRIMARY KEY, name TEXT NOT NULL, color TEXT);
CREATE TABLE block_rules (id INTEGER PRIMARY KEY, list_id INTEGER REFERENCES block_lists ON DELETE CASCADE,
                          kind TEXT NOT NULL DEFAULT 'exe_name', value TEXT NOT NULL);

-- schedules (block windows and/or scheduled focus blocks)
CREATE TABLE schedules (id INTEGER PRIMARY KEY, title TEXT, color TEXT,
                        days_mask INTEGER NOT NULL,      -- bit0=Sun … bit6=Sat
                        start_min INTEGER NOT NULL,      -- minutes from local midnight
                        end_min INTEGER NOT NULL,        -- may be < start_min (overnight)
                        valid_from TEXT, valid_until TEXT, -- YYYY-MM-DD, nullable
                        block_list_id INTEGER REFERENCES block_lists, action TEXT DEFAULT 'terminate',
                        task_id INTEGER REFERENCES tasks, auto_start_focus INTEGER DEFAULT 0,
                        strict INTEGER DEFAULT 0, enabled INTEGER DEFAULT 1, priority INTEGER DEFAULT 1);
CREATE TABLE schedule_exceptions (schedule_id INTEGER REFERENCES schedules ON DELETE CASCADE,
                                  date TEXT, PRIMARY KEY(schedule_id, date));
CREATE TABLE overrides (id INTEGER PRIMARY KEY, source TEXT, source_id INTEGER,
                        created_at INTEGER, until_at INTEGER, reason TEXT);

-- tasks
CREATE TABLE projects (id INTEGER PRIMARY KEY, name TEXT, color TEXT, archived INTEGER DEFAULT 0);
CREATE TABLE tasks (id INTEGER PRIMARY KEY, project_id INTEGER REFERENCES projects, title TEXT NOT NULL,
                    notes TEXT, priority INTEGER DEFAULT 0, estimate_pomos INTEGER, due_at INTEGER,
                    status TEXT DEFAULT 'todo', sort_order REAL, recurrence TEXT,
                    created_at INTEGER, completed_at INTEGER);

-- time
CREATE TABLE focus_sessions (id INTEGER PRIMARY KEY, task_id INTEGER REFERENCES tasks,
                             kind TEXT,  -- focus|short_break|long_break
                             planned_sec INTEGER, started_at INTEGER, ended_at INTEGER,
                             actual_sec INTEGER, paused_sec INTEGER DEFAULT 0,
                             completed INTEGER, interrupt_reason TEXT, heartbeat_at INTEGER);
CREATE TABLE time_entries (id INTEGER PRIMARY KEY, task_id INTEGER REFERENCES tasks,
                           source TEXT, source_id INTEGER, start_at INTEGER, end_at INTEGER,
                           heartbeat_at INTEGER);
CREATE INDEX time_entries_start ON time_entries(start_at);

-- telemetry (local only)
CREATE TABLE block_events (id INTEGER PRIMARY KEY, at INTEGER, exe TEXT, pid INTEGER,
                           proc_created_at INTEGER, action TEXT, source TEXT, source_id INTEGER,
                           ok INTEGER, UNIQUE(pid, proc_created_at, action));
CREATE TABLE app_usage (day TEXT, exe TEXT, seconds INTEGER, PRIMARY KEY(day, exe));

CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT);  -- JSON values
```

- All timestamps are **UTC unix seconds**. Days are bucketed in Go using `time.Local`.
- Enable `PRAGMA journal_mode=WAL; foreign_keys=ON;`.
- Provide an **importer** for the Python `data/config.json` and `nogame.db` schedules. The blocked-app lists there, such as Steam, Epic and Battle.net, become a default "Games" block list.

---

## 10. UI pages

1. **Dashboard:**
   - today's KPIs
   - Pomodoro widget
   - today's tasks
   - next scheduled block
   - "Focus now" button
2. **Focus:**
   - large timer
   - attached task
   - cycle dots
   - which block list is active
   - session log for today
3. **Tasks:** list or board, project sidebar, quick-add, drag to reorder.
4. **Schedule:** a FullCalendar week view. Drag to create a block, then pick a block list, action, task, auto-start and strict mode.
5. **Block lists:**
   - pick from running processes (live list from `ListProcesses()`), from installed apps (Start Menu shortcuts) or by browsing for an exe
   - preset lists: games, social, video
6. **Stats:** charts from §8.
7. **Settings:**
   - Pomodoro lengths
   - goals
   - password and strict mode
   - autostart
   - activity-tracking toggle
   - theme
   - data export and import
   - "import from No-Game-Python"

### Wails bindings (Go → JS)

```go
// app.go (sketch)
func (a *App) GetDashboard() (DashboardDTO, error)
func (a *App) FocusStart(taskID *int64) error;  FocusPause() error;  FocusSkip() error;  FocusStop(reason string) error
func (a *App) ListTasks(f TaskFilter) ([]Task, error); SaveTask(t Task) (Task, error); CompleteTask(id int64) error
func (a *App) ListSchedules() ([]Schedule, error); SaveSchedule(s Schedule) (Schedule, error)
func (a *App) ListBlockLists() ([]BlockList, error); SaveBlockList(b BlockList) error
func (a *App) ListRunningApps() ([]RunningApp, error)
func (a *App) RequestOverride(src Source, minutes int, password string) error
func (a *App) GetStats(r Range) (StatsDTO, error)
// events: "focus:state", "policy:changed", "block:event", "task:due"
```

---

## 11. Performance budget and testing

### Budget

| Metric | Target | How |
|---|---|---|
| Idle CPU, no block active | ≈ 0 % | No scanning, only a timer to the next transition |
| CPU while a block is active | < 0.5 % of one core | Snapshot at 1 s with a PID diff |
| Time from launch to kill | ≤ 1 s | Poll interval |
| Go-side memory | < 30 MB | (WebView2 adds roughly 60–100 MB while the window is open. Close to tray and free the webview.) |
| Startup | < 1 s to tray | Lazy-load the stats queries |

### Testing

- **Unit tests (Linux CI):**
  - `schedule` (overnight, DST, exceptions, date ranges)
  - `policy` (merge and priority, overrides, strict)
  - `focus` (state machine with an injected clock, sleep/resume)
  - `stats` (bucketing across midnight)
  - `enforcer` against `platform_fake`
- **Windows integration tests (`windows-latest` GitHub runner):** start `notepad.exe`, put it on a block list, and assert it is killed within 2 s. Also check the minimize path.
- **Benchmarks:** `BenchmarkSnapshot` and `BenchmarkTickNoChange` on Windows, to keep the budget above honest.
- **Frontend:** Vitest for stores and utilities. Playwright smoke tests against `wails dev`'s browser server (`localhost:34115`).

---

## 12. Roadmap

Each phase ends with something usable.

### Phase 0: Foundations
- Add TypeScript, a router, zustand and an app shell with sidebar navigation. Remove the `Greet` template.
- Add `store/` with migrations, `settings`, and `slog` file logging.
- Add `SingleInstanceLock` and close-to-tray.
- **Tray spike:** make `fyne.io/systray` or `energye/systray` work alongside the Wails v2 window loop on Windows. If that is painful, decide now whether to move to Wails v3.
- CI: `go test ./...` on Linux, plus `wails build` and the integration tests on `windows-latest`.

**Done when:** the app starts minimized in the tray, the DB is created in `%APPDATA%`, and CI is green.

### Phase 1: Blocking engine (port of No-Game-Python)
- `platform_windows.go`:
  - snapshot
  - image path
  - terminate the process tree
  - minimize
  - foreground PID and idle time
- `schedule`, `policy` and `enforcer`, with adaptive polling and dedupe.
- Block lists UI with a running-process picker, and the schedule calendar UI.
- Toast notifications, password-protected overrides and strict mode.
- Importer for the Python config and DB.

**Done when:** a Steam/Roblox schedule from the Python config blocks within 1 s, overnight schedules work, and every problem in §1 has a test.

### Phase 2: Pomodoro and tasks
- `focus` state machine, Focus page, mini window and tray countdown.
- Blocking during focus phases.
- Tasks CRUD, projects, quick-add, recurrence, and linking a task to the timer.

**Done when:** a full 4-cycle Pomodoro survives a sleep/resume and an app restart, and focus blocking applies automatically.

### Phase 3: Time recording and scheduled tasks
- `time_entries` from all three sources, with heartbeats and crash recovery.
- Scheduled focus blocks that auto-start focus with a task and apply a block list. Due-date reminders.
- Optional foreground activity `tracker` and app categories.

**Done when:** the hours recorded per task match the real hours spent over a test day.

### Phase 4: Stats dashboard
- Stats queries and DTOs, the Dashboard and Stats pages (§8), and CSV export.

**Done when:** all charts render from real data and handle empty, single-day and 1-year datasets.

### Phase 5: Hardening and distribution
- Autostart in the registry, a watchdog, and optionally the **Windows service** enforcer with named-pipe IPC.
- NSIS installer (`wails build -nsis`), app icon and versioning.
- Code signing: an unsigned exe that kills processes will trigger SmartScreen and some antivirus tools, so budget for a certificate, or document how to allow it.
- Auto-update by checking GitHub Releases.

**Done when:** a non-admin user cannot quit the app or the service during a strict block, and the installer and updater work on a clean Windows 11 VM.

### Later ideas
- Website blocking: a hosts file or a local DNS proxy, which needs admin; or a browser extension that talks to the app.
- Calendar sync (ICS import).
- Focus sounds.
- Achievements.
- A cloud backup that the user opts into.

---

## 13. Risks and decisions to make early

| Risk / decision | Recommendation |
|---|---|
| Wails v2 has no tray | Spike in Phase 0. Choose a systray library or Wails v3 before building the UI further. |
| Antivirus / SmartScreen flags the process killer | Code signing, a clear app description, and no obfuscation. Never inject into other processes. |
| User is an admin and can bypass everything | Accept it. Offer the service plus strict mode as "friction", not "security". |
| Game anti-cheat or elevated processes refuse `TerminateProcess` from a non-elevated app | Detect `ERROR_ACCESS_DENIED`, fall back to minimize and notify, and show it in the UI. The Phase 5 service (LocalSystem) fixes this. |
| Activity tracking feels invasive | Local only, clearly toggleable, with a "delete history" option. |
| Python and Go configs diverge | One-time importer; the Go DB is the source of truth from then on. |
