# No-Game for Android: design

Status: draft, not started. Scope: version 1 (track only, Wi-Fi sync only).

## 1. Goal

A No-Game app for Android phones that works in tandem with the desktop app:

- **The phone tracks how you use it:** which apps, for how long, each day.
- **One timer across both devices:** a focus session or break started on either device shows on both, and either can pause or stop it.
- **One set of stats:** the desktop's Stats page and the phone show desktop and phone time, separately and together.

### In version 1

- Android 10 (API 29) and later, installed outside the Play Store (section 9).
- App usage tracking on the phone.
- The shared Pomodoro and Flow timer, controlled from either device.
- Sync over the same Wi-Fi network, with no server and no account.

### Not in version 1

- Blocking apps or websites on the phone. The design leaves room for it (section 10).
- Sync away from home (a cloud relay).
- iPhone.
- Tasks and Notes on the phone. They're synced as data so a later version can show them, but the phone has no screens for them yet.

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
| `app` (Service) | split | The core service (timer, settings, stats, sync) moves to the core. Blocking, Windows tracking and backgrounds stay desktop-only, behind interfaces the desktop provides. |
| `sync` (new) | core | Section 6. |
| `mobile` (new) | core | A small `gomobile`-friendly API for Kotlin: plain types only, no channels or maps (section 7). |
| `ui`, `platform`, `enforcer`, `tracker`, `webblock`, `system`, `video`, `music`, `sound` | desktop | Unchanged. |

Done when: the desktop builds and passes every test, and `gomobile bind ./internal/mobile` builds an `.aar`.

## 4. The Android app

### Screens (version 1)

1. **Timer:** the same timer as the desktop's Home (Pomodoro or Flow, start, pause, stop, Flow's break), in the session's colour (amber focus, sage break). Shows which device is running the session.
2. **Today:** focus today, and screen time by app on the phone, with the desktop's time beside it.
3. **Devices:** pairing (scan the desktop's QR code), the paired desktop, its last sync, and Sync now.
4. **Setup:** the first-run steps that grant usage access and notifications, each with a sentence saying why.

The look follows the desktop's: dark frosted panels, IBM Plex Sans and Plex Mono, the user's accent colour (synced).

### Tracking app usage

- Android records app use itself. The app reads it with `UsageStatsManager.queryEvents` (`ACTIVITY_RESUMED` and `ACTIVITY_PAUSED`, and `SCREEN_INTERACTIVE` and `SCREEN_NON_INTERACTIVE` to close open spans when the screen goes off) and turns the events into per-app spans.
- Needs **usage access** (`PACKAGE_USAGE_STATS`), which the user grants in Settings → Usage access. The app opens that page for them. It's not one of the "restricted settings" sideloaded apps are held back from (section 9).
- **Reading on a schedule, not live:** WorkManager reads new events about every hour, and when the app opens. Since Android keeps the events, tracking doesn't depend on the app staying alive. Android keeps detailed events only for a limited time (several days), so a read at least daily is enough.
- Spans are stored per app package and day, and keep the app's label (Android's name for it) for display.
- The phone's own No-Game app is left out. The home screen (launcher) is counted as "Home screen", not as an app.

### While a session runs

- A **foreground service** shows an ongoing notification ("Focus · 18:42 left") with Pause and Stop. This keeps the timer accurate with the screen off and lets the phone ring at the end of a step.
- The service runs only while a session runs, so the phone pays no battery cost otherwise.

## 5. Data model changes (both devices)

Records made on two devices must merge without clashing or double counting:

- **Devices:** a new `devices` table: `id` (random 128-bit), `name` ("Home PC"), `kind` (`windows`, `android`), `paired_at`, `last_sync_at`. Each install creates its own ID on first run.
- **Global IDs:** every synced record gets a `uid` (a ULID: sortable, unique across devices) beside its local integer `id`. Sync speaks only `uid`s.
- **Change stamps:** every synced record gets `changed_at`, a hybrid logical clock (HLC) value, and `changed_by` (device ID). An HLC orders changes correctly even when the two devices' clocks disagree by a few minutes. Deleting sets `deleted_at` (a tombstone) instead of removing the row, so the delete syncs too.
- **Device of origin:** `focus_sessions`, `time_entries` and app usage get `device_id`.
- **Phone app usage:** a new `device_app_usage` table (`device_id`, `day`, `app` (exe name or Android package), `label`, `seconds`). On the desktop, the existing `app_usage` becomes the desktop's rows of this table.

Migrations fill in `uid`, `changed_at` and `device_id` for existing rows, with the desktop as their device.

### What syncs (version 1)

| Data | Direction | Merge rule |
|---|---|---|
| Timer state (the running session) | both | Commands (section 6.3) |
| Focus sessions, breaks, Flow's earned break time | both | Each record belongs to the device that made it; never edited by the other |
| Time entries, app usage | both | Same: per device, add-only |
| Settings: timer lengths, Flow rates, goals, accent colour | both | Per setting, the later HLC wins |
| Tasks and subtasks | both | Per field, the later HLC wins; a delete beats an edit |
| Block lists, schedules, protection, notes, backgrounds, music | not synced | Desktop-only in version 1 |

Settings each device keeps for itself (window size, Scale, fonts, the mini timer's place) never sync.

## 6. Sync

### 6.1 Pairing (once)

1. Desktop: Settings → Devices → **Pair a phone** shows a QR code with the desktop's addresses and port, its device ID, its TLS certificate's SHA-256 fingerprint, and a one-time code (valid 5 minutes).
2. The phone scans it, connects over TLS, checks the certificate against the fingerprint, and sends the one-time code with its own device ID, name and certificate.
3. The desktop asks "Pair with Pixel 8?". On Yes, each side stores the other's ID and certificate fingerprint.

After this, each side accepts only the other's pinned certificate (mutual TLS), so nobody else on the network can read or change anything. There are no passwords.

### 6.2 Finding each other

- The desktop announces itself over mDNS as `_nogame._tcp` with its device ID. The phone looks for it with Android's `NsdManager`.
- Fallback: the last address that worked, then the addresses from the QR code, so networks that block mDNS still work while the address stays the same.
- The desktop is the server (one fixed port, for example 47613, configurable). The phone connects. Windows asks once, the first time, to let No-Game through the firewall on private networks; public networks stay closed.

### 6.3 The protocol

HTTPS with JSON, version-prefixed:

- `GET /v1/changes?since=<cursor>` returns the records changed since the cursor (each device's latest HLC seen), in pages of 500.
- `POST /v1/changes` sends the phone's changes. The reply holds the new cursor.
- `GET /v1/timer/stream` is a long-lived Server-Sent Events stream of the timer state while the phone's app is open or its session service runs, so both screens update within a second.
- `POST /v1/timer` sends a timer command: `start`, `pause`, `resume`, `stop`, `skip`, `take_break`, each with the HLC and the timer version it was based on.

### 6.4 The timer across devices

- **One session at a time.** When both devices are connected, the desktop holds the timer and applies commands in HLC order. A command based on an older timer version than the current one is refused, and the phone shows the current state. This covers "both pressed Stop at once" and "paused on one, stopped on the other".
- **Offline:** if the phone can't reach the desktop, it runs sessions itself, with its own core. When they meet again, the finished sessions sync as records. If both ran a session over the same span, both are kept: each is a real session on its own device, and Stats shows each with its device.
- **A running session handed over:** if the phone, while offline, is running a session when the desktop comes back, the phone keeps it. The desktop shows "Running on Pixel 8" and mirrors it.
- **Stopping and protection:** stopping may need the desktop's unlock (its protection levels). In version 1 the phone can stop only a session it started. Stopping the desktop's session from the phone is refused, with "Stop it on the desktop". Version 2 brings the unlock flow to the phone along with blocking.

### 6.5 When syncing happens

- At once when either device changes something, while connected.
- When the phone app opens, when its usage reader runs (hourly), and on Sync now.
- When the phone joins Wi-Fi (a WorkManager constraint), at most every 15 minutes.

## 7. The core's mobile API (sketch)

```go
package mobile // gomobile bind: plain types only

type Core struct{ /* the service, store, sync */ }

func Open(dataDir, deviceName string) (*Core, error)
func (c *Core) TimerJSON() string                 // the current timer state, as JSON
func (c *Core) Command(name string) error         // start, pause, resume, stop, skip, take_break
func (c *Core) AddUsage(spansJSON string) error   // app spans read by Kotlin
func (c *Core) TodayJSON() string                 // focus and screen time today, per device
func (c *Core) Pair(qr string) error
func (c *Core) SyncNow() error
func (c *Core) SetListener(l Listener)            // called on timer and data changes

type Listener interface{ Changed(what string) }
```

JSON keeps the bound API small and stable. Kotlin turns it into its own data classes.

## 8. Changes to the desktop app

- Settings → **Devices**: Pair a phone (the QR code), paired devices with last sync, and Remove.
- The sync server in the core, started only once a phone is paired.
- **Stats:** a device filter (All, This PC, Phone) and the phone's apps in the app breakdown.
- **Home:** "Running on Pixel 8" in the timer panel when the phone runs the session.
- Backups include the device table and sync state. Restoring a backup on a new PC keeps the pairing only after the phone confirms it again.

## 9. Installing on Android

Version 1 is installed outside the Play Store, as an APK file.

- **Build:** GitHub Actions builds a signed release APK on each tag, beside the Windows installer. The signing key lives in the repository's Actions secrets, with a copy kept safely offline. If the key is lost, an update can't be installed over the old app, and the app must be uninstalled first, which deletes its data. The key must be kept.
- **First install:** download the APK on the phone, open it, and allow "Install unknown apps" for the browser or file manager when Android asks. Google Play Protect may show a warning for an app it doesn't know; choose to install anyway. From a computer, `adb install no-game.apk` also works.
- **Updates:** the app checks GitHub releases, as the desktop does, and offers the new APK. Android installs it over the old one if it's signed with the same key.
- **Restricted settings:** Android 13 and later hold back some permissions from sideloaded apps: accessibility services, notification listeners and device admin. The user can allow them under App info → ⋮ → Allow restricted settings. **Version 1 needs none of these.** Usage access isn't on that list. Version 2's blocking will need an accessibility service, and with it this extra step.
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

## 12. Plan

1. **Core split** (section 3) and sync columns (section 5) in the desktop. The desktop looks and works the same; all tests pass.
2. **Sync** in the core: pairing, discovery, `/v1/changes`, with two desktop cores syncing against each other in tests. This tests the protocol before any Android code.
3. **Android shell:** project, `gomobile` build in CI, Setup, usage reader, Today screen. The phone tracks on its own.
4. **Pairing and record sync** with the desktop. Stats show both devices.
5. **Shared timer:** the timer stream, commands, the session notification.
6. **Release:** a signed APK in GitHub releases, the update check, install notes in the README.

### Testing

- Go: unit tests for HLC, merges, timer commands, and two cores syncing over a real local TLS connection, including cut connections and clock skew.
- Android: unit tests for turning usage events into spans (from recorded event logs), and instrumented tests on an emulator for Setup and the session service.
- By hand: a real phone and the desktop on home Wi-Fi, and on a network with client isolation.

## 13. Decided

- Wi-Fi only, no server, for now.
- Version 1 tracks and shares the timer; blocking comes in version 2.
- Android only; Kotlin shell with the shared Go core.

## 14. Open questions

1. Should the phone show the desktop's apps by name in Today, or only the desktop's total?
2. Should a session started on the phone also make the desktop block, while both are connected? (It would, if the desktop's blocking follows the shared timer. That's the natural behaviour, but it changes what a phone tap can do to the desktop.)
3. Which phone (maker and Android version) is the first target, for battery-saver steps and testing?
