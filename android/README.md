# No-Game for Android: building and running it

The app is Kotlin (this folder) over No-Game's Go core (`../mobile`),
which is compiled into `app/libs/nogame-core.aar`. That file isn't in the
repository: get it first.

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
4. Run **app** on it.

## 3. On the emulator

- **Usage access:** Settings › Apps › Special app access › Usage access ›
  No-Game. An app run from Android Studio isn't held back by Android's
  restricted settings.
- **Pairing with No-Game on this computer:** the emulator reaches the
  computer at `10.0.2.2`, not at its Wi-Fi address, so the QR code's
  addresses don't work from it. Pair a real phone instead, or (for
  testing) forward the port: `adb reverse tcp:<port> tcp:<port>`.
- Pickups (unlocks during focus): lock the emulator with the power
  button, then unlock it.
