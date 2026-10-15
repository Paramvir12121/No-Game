# No-Game

A Windows productivity app written in Go. It blocks distracting apps on a schedule or during focus sessions, and includes a Pomodoro timer, tasks with due dates and repeats, scheduled study blocks, automatic work-time recording and a stats dashboard.

The UI is native ([Fyne](https://fyne.io)): no web page, no embedded browser. All data stays in one SQLite file on your computer.

![Dashboard](docs/screenshots/dash.jpg)

## Features

- **App blocking.** Block lists ("Games", "Social & chat", …) are enforced by schedules, Pomodoro focus phases or "Focus now". On the Programs tab, quick-add buttons add game launchers (Steam, Epic Games, Battle.net, EA app, Ubisoft Connect, GOG Galaxy, Riot, Xbox, Roblox, Minecraft…), distracting apps (Discord, Spotify, Telegram, WhatsApp…) and your six most-used apps of the last 30 days (from activity tracking).
- **Website blocking.** Block lists have a **Websites** tab next to Programs: type a site, paste any link (it's shortened to the site) or use the quick-add buttons (YouTube, Reddit, X, Instagram, TikTok…). youtube.com also covers www. and m.youtube.com. Remember to press Save. They are blocked in every browser that follows the Windows proxy setting: Chrome, Edge, Brave, Opera, and Firefox with its default "use system proxy settings". No extension and no admin rights are needed.
  - **How:** while a block with websites is on, No-Game points the Windows per-user proxy setting at a small script it serves on 127.0.0.1. Only the listed sites are sent to No-Game, which refuses them; everything else goes direct (or through the proxy you already had). When the block ends, the setting is removed.
  - **Safe if No-Game stops:** browsers can't reach the script and connect directly, so the internet never breaks.
  - **What you see:** a blocked HTTPS site shows the browser's "This site can't be reached" page, and No-Game shows a notification saying which site was blocked and by what. Blocked visits count in your stats. With the "Notify" action a site opens but you get the notification.
  - **Limits:** a page that is already open may keep working until it is reloaded. A VPN, a browser with its own proxy settings, or a proxy script already set up on the PC (No-Game then says it can't turn website blocking on) get around it.
  - **Actions:** close the app (with its child processes), keep it minimized, or just notify.
  - **Matching:** exact program name, full path, or a `*` pattern. It never uses substring matching, and Windows system processes can't be blocked.
  - **Speed:** detection takes about a second while a block is active. When nothing is blocked, the engine doesn't scan at all.
- **Dashboard.** Frosted-glass panels over your own background image:
  - a Pomodoro panel with Session / Short break / Long break / Repeat steppers, the cycle shown as tomatoes, breaks and a star, and START SESSION. While a session runs, the current tomato or break fills up as a progress bar and Pause / Skip / Stop / +5 replace the start button;
  - a checklist where you write tasks (a preview shows what the text will become: list, due date, estimate, priority, repeat), tick them (they're struck through), track progress (e.g. 6/15) and reset the checkboxes. Grab a task anywhere on its background to reorder it (the pointer becomes a hand; the other tasks make room as you drag and the list scrolls at its edges), fold out steps under a task, filter by Today, Overdue or No date, and pick one task as the current task: the timer records time for it, the running timer shows "Working on: …" and the clock shows it underneath;
  - completing or deleting a task shows an Undo bar for a few seconds instead of asking first; several actions in a row stack up and Undo reverts them all. The bar finds empty space so it doesn't cover your panels;
  - a big clock (12- or 24-hour, three sizes) with the date and the task you're working on, and today's focus, Pomodoros, streak and blocks.
  - a dock of round buttons at the bottom right shows or hides each panel (tasks, timer, today, notes, sounds, clock). Hide everything for a clean screen.
  - drag any panel by its background or the dots that appear on its top edge, or click it and use the arrow keys. Panels never overlap: a dragged panel slides along the others and snaps to their edges. Resize the checklist, timer, today, notes and sounds panels from any of their four corners. A panel that touches the edge you drag gives way like a splitter (down to its own minimum size) and takes the room back when you shrink the other one, so you can make the timer taller and the task list under it follows.
  - positions stick to the nearest window edges, so they survive resizing and restarts. If the window gets too small for your arrangement, the default one is shown until there is room again. The lock button in the dock stops accidental changes; Settings → Appearance → **Reset panel positions** restores the default layout.
  - a notes panel, saved as you type.
  - a sounds panel to mix ambient sounds while you work: rain, thunder, fire, wind, a stream, birds, crickets at night, a café, and white, pink and brown noise. Tap a sound's round button to play or stop it, set its volume with the slider under it, and play several at once; Stop all silences them. Volumes are remembered, but nothing plays by itself when the app starts. All the sounds are free of copyright (public-domain or CC0 recordings; the noises are generated); see `assets/sounds/CREDITS.md`.
- **Backgrounds.** Pick a PNG, JPEG, WebP, GIF or BMP under Settings → Appearance, with the Background button on the dashboard, or by dropping the file onto the window. A copy (scaled down if it's huge) is kept in the data folder. You can darken it for readability and turn the frosted-glass blur on or off.
- **Pomodoro timer.** Focus and short/long breaks with auto-start options, pause, skip, +5 min and interruption reasons. The timer runs in the background, survives sleep and restarts, and turns blocking on during focus.
- **Tasks.** Projects, priorities, Pomodoro estimates, due dates with reminders, steps (a small checklist inside a task, copied to the next one when a repeating task is done), and repeats (daily, weekdays, weekly, every N days). Quick add understands `Read ch.4 #french !2 ~3 tomorrow 9am *weekdays`. On the Tasks page, grab a task to reorder it, as on the dashboard. Dates can also be written as yesterday, next week, in 3 days or in 2 weeks. Wherever a task is needed (the timer, the manual timer, adding time), you type it: an open task with that name is reused, otherwise a new one is created.
- **Schedule.** Weekly blocks shown in a week view, including overnight windows such as 23:00–06:00, date ranges and skip dates. A block can start a focus session automatically, using whatever you're working on.
- **Time recording.** Pomodoro and manual-timer time is logged per task, and you can add time afterwards. The manual timer, Add time and today's log are at the top of the Stats page. Time inside scheduled blocks is tracked separately. Optional foreground-app tracking pauses when you're idle.
- **Stats.** Focus per day against your goal, a 12-month heatmap, an hour × weekday heatmap, breakdowns by project, task and interruption, blocked launches, and productive vs. distracting computer time. Includes period-over-period change, a daily table and CSV export.
- **Protection.**
  - An optional password is needed to pause blocking or quit while blocking. It is stored in plain text on purpose; it adds friction, it isn't security.
  - Pauses are limited by a maximum length and a daily budget.
  - **Strict** blocks can't be paused, edited, quit or uninstalled until they end.
  - A watchdog restarts the app if it's killed from Task Manager.
- **System.** Tray icon with focus controls, start at login, a single instance (launching again shows the window), light/dark theme (JetBrains Mono headings, Inter body text, both bundled), an update check, and an importer for No-Game-Python's `config.json`.

| Tasks | Schedule | Stats |
|---|---|---|
| ![Tasks](docs/screenshots/tasks.jpg) | ![Schedule](docs/screenshots/sched.jpg) | ![Stats](docs/screenshots/stats.jpg) |

## Install

Download `NoGame-<version>-setup.exe` from Releases and run it.

- It installs for your user only (no admin rights), into `%LOCALAPPDATA%\Programs\NoGame`.
- Data lives in `%APPDATA%\NoGame\nogame.db`; logs are in `%LOCALAPPDATA%\NoGame\logs`.

> The executable isn't code-signed yet, so Windows SmartScreen may warn on first run ("More info → Run anyway").

## Build

You need Go 1.26+ and a C compiler, because Fyne uses OpenGL through cgo.

**On Windows:** install [MSYS2](https://www.msys2.org), run `pacman -S mingw-w64-ucrt-x86_64-gcc`, and add `C:\msys64\ucrt64\bin` to `PATH`. Then:

> If the build fails with `build constraints exclude all Go files in …/go-gl/gl/v2.1/gl`, Go couldn't find `gcc` and turned cgo off. Make sure `gcc --version` works in that terminal and set `$env:CGO_ENABLED = "1"`. `build.ps1` sets it for you and checks for gcc.

```powershell
.\build.ps1                 # tests + dist\NoGame.exe
.\build.ps1 -Installer      # also dist\NoGame-0.1.0-setup.exe (needs NSIS's makensis on PATH)
```

**On Linux, cross-compiling for Windows:**

```sh
sudo apt install gcc gcc-mingw-w64-x86-64 libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev libasound2-dev nsis
make test        # vet + race tests
make windows     # dist/NoGame.exe
make installer   # dist/NoGame-0.1.0-setup.exe
make run         # run the app on Linux (development: blocking works via /proc; minimize and tray don't)
```

CI (`.github/workflows/ci.yml`) runs the tests on Linux and Windows and builds the installer. Pushing a `v*` tag publishes a release.

## Layout

```
cmd/nogame/          entry point, flags (--minimized, --watchdog, --uninstall-check), Windows resources
internal/platform/   OS layer: process snapshot, terminate, minimize, foreground app, idle time (Win32 / Linux / fake)
internal/schedule/   when a weekly schedule is active (overnight, DST, date ranges, skip dates)
internal/policy/     merges schedules, focus, "focus now" and overrides into the set of blocked apps
internal/enforcer/   the blocking loop: snapshot → diff → match → act
internal/webblock/   website blocking: local proxy + proxy auto-config script, Windows proxy setting
internal/focus/      Pomodoro state machine (wall-clock based, persisted)
internal/tasks/      quick-add parser, repeat rules
internal/tracker/    foreground-app sampling
internal/stats/      aggregation for the dashboard, CSV export
internal/store/      SQLite (pure Go, modernc.org/sqlite) + migrations
internal/app/        the service the UI talks to: owns the engine goroutines and the rules (strict, password, budgets)
internal/ui/         Fyne UI: pages, tray, custom-drawn charts
internal/sound/      ambient sound mixer (looping Ogg Vorbis, per-sound volume) on the audio device
internal/system/     start at login, single instance, watchdog
internal/importer/   No-Game-Python config import, preset lists
assets/             app icon, fonts (Inter and JetBrains Mono, SIL Open Font License) and ambient sounds (sounds/, with the script that makes them)
build/windows/       NSIS installer
docs/PLAN.md         design and roadmap
```

## Importing from No-Game-Python

Go to Settings → Data → **Import from No-Game-Python…** and pick its `data/config.json` (or `config_backup.json`). This imports:

- schedules, including overnight ones;
- blocked apps, as block lists (schedules with the same apps share one list);
- the override password.
