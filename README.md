# No-Game

A Windows productivity app written in Go. It blocks distracting apps on a schedule or during focus sessions, and includes a Pomodoro timer and a count-up Flow timer, daily tasks and to-dos with a history of what got done, scheduled study blocks, automatic work-time recording and a stats dashboard.

The UI is native ([Fyne](https://fyne.io)): no web page, no embedded browser. All data stays in one SQLite file on your computer.

![Dashboard](docs/screenshots/dash.jpg)

## Using it

How No-Game works is in the app, where it is needed: each page has a **?** button (or press **F1**) for its own instructions, and **Settings → Instructions** has them all, with a search and the keyboard shortcuts. A new user is greeted by a short getting-started guide (it can be opened again from there).

| Tasks | Schedule | Stats |
|---|---|---|
| ![Tasks](docs/screenshots/tasks.jpg) | ![Schedule](docs/screenshots/sched.jpg) | ![Stats](docs/screenshots/stats.jpg) |

## Install

Download `NoGame-<version>-setup.exe` from Releases and run it.

- It installs for your user only (no admin rights), into `%LOCALAPPDATA%\Programs\NoGame`.
- Data lives in `%APPDATA%\NoGame\nogame.db` (the folder is asked of Windows, so changing the APPDATA variable doesn't point No-Game at empty data) (with imported music in `music\` and the background in `backgrounds\` next to it); logs are in `%LOCALAPPDATA%\NoGame\logs`. Settings → Tracking & data → **Back up…** saves all of it in one file.
- At start the app tidies its `music\` and `backgrounds\` folders in the background: a song half-copied when it stopped, and songs, covers and backgrounds no longer in use (a file Windows wouldn't delete while it was open), are removed and logged. It only removes files it named itself and that are at least 10 minutes old, never follows links, and leaves the songs alone while the library is empty.

> The executable isn't code-signed yet, so Windows SmartScreen may warn on first run ("More info → Run anyway").

### If No-Game doesn't start

When No-Game can't start (the database can't be opened or updated, the data folder can't be written to, a restore couldn't be finished…), it shows a message box titled "No-Game couldn't start" that says what went wrong and where the log file is (`%LOCALAPPDATA%\NoGame\logs\nogame.log`). Starting it while it already runs just brings its window to the front.

- **The database can't be read at all** (damaged, or something written over it): No-Game asks whether to start with empty data. Yes keeps the old file next to it as `nogame.db.damaged-<date>-<time>` (to try recovering it, or to put back later) and starts afresh; restore a backup then if you have one. No closes No-Game and changes nothing.
- **The database is damaged** or a new version can't update it: restore a backup (Settings → Tracking & data → **Restore…**), or move `nogame.db` (and `nogame.db-wal` and `nogame.db-shm`, if there) out of `%APPDATA%\NoGame` to start with empty data.
- **A restore went wrong:** No-Game keeps the data it replaced in `%APPDATA%\NoGame\before-restore`. Quit No-Game and move the files and folders in it (`nogame.db`, `music`, `backgrounds`) back into `%APPDATA%\NoGame`, replacing the ones there.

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

Both builds pass `-tags accessibility`, which compiles in Fyne's screen-reader support (Windows UI Automation): without the tag, Narrator and NVDA see nothing of the window. Build by hand with it too: `go build -tags accessibility ./cmd/nogame`. Fyne only tells a screen reader about controls outside scroll areas and tabs for now; `docs/fyne-proposal/` proposes the fix to Fyne.

CI (`.github/workflows/ci.yml`) runs the tests on Linux and Windows, staticcheck (both builds) and govulncheck, and builds the installer (through `build.ps1`, so with the tag). Pushing a `v*` tag publishes a release.

## Layout

```
cmd/nogame/          entry point, flags (--minimized, --watchdog, --restart-after, --uninstall-check), the "couldn't start" message, Windows resources
internal/platform/   OS layer: process snapshot, terminate, minimize, foreground app, idle time, game controller input (XInput), full-screen window, browser address bar via UI Automation (Win32 / Linux / fake)
internal/schedule/   when a weekly schedule is active (overnight, DST, date ranges, skip dates)
internal/policy/     merges schedules, focus, "focus now" and overrides into the set of blocked apps
internal/enforcer/   the blocking loop: snapshot → diff → match → act
internal/webblock/   website blocking: local proxy + proxy auto-config script, Windows proxy setting
internal/focus/      the timer: Pomodoro and Flow state machine and break bank (wall-clock based, persisted)
internal/tasks/      quick-add parser, daily task days
internal/tracker/    foreground-app and website sampling
internal/stats/      aggregation for the dashboard, CSV export
internal/store/      SQLite (pure Go, modernc.org/sqlite) + migrations
internal/app/        the service the UI talks to: owns the engine goroutines and the rules (strict, password, budgets)
internal/ui/         Fyne UI: pages, tray, custom-drawn charts
internal/colors/     colour codes, HSL, contrast, a picture's main colour (the accent colour)
internal/video/      background video frames: Windows Media Foundation (MP4, MOV, WMV, WebM), animated GIF in Go
internal/sound/      ambient sound mixer (looping Ogg Vorbis, per-sound volume), music (MP3/Ogg/WAV decoding, resampling, read-ahead) and the timer's synthesized sound cues, on the audio device
internal/music/      the music player's queue: the order of the list it plays from (All songs, Favourites or a playlist), shuffle, repeat
internal/system/     start at login, single instance, watchdog
internal/importer/   No-Game-Python config import, preset lists
assets/             app and tray icons, fonts (Inter, JetBrains Mono, Atkinson Hyperlegible and PT Serif, SIL Open Font License) and ambient sounds (sounds/, with the script that makes them)
build/icon/          the script that draws the icons (Pillow; run `make resources` after it to update the .exe)
build/windows/       NSIS installer
build/make_notices.sh writes THIRD_PARTY_NOTICES.txt (the licences of the libraries compiled in; shipped with the installer)
docs/PLAN.md         design and roadmap
```
