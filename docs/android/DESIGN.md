# No-Game for Android: design

Status: steps 1 to 4 of the plan built (section 12); steps 5 and 6 not started. The app is built by CI; it hasn't been tried on a phone yet. Scope: version 1 (track only, Wi-Fi sync only).
Mockup: the five main screens (Home, the timer screen, the timer screen after a tap, Stats, Phone settings), in the desktop's look, are on a separate design canvas.

## 1. Goal

A No-Game app for Android phones that works in tandem with the desktop app:

- **The phone tracks how you use it:** which apps, for how long, each day, and each time it's picked up during a session, with a short vibration to say so.
- **One timer across both devices:** a session started on either device starts on the other at once, and either can pause or stop it, as far as the desktop's protection allows (section 6.4).
- **One set of stats:** the desktop's Stats page and the phone show desktop and phone time, separately and together.

### In version 1

- Android 10 (API 29) and later, installed outside the Play Store (section 9).
- App usage tracking on the phone.
- The shared Pomodoro and Flow timer, controlled from either device, starting on both together.
- Home (today's numbers, the timer, tasks) and tabs for Tasks, Notes (read-only), Calendar and Stats.
- Pickups during a session: counted, and a vibration each time.
- The phone's own settings, separate from the desktop's.
- Sync over the same Wi-Fi network, with no server and no account.

### Not in version 1

- Blocking apps or websites on the phone. The design leaves room for it (section 10).
- Sync away from home (a cloud relay).
- iPhone.
- On the phone, ever: block lists and blocking settings, the desktop's settings, music, and background images or videos. These stay on the desktop. The phone has its own short settings page instead (section 4).

## 2. Architecture

```
            Desktop (Windows, Go + Fyne)                Phone (Android)
 ┌───────────────────────────────────────┐   ┌──────────────────────────────────┐
 │ UI (Fyne)    blocking, tracking (Win) │   │ UI (Kotlin, Jetpack Compose)     │
 │                                       │   │ usage reader (UsageStatsManager) │
 │ ┌───────────────────────────────────┐ │   │ ┌──────────────────────────────┐ │
 │ │ core (Go): timer, stats, settings │ │   │ │ core (Go, same code, as .aar)│ │
 │ │ store (SQLite), sync              │◄┼───┼►│ store (SQLite), sync         │ │
 │ └───────────────────────────────────┘ │   │ └──────────────────────────────┘ │
 └───────────────────────────────────────┘   └──────────────────────────────────┘
                 Wi-Fi: HTTPS on the local network, paired once by QR code
```

- **One core, two shells.** The timer rules (Pomodoro, Flow's earned breaks), stats, settings, storage and sync are Go code that both apps run. The phone gets it as an Android library built with `gomobile bind`. Each app keeps only what is its own: the desktop its Fyne screens and Windows blocking and tracking; the phone its Kotlin screens and Android usage reading.
- **Why not Fyne on Android?** Fyne builds Android apps, but tracking needs Android services (`UsageStatsManager`, a foreground service, scheduled work, and later an accessibility service and a VPN). From Fyne these are reachable only through hand-written JNI. Kotlin reaches them directly, and the Go core still keeps the logic in one place.
- **SQLite on both sides.** The store uses `modernc.org/sqlite` (pure Go, no cgo), which builds for Android as it is.

## 3. Splitting the desktop code

Today the packages mix logic with desktop-only parts. Version 1 starts by drawing a line, without changing how the desktop behaves:

| Package | Goes to | Notes |
|---|---|---|
| `model`, `focus`, `stats`, `schedule`, `policy`, `tasks` | core | Pure logic already, or nearly. |
| `store` | core | Plus the sync columns (section 5). |
| `app` (Service) | core | Runs on the phone in **companion mode** (`Options.Companion`): Start runs neither the process blocker, the window tracker nor the website proxy; the loop leaves out the away check, blocking schedules' time and website rules; days are closed only on the desktop (task history and daily tasks come by sync, so nothing is counted twice); no block list or background photos are seeded. |
| `sync` (new, step 2) | core | Section 6. |
| `mobile` (new) | core | The `gomobile` API for Kotlin (section 7). At the top level, not under `internal/`: gomobile's generated code imports it from a package of its own. |
| `ui`, `platform`, `enforcer`, `tracker`, `webblock`, `system`, `video`, `music`, `sound` | desktop | Unchanged. |

**How the split was done (step 1).** Moving the service's methods apart would have touched most of its 13,000 lines. Instead the two things that kept `app` off Android left it: the audio output (`sound` builds its oto device everywhere but Android, where oto needs cgo; the phone gets the silent one) and Fyne (the built-in photos moved from `assets` to `assets/backgrounds`). A test (`mobile`, TestCoreLeavesTheDesktopOut) fails if the phone's core ever pulls in Fyne, oto or the desktop UI.

Still compiled into the core though the phone never calls them: the music library's decoders and the background code (image and GIF decoding). Plain Go, a few hundred KB; moving them out is a later trim.

Done (step 1): the desktop builds and passes every test; `GOOS=android go build ./mobile` builds; `gobind` generates the Java API without loss; CI's "Android core (gomobile)" job builds the `.aar` with the runner's NDK.

## 4. The Android app

### Screens (version 1)

**Home**, top to bottom:

1. **Today:** the desktop's four numbers (focus against the goal, as a filling tile; Pomodoros; streak; tasks done), and a line with the phone's and the desktop's screen time and the phone's most-used app.
2. **Timer:** Pomodoro or Flow, the time, the cycle, what comes next, and START. Under it, idle, the lengths as on the desktop's Home: a tile each (Pomodoro: focus, short break, long break, long break after; Flow: long break, long break after, 1 min break per, break available after), with an arrow up and down, and a swipe up or down on the tile doing the same, a step a notch. Changes go together once the tiles rest. Paired, they're the desktop's: the phone sends them to it (linked or not) and syncs them back; a looser timer (a shorter session, a longer break) needs the timer's unlock, so the phone's is refused, saying to change it on the computer.
3. **Tasks:** today's tasks, with the active one (the one focus is for) marked, and a field to add one.

**Tabs** along the bottom: Home, Tasks, Notes, Calendar, Stats (the most used first and last), reached by a tap or a swipe left or right across the screen (a swipe the page uses itself, such as the Tasks tab's Daily and To-dos or the idle timer's mode, comes first).

- **Tasks:** all tasks, with subtasks, due dates and priorities, as on the desktop, on two tabs (Daily, To-dos) reached by a tap or a swipe across, with no cards around them. A tap opens a task to edit: its name, kind (to-do or daily), due date, priority, notes and steps, or to delete it (with Undo). Tasks are put in order by holding one and dragging it (or by its handle), on Home as well.
- **Calendar:** a day hour by hour, or a week (Monday to Sunday) side by side: focus sessions and breaks from both devices, the to-dos due at their time (a tap opens one), and the desktop's blocking schedules as bands behind. Today has a line at the time now.
- **Notes:** the desktop's notes, read-only. Writing and editing stay on the desktop for now.
- **Stats:** focus by device, screen time by device, the phone's apps by category, and how often the phone was picked up during focus. Each phone app is productive, distracting or neutral: Android's own category to start with (games, social, video and audio distracting; productivity apps productive), changed with a tap on the app, or on the computer (Settings › Tracking & data › Phone app tracking lists the phone's 30 most-used apps, each with its category). A category is the same on both: sync keeps the later choice, and a guess never replaces a choice. Stats splits the phone's time by it.

**Settings** (the gear on Home): the paired desktop, the phone's own options (section 4, Phone settings) and Setup.

**Outside the app:** a home-screen widget (the step, the time left counting down, the task, and one button: start, pause or resume) and a Quick Settings tile (on while a step runs; its subtitle the time left; a tap starts or pauses).

**Languages:** English and French, following the phone's language unless Settings picks one (Language: the phone's, English, Français; on Android 13 and later it's the system's per-app language too). Every word on screen is a string resource (`res/values`, `res/values-fr`); dates and weekdays come from the phone's locale. What comes from the desktop (task and note titles, app names, the core's refusals) stays as it was written there. Quick add still reads English words ("friday", "tomorrow"), and the hints say so.

**Setup** (first run): pairing, then usage access, notifications and the local network permission, each with a sentence saying why.

### While a session runs: the timer screen

- When a session starts, on this phone or on the desktop, the app shows **only the timer**: the step ("FOCUS · 3 OF 4"), the time, its progress, the active task, and Pause, Stop and Skip. The window's edge takes the session's colour, as the desktop's timer panel does.
- **Stop and Skip** go through the protection, as on the desktop: when it asks for an unlock (a countdown, characters to type, the password, a reason), the phone asks for it in a sheet and sends the answers; the computer checks them and records the unlock as done from the phone. Unlinked, the phone's own copy of the protection is asked. The notification's Stop, when it needs an unlock, opens the app on that sheet.
- **In a Flow focus** the buttons are Pause, Stop, Break and Long (FR: Courte, Longue): the short and the long break, each greyed until the focus it needs is in (by the phone's clock, from what the timer says is still needed). The words shrink a little to fit four in a row.
- **A tap** anywhere else brings up a sheet: change the active task (or tick one done with its box), open Notes (to read), add 5 minutes, and Home. It returns to the timer alone after 5 seconds without a touch, and at once with Back.
- The sheet doesn't hide while TalkBack or a keyboard is moving through it; it waits until focus leaves it.
- During a break the same screen is sage, with "Back to focus" for Flow.
- Under the buttons: how many times the phone has been picked up this session.

### Pickups during a session

- **What counts:** each time the phone is **unlocked** while a session's focus step runs (`ACTION_USER_PRESENT`, heard by the session service). Turning the screen on to glance at the time or a notification isn't a pickup; unlocking is.
- **Not counted:** an unlock within 30 seconds after a step ends (you're answering the timer), and an unlock that lands in No-Game itself (you're checking the timer, or tapped its notification).
- **The vibration:** a short double buzz 1.5 seconds after unlocking, a nudge rather than a punishment. The wait lets the service see where the unlock landed: if No-Game is in front by then, there's no buzz and no count. It's played as an alarm-type vibration so Do Not Disturb (which the app turns on during focus, if that option is on) doesn't silence it. Phone settings can turn it off.
- **Recorded:** each pickup's time and, from the usage data read later, how long the phone stayed in use and which apps were opened. Stats shows the count and the time ("3 pickups, 4 min").
- If the service isn't running (killed by a battery saver), pickups are still counted afterwards from Android's own unlock events (`KEYGUARD_HIDDEN` in the usage data), without the vibration.

### Phone settings

The phone keeps its own settings, never synced, and shows none of the desktop's:

- **Desktop:** the paired desktop, its connection and last sync, Unpair.
- **During focus:** Do Not Disturb while focus runs (an option, off by default): priority only while a focus phase runs, not paused, on the phone or the linked computer, then back as it was. No-Game turns it on only if it was off and back off only if it's still as it left it, so the user's own Do Not Disturb is never changed. It needs Android's Do Not Disturb access, which the setting asks for. Also: keep the screen on; vibrate when you pick up the phone; vibrate when a step ends.
- **Tasks:** complete a task when all its sub-tasks are ticked (on unless turned off): ticking the last one ticks the task off, with a notice and Undo. The desktop has the same option in Settings › General; settings don't sync from the phone, so each keeps its own.
- **Reminders:** a notification when a to-do is due (on unless turned off): at its time, or at 9:00 on its day when it has a date alone, with Done to tick it off. One exact alarm for the next reminder, set again when the tasks change (here or synced), at each reminder, and after the phone restarts.
- **Stay linked:** keep the connection to the desktop open on its Wi-Fi (section 6.5).
- **Tracking:** usage access, battery use (with the phone maker's steps), and app categories (productive, distracting, neutral) for Stats.

### The look

The desktop's design, made for a phone: dark frosted panels on a built-in gradient (no background images or videos), IBM Plex Sans for text and IBM Plex Mono for headings and numbers, the accent for actions, and the session colours (amber focus, sage break, ember for late and distracting). Touch targets are at least 44 dp; text follows the phone's font size.

- **The accent is teal, `#0e7c7b`,** fixed on the phone (the desktop keeps its own). As on the desktop, the gradient and the panels take a little of the accent's hue, so the phone's glass is teal-tinted where the desktop's is violet. White text on teal buttons is 5.0:1; teal against the dark background and the panels is 3.5 to 3.7:1, enough for buttons and selected tabs (3:1), but not for teal text, which isn't used.
- **Every shade is of one hue.** The neutrals take the teal's: secondary text is a teal grey (`#98aba9`, 6.9:1 on the glass), outlines and tiles a faint light teal, and shadows the teal's darkest (`#021012`), not black. Only the session colours and the phone's blue keep their own hues.
- **Button text stays on one line.** A row of buttons that doesn't fit at a large font size stacks them (the task editor's, Sync now and Unpair); a label too long for its button is cut with "…". Destructive buttons (Delete, Unpair) are in ember.
- **A task's steps sit on one faint band** under it, so they read as one group with their task.
- **Teal and the break colour are near each other** (teal, and sage `#45a075`: only 1.6:1 apart). The accent is used only for actions and selection; a break is shown with the lighter sage (`#89d0aa`) for text and edges and always named ("SHORT BREAK"). Never colour alone.

### Tracking app usage

- Android records app use itself. The app reads it with `UsageStatsManager.queryEvents` (`ACTIVITY_RESUMED` and `ACTIVITY_PAUSED`, and `SCREEN_INTERACTIVE` and `SCREEN_NON_INTERACTIVE` to close open spans when the screen goes off) and turns the events into per-app spans.
- Needs **usage access** (`PACKAGE_USAGE_STATS`), which the user grants in Settings → Usage access. The app opens that page for them. On Android 13 and later it **is** held back for an app installed from a file (a "restricted setting", section 9): the switch is greyed out until the user allows restricted settings on the app's info page. Setup explains how, with a button to App info.
- **Reading on a schedule, not live:** WorkManager reads new events about every hour, and when the app opens. Since Android keeps the events, tracking doesn't depend on the app staying alive. Android keeps detailed events only for a limited time (several days), so a read at least daily is enough.
- Spans are stored per app package and day, and keep the app's label (Android's name for it) for display.
- The phone's own No-Game app is left out. The home screen (launcher) is counted as "Home screen", not as an app.

### The service

One foreground service does both jobs, in two modes:

- **Linked** (no session, on the desktop's Wi-Fi, "Stay linked" on): holds the timer stream open (section 6.5), with a silent, minimised notification ("Linked with Home PC").
- **Session** (a session runs, wherever): the ongoing notification ("Focus · 18:42 left", with Pause and Stop), the step-end vibration, and listening for pickups.
- Off otherwise, so the phone pays nothing when neither applies.
- Its type is `specialUse` (declared in the manifest, as Android 14 requires). Not `dataSync`: Android 15 stops those after 6 hours a day.
- Step ends are timed with an exact alarm (`USE_EXACT_ALARM`, allowed for timer apps), so they're on time in Doze.
- Android 12 and later forbid starting a foreground service from the background, except for apps exempt from battery optimisation. Setup's battery step is therefore needed for the linked mode to start when the phone joins the Wi-Fi.

## 5. Data model changes (both devices)

Records made on two devices must merge without clashing or double counting:

- **Devices:** a new `devices` table: `id` (random 128-bit), `name` ("Home PC"), `kind` (`windows`, `android`), `paired_at`, `last_sync_at`. Each install creates its own ID on first run.
- **Global IDs:** every synced record gets a `uid` (random 128-bit, in hex; ordering comes from the change log, so it needn't sort) beside its local integer `id`. Sync speaks only `uid`s.
- **Change stamps:** every synced record gets `changed_at` (unix milliseconds) and `changed_by` (device ID). The stamp is a **hybrid clock**: the wall clock, but always past every stamp seen on this device, made or received (`sync_clock.floor`). So a change made after receiving one from a device whose clock runs ahead still counts as later.
- **The change log** (`sync_changes`): one row per synced row, its latest change, in one increasing sequence (`seq`), the cursor sync reads from. A delete is kept there as op `delete` (the tombstone), so the store still deletes rows as before.
- **Kept by triggers.** SQLite triggers stamp and log every insert, every update of a synced column, and every delete, so the store's existing writes didn't change. An update that changes no synced column (a heartbeat) isn't logged; a write that brings its own stamps (sync, from the other device) keeps them; of the settings table only the settings themselves are logged.
- **Device of origin:** `focus_sessions`, `time_entries` and `break_returns` get `device_id`.
- **Phone app usage:** a new `device_app_usage` table (`device_id`, `day`, `app` (exe name or Android package), `label`, `seconds`) holds the other device's app use; each device's own stays in `app_usage`.

The migration (`0016_sync.sql`) gives this install its device ID, fills in `uid`, stamps and `device_id` for existing rows, with this install as their device, and logs them all, so a first sync sends everything.

### What syncs (version 1)

| Data | Direction | Merge rule |
|---|---|---|
| Timer state (the running session) | both | Commands (section 6.3) |
| Focus sessions, breaks, Flow's earned break time | both | Each record belongs to the device that made it; never edited by the other |
| Time entries, app usage | both | Same: per device, add-only |
| Timer lengths, Flow rates, goals | desktop → phone | The desktop's, read-only on the phone (the defaults until the first sync) |
| Tasks and subtasks | both | Per record, the later HLC wins; a delete beats an edit; ticking done is kept over an edit made before it |
| Pickups | phone → desktop | Add-only |
| Notes | desktop → phone | Read-only on the phone |
| Blocking schedules | desktop → phone | Read-only, shown on the phone's calendar |
| Block lists, protection, other settings, backgrounds, music | not synced | Desktop-only |
| The phone's own settings | not synced | Phone-only |

## 6. Sync

### 6.1 Pairing (once)

1. Desktop: Settings → Devices → **Pair a phone** shows a QR code with the desktop's addresses and port, its device ID, its TLS certificate's SHA-256 fingerprint, and a one-time code (valid 5 minutes).
2. The phone scans it, connects over TLS, checks the certificate against the fingerprint, and sends the one-time code with its own device ID, name and certificate.
3. The desktop asks "Pair with Pixel 8?". On Yes, each side stores the other's ID and certificate fingerprint.

After this, each side accepts only the other's pinned certificate (mutual TLS), so nobody else on the network can read or change anything. There are no passwords.

**Built (step 2, `internal/syncer`):**

- Each install's identity is a self-signed ECDSA certificate, made once and kept in the database; the QR code (`Invite`, JSON) carries the desktop's id, name, addresses, certificate fingerprint and code.
- The code is 10 characters (about 50 bits), valid 5 minutes, and **good for one try**: a wrong guess uses it up, so it can't be guessed at.
- The phone checks the desktop's certificate against the invite's fingerprint; the desktop records the phone's. After that both sides accept only the pinned certificate, over TLS 1.3. A device that isn't paired gets nothing past `/v1/pair`.

### 6.2 Finding each other

- The desktop announces itself over mDNS as `_nogame._tcp` while it serves, the instance named by its device ID (`hashicorp/mdns`). The phone looks for it with Android's `NsdManager` for 10 seconds when the app opens; the paired desktop's address goes first in its list. (Built in step 4.)
- The addresses from the QR code (the computer's private-network addresses), tried in turn; the one that answers is kept first for next time. (Step 2.)
- App use, which has no uids, syncs on its own endpoint (`/v1/usage`): each device sends its own days whole, from the last day it sent; the other keeps them per device.
- The desktop is the server, on port 47613; if that is taken as it starts (Windows sets ranges of ports aside for Hyper-V, WSL and Docker at each start), on the first free of 37613, 27613 and 17613, else any, and it keeps the port it got for its next start. A phone that can't reach it where it was tries its hosts on each of those ports, then looks for it on the network (mDNS) and tries again. The phone connects. Windows asks once, the first time, to let No-Game through the firewall on private networks; public networks stay closed.

### 6.3 The protocol

HTTPS with JSON, version-prefixed:

- `GET /v1/changes?since=<seq>` returns the records changed since a sequence number, in pages of 500. The desktop numbers every change it stores, including those it receives from the phone, in one increasing sequence (a changes log), so the cursor is a single integer and nothing is missed when an old change arrives late.
- `POST /v1/changes` sends the phone's changes since its own last sent sequence. The reply acknowledges them and holds the desktop's new sequence.
- `GET /v1/timer/stream` is a long-lived Server-Sent Events stream of the timer state while the phone's app is open or its session service runs, so both screens update within a second.
- `POST /v1/timer` sends a timer command: `start`, `pause`, `resume`, `stop`, `skip`, `take_break`, each with the HLC and the timer version it was based on.

**How a change is applied (built in step 2):**

- A change travels as a record: its table, uid, op, stamp, the device that made the change, the device the row was made on (sessions, time, break returns), and the row's synced columns, with **references as uids** (a subtask's task, a session's task, a Pomodoro time entry's session). Each side turns them back into its own local ids.
- The later change wins, by stamp, then by device id when stamps are equal (the same answer on both sides).
- **A delete beats an edit**, whichever came later: a change to a row deleted here (its tombstone in the log) isn't taken, and the delete goes back.
- The desktop's tables (notes, schedules, settings) are taken by the phone as they are, whatever its own stamps; the phone's changes to them aren't sent, and the desktop ignores them if they are. The settings row is matched by its key, as each device made its own.
- A pull collects every page first, then applies them in one transaction, in dependency order (projects, tasks, subtasks, …), so a row always arrives before the rows that refer to it; a row whose required parent isn't there (a subtask whose task was deleted) is skipped.
- Nothing echoes: the desktop doesn't send the phone its own changes back, nor the phone the desktop's.
- **Crash repair is per device.** At startup each app closes the sessions and time entries it left open, only its own: the other device's, synced while they run, are left to it.

**When something goes wrong:**

- **A change that can't be saved** (it breaks a rule of this database) is left out and the rest of the batch saved, so one bad record never holds up every sync after it. Each one left out is logged and kept (`sync.rejected`, the last 50): Settings › Devices on the desktop, and Your computer on the phone, say how many there were this past week.
- **The desktop's data restored from a backup:** its change log goes back to the backup's. The restore gives the log a new name (`sync.epoch`), sent with every page of `/v1/changes`, beside the highest number the log has given a change. A phone that sees a new name, or a log ending before where it had read to, syncs everything again both ways (both cursors back to 0): changes taken twice do no harm, the later wins.
- **Errors told apart:** the desktop not answering ("can't reach", worth trying again) isn't the desktop answering with another certificate than the one paired with (No-Game reinstalled there, or restored from before the pairing), nor the desktop not knowing the phone (unpaired there): those two say to pair again.
- **The last failure is kept** on each device until a sync works, and shown beside the last sync: on the desktop, a failure serving the phone (the server stopping by itself, which restarts it; every connection in use, which turns the newest away after 10 seconds rather than leave it waiting); on the phone, the last sync that failed, automatic ones too.

### 6.4 The timer across devices

- **Starting on one starts on both.** A session started on either device starts on the other at once, with the same start time, so both show the same time left. If the desktop starts it while the phone's app is closed, the phone's service shows the session notification; the timer screen appears when the app is opened. (Android doesn't let an app open its own screen from the background.) The desktop's blocking follows the shared timer, so a session started on the phone blocks on the desktop too.
- **One session at a time.** When both devices are connected, the desktop holds the timer and applies commands in HLC order. A command based on an older timer version than the current one is refused, and the phone shows the current state. This covers "both pressed Stop at once" and "paused on one, stopped on the other".
- **Offline:** if the phone can't reach the desktop, it runs sessions itself, with its own core. When they meet again, the finished sessions sync as records. If both ran a session over the same span, both are kept: each is a real session on its own device, and Stats shows each with its device.
- **Two sessions running when they meet:** the one that started first continues on both; the other ends there and is kept as a finished session on its device.
- **A running session handed over:** if only the phone is running a session when the desktop comes back, it continues on both: the desktop shows "Started on Pixel 8" and starts blocking.
- **Stopping, pausing and protection:** once a session blocks on the desktop, ending or pausing it anywhere follows the desktop's protection. Otherwise a session started on the phone could switch off the desktop's blocking with no unlock. So in version 1, when the desktop's protection would ask for an unlock (a level above No restriction for the timer), Stop and Pause on the phone are refused with "Unlock on Home PC to stop", whichever device started the session; with No restriction the phone may stop or pause it. Version 2 brings the unlock flow to the phone.

### 6.5 When syncing happens, and staying linked

- At once when either device changes something, while connected.
- When the phone app opens, when its usage reader runs (hourly), and on Sync now.
- When the phone joins Wi-Fi (a WorkManager constraint), at most every 15 minutes.

**Staying linked (for "starts on both").** Without a server there is no push: Firebase Cloud Messaging would need Google's servers and the internet. For the phone to hear at once that the desktop started a session, it must hold a connection open. So while the phone is on the desktop's Wi-Fi, a small foreground service keeps one quiet connection (the timer stream, 6.3) with a low-priority notification ("Linked with Home PC"). It ends when the phone leaves that Wi-Fi or the user turns "Stay linked" off. The same stream also says when the desktop's records change ("event: changes"), and the phone syncs at once; the phone syncs a few seconds after its own changes, and each minute while linked. Without it, the phone catches up the moment the app is opened: the session shows as already running, with the right time left, because the start time is shared. The service needs battery optimisation turned off for No-Game; Setup asks for it.

## 7. The core's mobile API (sketch)

```go
package mobile // gomobile bind: plain types only

type Core struct{ /* the service, store, sync */ }

// Built in step 1:
func Open(dataDir, deviceName string) (*Core, error)
func (c *Core) Close()
func (c *Core) DeviceID() (string, error)
func (c *Core) TimerJSON() string                     // the timer's state, as JSON
func (c *Core) Command(name string, arg int64) error  // start, pause, resume, stop, skip, take_break, end_break, set_task
func (c *Core) TodayJSON() (string, error)            // today's numbers
func (c *Core) SetListener(l Listener)                // called on timer and data changes

// Later steps:
func (c *Core) AddUsage(spansJSON string) error       // app spans read by Kotlin (step 3)
func (c *Core) Pair(qr string) error                  // step 4
func (c *Core) SyncNow() error                        // step 4

type Listener interface{ Changed(what string) }
```

JSON keeps the bound API small and stable. Kotlin turns it into its own data classes.

## 8. Changes to the desktop app

- Settings → **Devices**: Pair a phone (the QR code), paired devices with last sync, and Remove.
- The sync server in the core, started once a phone is paired (and for pairing, below).
- **Stats:** a device filter (All, This PC, Phone) and the phone's apps in the app breakdown.
- **Home:** "Started on Pixel 8" in the timer panel when the phone started the session; the desktop's timer starts with it.
- The sync server also runs while the Pair a phone dialog is open, before any phone is paired.
- Backups include the device table and sync state. Restoring a backup on a new PC keeps the pairing only after the phone confirms it again.

## 9. Installing on Android

Version 1 is installed outside the Play Store, as an APK file.

- **Test builds:** each pull request build publishes a pre-release (`android-test-<run>`) with `NoGame-android-test.apk`: a release build shrunk by R8, for arm64 phones only (about 20 MB; the x86_64 one for the emulator is in the workflow's artifact), signed with the committed test key so each installs over the last. The Go core is built without symbol tables (`-ldflags="-s -w"`), and opens on its own thread so the first frame doesn't wait for it.
- **Build:** GitHub Actions builds a signed release APK on each tag, beside the Windows installer. The signing key lives in the repository's Actions secrets, with a copy kept safely offline. If the key is lost, an update can't be installed over the old app, and the app must be uninstalled first, which deletes its data. The key must be kept.
- **First install:** download the APK on the phone, open it, and allow "Install unknown apps" for the browser or file manager when Android asks. Google Play Protect may show a warning for an app it doesn't know; choose to install anyway. From a computer, `adb install no-game.apk` also works.
- **Updates:** the app checks GitHub releases, as the desktop does, and offers the new APK. Android installs it over the old one if it's signed with the same key.
- **Restricted settings:** Android 13 and later hold back some permissions from sideloaded apps: accessibility services, notification listeners, device admin and, as tried on a phone, usage access. The user can allow them under App info → ⋮ → Allow restricted settings (the item shows once the user has tried the switch). **Version 1 needs this for usage access**; Setup walks through it. Version 2's blocking will need an accessibility service, and with it this extra step.
- **Google's developer verification:** Google is making apps installed outside the Play Store come from verified developers, starting 30 September 2026 in Brazil, Indonesia, Singapore and Thailand, and in more countries during 2027. A free limited-distribution account covers apps for personal use on up to 20 devices, with only an email account, and `adb install` stays exempt. Before release, register that account and check the rules for the user's country then.
- **Local network permission:** apps targeting Android 17 (API 37) or later need the new `ACCESS_LOCAL_NETWORK` permission to reach devices on the Wi-Fi. The app requests it in Setup, alongside usage access.
- **Battery savers:** some phone makers (Xiaomi, Samsung, OnePlus, Huawei) stop background work aggressively. Tracking survives, because Android keeps the usage events. Sync and the session notification may be delayed or killed. Setup links to the phone's battery setting for No-Game ("Unrestricted"), with that maker's steps.

## 10. Later: blocking on the phone (version 2)

- **Apps:** an accessibility service notices when a blocked app comes to the front during focus and shows No-Game's blocked screen over it (`SYSTEM_ALERT_WINDOW`).
- **Websites:** a local VPN (`VpnService`) that answers blocked domains' DNS lookups with nothing, the phone's counterpart of the desktop's proxy.
- **Block lists:** they sync, with Android apps kept separate from Windows programs.
- **Protection:** the unlock flow (cool-off, typed challenge, reason) moves to the core so both devices use it.

Section 5's data model and section 6's sync already carry what this needs; version 2 adds only records and screens.

## 11. Risks

| Risk | Effect | What we do |
|---|---|---|
| Router blocks devices from reaching each other (client isolation, common on guest, campus and office Wi-Fi) | No sync on that network | Clear message ("This network keeps devices apart"). Records sync later on another network; a cloud relay is the real fix, later. |
| mDNS blocked or flaky | The phone can't find the desktop | Fall back to the last address and the QR code's addresses; Sync now retries. |
| Clocks out of step | Wrong order of changes | HLC ordering; a warning when they differ by more than 5 minutes. |
| `gomobile` limits (types it can't bind, a larger app: the Go runtime adds about 10 MB) | More glue code; a bigger APK | The small JSON API (section 7); split APKs per CPU type. |
| Android changes usage-event details between versions | Off-by-some screen time | Tests against recorded event logs from several Android versions. |
| Sideloading rules tighten further | Harder to install | Register the free developer account; Play Store later if needed. |
| Battery savers kill sync | Late updates on the desktop | Sync on Wi-Fi join and app open; the battery-setting step in Setup. |
| The linked service is killed or turned off | A desktop session doesn't start on the phone until the app is opened | Catch-up on open (the shared start time keeps the time left right); Setup's battery step |
| Pickup vibration mistaken for a notification | The nudge loses its meaning | Its own pattern (a short double buzz), unlike Android's defaults |
| The phone ends a protected desktop session | Blocking switched off without the unlock | Refused on the phone when protection would ask (section 6.4) |

## 12. Plan

1. **Core split** (section 3) and sync columns (section 5) in the desktop. The desktop looks and works the same; all tests pass. **Done.**
2. **Sync** in the core: pairing, `/v1/changes`, with two cores syncing against each other in tests. This tests the protocol before any Android code. **Done** (discovery moved to step 4).
3. **Android shell:** project, `gomobile` build in CI, Setup, usage reader, Home's Today panel, Stats. The phone tracks on its own. **Built.**
4. **Pairing and record sync** with the desktop: the desktop's sync server, its Pair a phone dialog and mDNS announcement; the phone's pairing (QR scan) and Sync now; the service reloading after a sync. Tasks, notes (one way), sessions, usage. The Tasks, Calendar and Notes tabs. **Built.**
5. **Shared timer:** the timer stream and commands, starting on both, the timer-only screen and its sheet, the service in both modes, the session notification, pickups and their vibration. **Built.** Not yet: counting pickups from Android's unlock events when the service was killed, and starting the link by itself when the phone joins the Wi-Fi (for now it starts when the app is opened, and stays on).
6. **Release:** a signed APK in GitHub releases, the update check, install notes in the README.

### Testing

- Go: unit tests for HLC, merges, timer commands, and two cores syncing over a real local TLS connection, including cut connections and clock skew.
- Android: unit tests for turning usage events into spans (from recorded event logs), and instrumented tests on an emulator for Setup and the session service.
- By hand: a real phone and the desktop on home Wi-Fi, and on a network with client isolation.

## 13. Decided

- Wi-Fi only, no server, for now.
- Version 1 tracks and shares the timer; blocking comes in version 2.
- Android only; Kotlin shell with the shared Go core.
- A session started on one device starts on both, and the desktop blocks for it.
- No blocking, desktop settings, music or backgrounds on the phone; the phone has its own settings.
- Home: Today, then the timer, then tasks; tabs for Tasks, Notes, Calendar and Stats.
- While a session runs, the phone shows only the timer; a tap shows more for a few seconds.
- Notes are read-only on the phone for now.
- Pickups during a session are counted, with a vibration each time.
- The phone's accent is teal (`#0e7c7b`).

## 14. Open questions

1. Should the phone show the desktop's apps by name in Stats, or only the desktop's total?
2. Which phone (maker and Android version) is the first target, for battery-saver steps and testing?
3. Is 30 seconds after a step ends the right grace period for unlocks, and 1.5 seconds the right wait before the buzz?

## 15. Worth adding (suggestions)

- **Lock-screen notification controls:** Pause and Stop on the session notification.
