# No-Game for Android: building and running it

The app is Kotlin (this folder) over No-Game's Go core (`../mobile`),
which is compiled into `app/libs/nogame-core.aar`. That file isn't in the
repository: get it first.

Two apps are built from this folder: **No-Game** (`app.nogame`) and
**Voxel Study** (`app.voxelstudy`), the same app in Voxel Study's look with
its villager on the timer. `app/src/main` is what they share; `src/nogame`
and `src/voxel` are each one's look (docs/android/DESIGN.md, "Two apps").
Both can be installed. Pair only one with the computer: each counts the
phone's screen time and pickups itself, so two paired count them twice.

## 1. The Go core

Either:

- **Download it:** `nogame-core.aar` from the
  [android-test pre-release](https://github.com/Paramvir12121/No-Game/releases/tag/android-test),
  built by CI from the pull request's latest commit. Put it in
  `android/app/libs/` (make the folder).
- **Or build it** (needed after changing the Go code), on Windows:
  `powershell -ExecutionPolicy Bypass -File android\build-core.ps1`.
  It needs Go and the Android NDK (see the script's top).

## 2. Android Studio

1. **File › Open** the `android` folder (not the repository's root).
2. Let it sync. It uses the project's Gradle wrapper (Gradle 8.11.1) and
   Android Gradle Plugin 8.7.3. If it offers to upgrade the plugin, it
   isn't needed.
3. **Device Manager › Create virtual device:** any phone, with a system
   image of API 29 (Android 10) or later, **x86_64** (the core is built
   for x86_64 and arm64).
4. In **Build › Select Build Variant**, choose `nogameDebug` or
   `voxelDebug`, then run **app** on it.

From a terminal: `./gradlew assembleVoxelDebug` (or `assembleNogameDebug`),
and `./gradlew testVoxelDebugUnitTest` for the villager's tests.

## 3. On the emulator

- **Usage access:** Settings › Apps › Special app access › Usage access ›
  No-Game. An app run from Android Studio isn't held back by Android's
  restricted settings.
- **Pairing with No-Game on this computer:** on the computer, Settings ›
  Devices › Pair a phone, then **Copy the code instead**; in the app,
  Settings › paste it (easier than scanning with the emulator's camera).
  The code holds the computer's network addresses, which the emulator
  reaches through the computer itself. Windows Firewall may ask to let
  No-Game accept connections: allow it on private networks.
- Pickups (unlocks during focus): lock the emulator with the power
  button, then unlock it.

## 4. Test builds on your phone, updated by themselves

Each pull request build is published as a pre-release,
`android-test-<build>` (version `0.1.0-test.<build>`), and the older
ones are deleted. [Obtainium](https://f-droid.org/en/packages/dev.imranr.obtainium.fdroid/)
(on F-Droid or its GitHub page; not on the Play Store) installs each new
one:

1. In Obtainium, **Add app**: source GitHub,
   `https://github.com/Paramvir12121/No-Game`.
2. Turn on **Include prereleases**, and in **Filter APKs by regular
   expression** put `^NoGame` for No-Game or `^VoxelStudy` for Voxel Study.
   For both, add the repository twice, once with each.
3. The repository is private: in Obtainium's settings, add a GitHub
   personal access token (fine-grained, read-only, this repository:
   Contents read).
4. Obtainium checks on its schedule and offers each new build; it installs
   over the last (all test builds are signed with the same key), keeping
   the app's data.

A build made in Android Studio is version 0.1.0 (code 1), older to
Android than any CI build: to run one on a phone that has a CI build,
uninstall that first (Android Studio offers to), which clears the app's
data on the phone.
