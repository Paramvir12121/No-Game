# Releasing the Windows app

## A release

Push a tag `vX.Y.Z` (for example `v1.0.0`). CI then:

1. tests, and builds with version X.Y.Z: the app shows it, and so do its
   file properties and Apps & features (`build.ps1` stamps the icon and
   manifest resource with it for the build; the committed
   `rsrc_windows_amd64.syso` stays as it is);
2. signs the app, the installer and its uninstaller, if a certificate is
   set up (below);
3. builds two installers:
   - `NoGame-X.Y.Z-setup.exe`, the download, which checks GitHub for new
     versions;
   - `NoGame-X.Y.Z-store-setup.exe`, for the Microsoft Store: the same app,
     but it never checks for updates or offers to (the Store updates it),
     so Settings › Tracking & data has no Check for updates;
4. checks a silent install, an upgrade over it and a silent uninstall
   (`/S`), as the Store and winget run them;
5. publishes the GitHub release with the installers, `NoGame.exe`, and
   the three winget manifests.

Locally: `.\build.ps1 -Installer -Version 1.0.0`, and `-Store` for the
Store's build (in `dist\store\`, installer `dist\NoGame-1.0.0-store-setup.exe`).

## Signing

Unsigned, Windows SmartScreen warns before the installer runs, and the
Store refuses it. `build.ps1` signs when the environment variable
`NOGAME_SIGN` holds a signing command that takes the file as its last
argument; NSIS signs the uninstaller and the installer with the same
command.

### With a certificate file (.pfx), in CI

Add two repository secrets (Settings › Secrets and variables › Actions):

- `SIGN_PFX_BASE64`: the .pfx file in base64
  (PowerShell: `[Convert]::ToBase64String([IO.File]::ReadAllBytes("cert.pfx"))`);
- `SIGN_PFX_PASSWORD`: its password.

Pushes (not pull requests) are then signed: CI puts the certificate in
the runner's certificate store and signs by its thumbprint, with a
DigiCert timestamp. Without the secrets nothing is signed and the build
still passes.

### With Microsoft's Artifact Signing (formerly Trusted Signing)

A monthly subscription instead of a certificate file. Set `NOGAME_SIGN`
to signtool with Microsoft's signing library, as Microsoft's
Artifact Signing instructions give it, for example:

```
"C:\...\signtool.exe" sign /v /fd SHA256 /tr http://timestamp.acs.microsoft.com /td SHA256 /dlib "C:\...\Azure.CodeSigning.Dlib.dll" /dmdf "C:\...\metadata.json"
```

CI doesn't set this up yet: it needs the Azure sign-in as secrets and a
step that installs the library, in place of "Set up signing".

## Microsoft Store

In Partner Center, add an app as an MSI or EXE app, and give:

- **Installer URL:** the release's `NoGame-X.Y.Z-store-setup.exe` link
  (`https://github.com/<owner>/<repo>/releases/download/vX.Y.Z/NoGame-X.Y.Z-store-setup.exe`).
  The file behind it must never change, so never replace a release's
  assets: make a new release.
- **Silent install switch:** `/S`.
- **Architecture:** x64. **Installer type:** EXE (NSIS).
- A privacy policy URL, screenshots and the descriptions.

Before submitting, check the Store's policies against one behaviour: the
installer and uninstaller refuse to run while a strict block is active
(exit code 2 in silent mode), on purpose.

## winget

Each release carries `NoGame.NoGame.yaml`, `NoGame.NoGame.installer.yaml`
and `NoGame.NoGame.locale.en-US.yaml`. To publish, add them to a fork of
[microsoft/winget-pkgs](https://github.com/microsoft/winget-pkgs) under
`manifests/n/NoGame/NoGame/X.Y.Z/` and open a pull request (or let
`wingetcreate submit` do it). The licence field says `Proprietary` until
the repository has a licence: set `WINGET_LICENSE` in the release job
then. `build/winget/manifests.sh` makes them; it takes the publisher from
the installer, so winget matches Apps & features.
