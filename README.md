# No-Game

A Windows productivity app written in Go. It blocks distracting apps on a schedule or during focus sessions, and includes a Pomodoro timer and a count-up Flow timer, daily tasks and to-dos with a history of what got done, scheduled study blocks, automatic work-time recording and a stats dashboard.

The UI is native ([Fyne](https://fyne.io)): no web page, no embedded browser. All data stays in one SQLite file on your computer.

![Dashboard](docs/screenshots/dash.jpg)

## Features

- **App blocking.** Block lists ("Games", "Social & chat", …) are enforced by schedules, Pomodoro focus phases or "Focus now". On the Programs tab, quick-add buttons add game launchers (Steam, Epic Games, Battle.net, EA app, Ubisoft Connect, GOG Galaxy, Riot, Xbox, Roblox, Minecraft…), distracting apps (Discord, Spotify, Telegram, WhatsApp…) and your six most-used apps of the last 30 days (from activity tracking).
- **Website blocking.** Block lists have a **Websites** tab next to Programs: type a site, paste any link (it's shortened to the site) or use the quick-add buttons (YouTube, Reddit, X, Instagram, TikTok…). youtube.com also covers www. and m.youtube.com. Remember to press Save. They are blocked in every browser that follows the Windows proxy setting: Chrome, Edge, Brave, Opera, and Firefox with its default "use system proxy settings". No extension and no admin rights are needed.
  - **How:** while a block with websites is on, No-Game points the Windows per-user proxy setting at a small script it serves on 127.0.0.1. Only the listed sites are sent to No-Game, which refuses them; everything else goes direct, or through the proxy you already had, keeping its bypass list (intranet sites) and SOCKS entries. The local proxy only handles the listed sites, and serves its script only to this PC. When the block ends, the setting is removed; uninstalling or updating removes it too.
  - **Safe if No-Game stops:** browsers can't reach the script and connect directly, so the internet never breaks.
  - **What you see:** a blocked HTTPS site shows the browser's "This site can't be reached" page, and No-Game shows a notification saying which site was blocked and by what. Blocked visits count in your stats. With the "Notify" action a site opens but you get the notification.
  - **Limits:** a page that is already open may keep working until it is reloaded. A VPN, a browser with its own proxy settings, or a proxy script already set up on the PC (No-Game then says it can't turn website blocking on) get around it, and so does typing a site's IP address.
  - **Actions:** close the app (with its child processes), keep it minimized, or just notify.
  - **Matching:** exact program name, full path, or a `*` pattern; a folder pattern like `C:\Games\*` covers its subfolders too, and patterns so broad they would catch everyday programs are refused. It never uses substring matching. Windows system processes can't be blocked: they are recognised by where they live (the Windows folder), not by name, so a game renamed to look like one is still blocked.
  - **Rules that can't work:** a full path with `*` or `?` is added as a pattern (a full path is matched exactly), and quotes from Explorer's "Copy as path" are dropped. A rule that is accepted but can't block anything is still saved, with a warning under it saying why and a warning sign by its list: a program that lives in the Windows folder (notepad.exe, cmd.exe, mspaint.exe…; only a copy that runs from elsewhere is caught), a program name without .exe, a full path without its drive or naming a folder, or a pattern that only covers the Windows folder.
  - **Speed:** detection takes about a second while a block is active. When nothing is blocked, the engine doesn't scan at all.
- **Dashboard.** Frosted-glass panels over your own background image or video:
  - a timer panel with two tabs, **Pomodoro** and **Flow** (switched while the timer is idle). Pomodoro has Session / Short break / Long break / Repeat steppers, the cycle shown as tomatoes, breaks and a star, and START SESSION. While a session runs, the current tomato or break fills up as a progress bar and Pause / Skip / Stop / +5 replace the start button. Flow has Long break / Long break after / 1 min break per / Breaks after steppers, a bar filling toward the long break with the break time saved up, and START FLOW; while it runs the time counts up with the break time earned under it, and Pause / Break / Long / Stop replace the start button (Pause / Focus / Stop during a break);
  - a simple task list: today's daily tasks and your to-dos, each just a tick box, its title and, for a to-do with a due date, how many days are left ("3 days left", "Due today", "2 days late"). Type a task in the "Create new task" field below the list and press Enter, tick it (it's struck through) and follow your progress (e.g. 6/15). Grab a task anywhere on its background to reorder it (the pointer becomes a hand; the other tasks make room as you drag and the list scrolls at its edges), and pick one task as the current task: the timer records time for it, the running timer shows "Working on: …" and the clock shows it underneath. Details are edited on the Tasks page;
  - completing or deleting a task shows an Undo bar for about 8 seconds (until you change page) instead of asking first; a task being deleted is hidden everywhere meanwhile; several actions in a row stack up and Undo reverts them all. The bar finds empty space so it doesn't cover your panels;
  - a big clock (12- or 24-hour, three sizes) with the date and the task you're working on, and today's focus, Pomodoros, streak and blocks.
  - round buttons at the bottom show or hide each panel: clock, sounds and music on the left, tasks, timer, today and notes on the right. Hide everything for a clean screen.
  - the button in the bottom-right corner (or **F11**) makes the window full screen, with no title bar or taskbar; the same button, F11 or **Esc** goes back to a window, even while you type in a field. The app remembers it and starts the same way next time. In a short window (e.g. 1280×720) with every panel shown, the clock moves to the bottom between the two columns so everything fits.
  - drag any panel by its background or the dots that appear on its top edge, or click it and use the arrow keys. Panels never overlap: a dragged panel slides along the others and snaps to their edges. Resize the task list, timer, today, notes and sounds panels from any of their four corners. A panel that touches the edge you drag gives way like a splitter (down to its own minimum size) and takes the room back when you shrink the other one, so you can make the timer taller and the task list under it follows.
  - positions stick to the nearest window edges, so they survive resizing, full screen and restarts. Panels that touch (snapped side by side or stacked) stick to the same edges, so they move as one group and don't drift apart or collide when the window size changes. If the window gets too small for your arrangement, the default one is shown until there is room again. The lock button in the dock stops accidental changes; Settings → Appearance → **Reset panel positions** restores the default layout.
  - a notes panel, saved as you type.
  - a sounds panel to mix ambient sounds while you work: rain, thunder, fire, wind, a stream, birds, crickets at night, a café, and white, pink and brown noise. Tap a sound's round button to play or stop it, set its volume with the slider under it, and play several at once; Stop all silences them. Volumes are remembered, but nothing plays by itself when the app starts. All the sounds are free of copyright (public-domain or CC0 recordings; the noises are generated); see `assets/sounds/CREDITS.md`.
  - a music player in the row of dock buttons at the bottom: the song's cover, title, artist and album; shuffle, previous, play/pause, next and repeat (off, all, or one song, marked "1"); a star for favourites, the speaker (mute) and volume; and the song list. Previous restarts a song after its first 3 seconds. On a narrow window the player drops the volume slider (the speaker then opens one, with a mute button), then shuffle and repeat, then the song's name. Mute shows the same either way: the speaker shows muted when the volume is turned down to 0 as well, and tapping it then brings back the last volume you set (or 60%).
    - **Adding music:** drop music files or whole folders onto the window (any page), or use **Add songs…** / **Add a folder…** in the song list. MP3, Ogg Vorbis and WAV play; M4A, FLAC, Opus and other kinds are named and said to need converting to MP3 or Ogg Vorbis first, wherever they come from (a drop, **Add songs…**, which lists them too, or a folder). The kind is told from the file's contents as well as its name, so an `.ogg` file holding Opus or FLAC says so instead of failing vaguely. Each song is copied into the data folder (`music\`), so it plays on when you move or delete the original, and the same song isn't added twice. Title, artist, album and cover come from the file's tags, or the file name. Several songs are added at once (a notice counts them: "Adding songs… 4 of 12"), and an album keeps its order. Songs are evened out in loudness, and switching songs crossfades briefly.
    - **The song list** plays a song when you click it, puts songs in any order by dragging them (as on the Tasks page; the player follows that order), stars or removes songs (removing deletes No-Game's copy, never your file), and has Shuffle, Repeat and **Play favourites only**.
    - **With the timer** (Settings → Pomodoro → **Play music with the timer**, off by default): the timer plays and pauses the music **only while focusing**, **while focusing and on breaks**, or **all the time** (starting the timer starts it, and it plays on whether the timer runs or not). It acts as sessions and breaks start and end and as you pause, resume or stop the timer; in between you can still play or pause the music yourself. A session already running when the app starts doesn't start the music by itself.
    - **Under the timer's sounds** the music dips to a fifth of its volume within 30 ms, so each start and end is heard clearly; it stays down through a countdown and its closing chime, then comes back up over 0.6 s.
    - The song, where it was, shuffle, repeat, volume and mute are remembered; music never starts by itself. The tray menu can play, pause and skip songs while the window is closed. No songs are included yet.
- **Pages.** Tasks, Calendar, Block lists, Stats and Settings sit inside a margin, under a header with the page's title, a short description and its buttons. The header stays put while the page scrolls. On Settings and in the block list editor, the Save button turns orange and pulses when there are unsaved changes, and goes back to normal once they're saved (or undone). Leaving with unsaved changes (another page, another list, reopening the window) asks whether to Save, Discard or Cancel, and Settings refuses an out-of-range number, naming the field and its range. Dialogs scroll when they are tall, Enter confirms and Esc cancels, and a form with a mistake (or a wrong password) stays open with what you typed and says what is wrong.
- **Backgrounds.** Pick a PNG, JPEG, WebP, GIF or BMP under Settings → Appearance, with the Background button on the dashboard, or by dropping the file onto the window. A copy (scaled down if it's huge) is kept in the data folder. You can darken it for readability and turn the frosted-glass blur on or off.
  - **Recent images:** the last 6 images you used stay under Settings → Appearance as thumbnails: click one to show it again, × to forget it (its copy is deleted; the one showing is deleted once another replaces it). Use default (the built-in gradient) keeps them, and leaves a video that is showing as it is.
  - **Video:** the background can also be a video, picture only: an MP4, MOV, WMV or WebM that Windows can play (Media Foundation; HEVC and VP9 may need the free extension from the Microsoft Store), or an animated GIF (up to 4096×4096, and small enough to keep all its frames in 256 MB: a longer one plays better as an MP4). Choose it under Settings → Appearance → Video or drop it on the window (a big file asks first: a copy is kept in the data folder, and in backups). The image and the video are both kept; Show picks which one the background is. The video loops, at up to 30 frames a second and no more than 1280×720, under the same darkening and frosted glass, and shows a still of its first frame until it plays.
  - **When the video plays:** a pause button the size of the lock appears right after the music player while the background is a video. It never plays while the window is hidden or another app fills the screen (a game, a film), and, unless you press play, not on battery (Settings → Appearance → Pause the video on battery, on by default) or with Windows' animation effects turned off. Settings → Pomodoro → **Play and pause the background video with the timer** (on by default) works like the music option: **except while focusing** (the default: still during focus, so it doesn't pull your eye, moving on breaks and when idle), **only while focusing**, or **while focusing and on breaks**. In between, the button is yours until the timer's next change.
- **Accent colour.** The UI's colour (violet unless changed) is set under Settings → Appearance → Accent colour, and applies at once. Buttons, highlights, the selected page, the timer and text selection take it, and the frosted panels, dialogs and built-in background a hint of it. Charts keep their own colours (blue focus, orange distractions, green productive), which mean the same whatever the accent.
  - **Choosing:** one of 8 suggested colours (Violet, Indigo, Ocean, Teal, Forest, Amber, Rose, Slate), a colour code typed in (`#0e7c7b`; a short `#0cf` on Enter), any colour from **Custom…** (hue, saturation and lightness bars, the code, and the colour before and after with button text on each), or **Match background**: the main colour of your background image, or of the video's still.
  - **Quick:** a choice shows at once (its swatch, name and code); the UI takes the colour a moment later, once what you touched has answered, and the setting is saved in the background. Only the page you are on is redrawn then; another page takes the colour the first time you open it.
  - **Always readable:** button text turns dark on a light colour (yellow, say), and a colour too dark for dark mode or too pale for light mode is lifted or deepened just enough to stand out from the panels.
- **Pomodoro timer.** Focus and short/long breaks with auto-start options, pause, skip, +5 min and interruption reasons. The timer runs in the background, survives sleep and restarts, and turns blocking on during focus. Time the computer sleeps (or the app is closed) isn't the session's: a session the computer slept in the middle of is paused as it was when it went to sleep, and one slept through (or ending while the app was closed) isn't counted as completed and doesn't start the next one by itself. Picking another task mid-session leaves the time so far with the task it was for.
- **Flow timer.** A stopwatch-style timer for longer, open-ended work: focus counts up from zero and earns break time as it goes, 1 minute of break per 5 of focus (Settings → Flow). It blocks like a Pomodoro session and its time counts as focus everywhere (Calendar, Stats, streak), but not as Pomodoros.
  - **Breaks** can be taken once a session has run 10 minutes. A break lasts as long as the break time saved up, at most 20 minutes (more isn't saved up). Ending a break early with Focus keeps what's left for the next break, and stopping a session keeps what it earned. Break time is lost 12 hours after the session that earned it if it isn't taken; the bar says when.
  - **The long break** (15 minutes) opens after 90 minutes of focus since the last one, over several sessions if need be (focus older than 12 hours stops counting toward it); a soft chime says when it has been earned. What is left of a long break ended early is added to the next one.
  - **A session ends** at 120 minutes; the break it earned (the long one if it's open) starts by itself if breaks start automatically.
  - **Away from the computer**, a running session pauses itself after 15 minutes without keyboard, mouse or game controller input (not while a window is full screen), as from when the input stopped, so the time away earns nothing. Coming back asks whether to count that time after all (reading, thinking) or leave it out; with the window closed, a notification says so instead and the question waits for the window, so nothing pops up over a game.
  - Taking a break needs no password even while blocking (break time is only what focus earned), but stopping a session that blocks does, and while one blocks, settings that make breaks easier to come by need it too. Schedule blocks that start a focus session start a Pomodoro unless Settings → Flow says Flow. The tray can take a break during a Flow session.
  - Sound cues, quiet but clear, so you can follow the timer without looking: a soft chime when the first focus session of a set starts; a tick on each of the last three seconds of a focus session and a brighter chime as it ends; a soft wooden (marimba) sound when a short break ends; and on a long break, a soft chime a minute before the end, then a three-second countdown and a closing sound. Focus cues are bell-like and break cues wooden, so they're told apart by ear. They follow pauses, skips and +5 min, play over any ambient sounds, and are turned on or off (and previewed) in Settings → Pomodoro. Without an audio device, the end of each phase falls back to the system beep.
- **Tasks.** Two kinds, each with its own tab on the Tasks page:
  - **Daily tasks** repeat every day, on weekdays, on weekends or on the days you pick. Each day they start unticked; ticking one counts for that day only. The Tasks page shows how many of the last 7 days each was done.
  - **To-dos** are done once and can have a due date (with a reminder), a priority and steps (a small checklist inside the task).
  - Both can have a Pomodoro estimate and notes. Quick add understands `Read ch.4 !2 ~3 tomorrow 9am` for a to-do and `Stretch *daily` or `Gym *mon *thu` for a daily task (`*weekdays` and `*weekends` work too). Dates can also be written as yesterday, next week, next fri, in 3 days or in 2 weeks; words in "quotes" are kept as typed. Grab a task to reorder it, as on the dashboard.
  - **History** records every task: each daily task as done or not done on each of its days, and each to-do when it is completed or when its due date passes without it. Entries keep the task's name, so deleting a task doesn't erase its history. The History tab shows the last 60 days and Stats charts done against missed per day.
  - Wherever a task is needed (the timer, the manual timer, adding time), you type it: an open task with that name is reused, otherwise a new one is created.
- **Calendar.** One week at a time (previous / Today / next; no month or day view):
  - at the top of each day: the time focused, and a bar of the day's tasks done (green) against not done (orange); days to come say how many tasks are planned;
  - the hours of the day with the time you focused as solid blocks (minutes and task), over your schedule blocks drawn in their own colours, semi-transparent. Only the time the timer ran counts: a paused session shows as two blocks with a gap for the pause. Hovering a focus block shows its times and the tasks ticked off during it;
  - past days keep the blocks they had: deleting or changing a block changes only what is to come (a block counts from when it was made, and an edited one keeps its old times up to the edit). A block skipped with **Skip today** while it was on ends at that moment with a red line; one skipped before it started is gone, and one skipped after it ended stays as it was. Blocks deleted or changed since can't be opened;
  - under the hours, each day's other tasks (those not ticked off during focus time): done, not done (daily tasks you skipped, to-dos past their due day), overdue today, and still to do (to-dos due that day, daily tasks on the days to come). Up to five show; "+N more" lists them all. Click a task to edit it;
  - click an empty hour to schedule a block there (starting that day), or a block to edit it. **Schedule blocks** lists every block (skip today, edit, delete, New block).
- **Schedule blocks.** Weekly blocks that enforce a block list, including overnight windows such as 23:00–06:00, date ranges and skip dates. A block can start a focus session automatically, using whatever you're working on. Its colour comes from two rows of ten swatches (block lists use the same picker). Times can be typed or picked from an hour and minute picker, and dates from a small calendar; a new block starts today. Skipping today a block that is on right now counts as a pause: it needs pauses allowed and uses the daily budget.
- **Time recording.** Pomodoro and manual-timer time is logged per task, and you can add time afterwards (time already recorded is refused, and overlapping time counts once everywhere). The manual timer, Add time and today's log are at the top of the Stats page; time the computer spends asleep isn't counted, by the manual timer or by schedule blocks. Time inside scheduled blocks is tracked separately. Optional foreground-app tracking pauses when you're idle (playing with a game controller or watching something full screen isn't idle).
- **Activity tracking** (everything stays on this PC), in two Settings cards:
  - **App tracking**: the app in the foreground, every 2 seconds, except while you're idle: no keyboard or mouse input for the idle time set (2 minutes by default). Using a game controller (XInput, such as Xbox pads) counts as input, and while the foreground window fills its screen (a full-screen game or video) you're never idle, so gaming with a controller and watching films are counted; the desktop, the lock screen and screen savers don't count as full screen. Lists your 20 most-used apps, two to a row, with their time, their category (Productive, Neutral or Distracting) for Stats, and a button to delete one app's history; "Delete all app history" clears them all.
  - **Website tracking** (below it, and usable on its own): in Chrome, Edge, Brave, Opera, Vivaldi and Firefox the site in the address bar is recorded (only the site, such as youtube.com, never full links), read the way screen readers do: no browser extension and no admin rights. A site's time is part of its browser's time. Search text being typed and the browser's own pages aren't sites; when a window can't be read, no site is recorded.
    - **Private and incognito windows** are skipped (on by default): no site is recorded, and you choose whether the time still counts as browser time. They are recognised by the browser's own marker (Chrome's "Incognito" badge, Edge's "InPrivate", Firefox's "Private Browsing"), in common languages.
    - **Never record** a list of sites (e.g. your bank); subdomains included.
    - **Check a browser window…** saves what the reader sees in a browser window to `browser-check.txt` in the data folder, to confirm it finds the address and spots private windows.
    - Lists your 20 most-visited websites, two to a row, with their time, a category like apps (browser time on a categorised site counts as the site's category, not the browser's; on a site without a category it keeps the browser's), and a button to delete one site's history (subdomains included); "Delete all website history" clears them all. A site without a category of its own has that of its nearest parent site with one, in Stats and in the list (which says "Category from youtube.com"): marking youtube.com covers m.youtube.com and music.youtube.com. A site's own category always wins, and a public suffix like .com or .co.uk is never a parent.
  - Stats shows **Most-visited websites** next to Most-used apps, and the Websites tab of a block list offers your six most-visited sites as quick-add buttons.
- **Stats.** It updates while open. Focus time and, apart from it, **productive time** (apps and websites marked productive): totals, daily averages and best days side by side, and a chart of each per day. A daily average divides by the days in the range since you started using No-Game (never less than one), so a new user's "Year" isn't divided by 365; the tile then says so, e.g. "over the 12 days since you started". Focus per day against your goal, a 12-month heatmap, an hour × weekday heatmap, tasks done and missed per day, breakdowns by task and interruption, blocked launches, and productive vs. distracting computer time. Includes period-over-period change, a daily table and CSV export.
- **Protection.**
  - An optional password is needed to pause blocking or quit while blocking. It is stored in plain text on purpose; it adds friction, it isn't security.
  - The timer's buttons are no way around it: a paused focus session keeps blocking (Pause stops the clock, not the blocking), and stopping or skipping a session that blocks asks for the password.
  - Pauses are limited by a maximum length and a daily budget, and a pause ends with the Focus now or timer session it paused. A running Focus now can't be swapped for a weaker one while the password is needed.
  - Changing something that is blocking right now asks for the password only when the change weakens it. For a schedule block that means turning it off, making it end sooner or no longer cover now, fewer days or less of the day, a date range that ends earlier, a list without all of the old one's programs and websites, a weaker action, strict turned off, or no longer starting a focus session (when focus sessions block). Renaming or recolouring it, ending it later, starting it earlier, more days, a stronger action, a list with more in it, strict on or skip dates still to come don't ask. Removing programs or websites from a list that is blocking asks; adding them, renaming or recolouring it doesn't. The focus list and action in Settings work the same while a focus session blocks, and a running Focus now can always be swapped for a stronger one.
  - Adding today's date to the skip dates of a block that is on isn't done in the editor: it says to use **Skip today**, which counts as a pause.
  - **Strict** blocks can't be paused, weakened, quit or uninstalled until they end; renaming one or making it longer is fine.
  - Restoring a backup (which replaces block lists, schedules and the password) follows the same rules: it is refused during a strict block and asks for the password while blocking, as quitting does.
  - A watchdog restarts the app if it's killed from Task Manager.
- **System.** Tray icon with focus and music controls, start at login, a single instance (launching again shows the window), light/dark theme (JetBrains Mono headings, Inter body text, both bundled), an update check, backup and restore of all data (Settings → Data), and an importer for No-Game-Python's `config.json`.

| Tasks | Schedule | Stats |
|---|---|---|
| ![Tasks](docs/screenshots/tasks.jpg) | ![Schedule](docs/screenshots/sched.jpg) | ![Stats](docs/screenshots/stats.jpg) |

## Install

Download `NoGame-<version>-setup.exe` from Releases and run it.

- It installs for your user only (no admin rights), into `%LOCALAPPDATA%\Programs\NoGame`.
- Data lives in `%APPDATA%\NoGame\nogame.db` (with imported music in `music\` and the background in `backgrounds\` next to it); logs are in `%LOCALAPPDATA%\NoGame\logs`. Settings → Data → **Back up…** saves all of it in one file.
- At start the app tidies its `music\` and `backgrounds\` folders in the background: a song half-copied when it stopped, and songs, covers and backgrounds no longer in use (a file Windows wouldn't delete while it was open), are removed and logged. It only removes files it named itself and that are at least 10 minutes old, never follows links, and leaves the songs alone while the library is empty.

> The executable isn't code-signed yet, so Windows SmartScreen may warn on first run ("More info → Run anyway").

### If No-Game doesn't start

When No-Game can't start (the database can't be opened or updated, the data folder can't be written to, a restore couldn't be finished…), it shows a message box titled "No-Game couldn't start" that says what went wrong and where the log file is (`%LOCALAPPDATA%\NoGame\logs\nogame.log`). Starting it while it already runs just brings its window to the front.

- **The database is damaged** or a new version can't update it: restore a backup (Settings → Data → **Restore…**, see below), or move `nogame.db` (and `nogame.db-wal` and `nogame.db-shm`, if there) out of `%APPDATA%\NoGame` to start with empty data.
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

CI (`.github/workflows/ci.yml`) runs the tests on Linux and Windows and builds the installer. Pushing a `v*` tag publishes a release.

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
internal/music/      the music player's queue: library order, shuffle, repeat, favourites
internal/system/     start at login, single instance, watchdog
internal/importer/   No-Game-Python config import, preset lists
assets/             app and tray icons, fonts (Inter and JetBrains Mono, SIL Open Font License) and ambient sounds (sounds/, with the script that makes them)
build/icon/          the script that draws the icons (Pillow; run `make resources` after it to update the .exe)
build/windows/       NSIS installer
build/make_notices.sh writes THIRD_PARTY_NOTICES.txt (the licences of the libraries compiled in; shipped with the installer)
docs/PLAN.md         design and roadmap
```

## Backing up and restoring

Settings → Data has **Back up…** and **Restore…**.

- **Back up…** saves one `.zip` file (named like `No-Game backup 2026-10-18.zip`, in Documents unless you pick another folder) with all your data: a copy of the database as of that moment (tasks and their history, recorded time, block lists, schedules, settings, the password too) and the files it uses: your imported songs and their covers, the background image and the recent ones, and the background video with its still. It runs while you keep working, and says how big the file is and where it went.
- **Restore…** picks a backup and checks it before changing anything: it must hold a No-Game database that opens and isn't from a newer version of No-Game (a backup from an older version is fine; it is brought up to date). It then says what it replaces and asks to confirm. Restoring replaces **all** current data, so it follows the blocking rules: it is refused during a strict block, and while blocking with a password set it asks for the password.
- **How:** the backup is unpacked into `%APPDATA%\NoGame\restore`, and No-Game restarts. As it starts again, before it opens the database, it moves the current data to `%APPDATA%\NoGame\before-restore` (replacing the copy kept by the restore before) and the backup's into its place. If that fails halfway, it puts everything back as it was and says so. A backup chosen but not restored within 10 minutes (if No-Game wasn't started again in time), or when a strict block began meanwhile, isn't restored, and No-Game says so when it starts.
- A backup holds your password in plain text, as the database does: keep it where others can't read it.

## Importing from No-Game-Python

Go to Settings → Data → **Import from No-Game-Python…** and pick its `data/config.json` (or `config_backup.json`). This imports:

- schedules, including overnight ones;
- blocked apps, as block lists (schedules with the same apps share one list);
- the override password. While blocking, the import asks for the current password first, as changing it in Settings does.

Importing the same file again adds nothing twice. End times of 24:00 and the old app's end dates (which were the day after the last one) are read as it meant them.
