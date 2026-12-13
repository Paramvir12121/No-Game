#!/usr/bin/env bash
# Writes the winget manifests for a release: the three files a pull
# request to microsoft/winget-pkgs adds (docs/RELEASING.md).
#   build/winget/manifests.sh VERSION SETUP.exe OUTDIR
# The installer's URL is the GitHub release's (GITHUB_REPOSITORY, set in
# Actions); the publisher is the installer's own (installer.nsi), so
# winget matches what Apps & features shows. WINGET_LICENSE names the
# licence (default: Proprietary, while the repository has none).
set -euo pipefail
version=$1 setup=$2 out=$3
repo=${GITHUB_REPOSITORY:?set GITHUB_REPOSITORY to owner/name}
here=$(cd "$(dirname "$0")" && pwd)
publisher=$(sed -n 's/.*"Publisher" "\(.*\)"$/\1/p' "$here/../windows/installer.nsi")
[ -n "$publisher" ] || { echo "no Publisher in installer.nsi" >&2; exit 1; }
license=${WINGET_LICENSE:-Proprietary}
id=NoGame.NoGame
schema=1.9.0
sha=$(sha256sum "$setup" | cut -d' ' -f1 | tr a-f A-F)
url="https://github.com/$repo/releases/download/v$version/$(basename "$setup")"
mkdir -p "$out"

cat > "$out/$id.yaml" <<YAML
PackageIdentifier: $id
PackageVersion: $version
DefaultLocale: en-US
ManifestType: version
ManifestVersion: $schema
YAML

cat > "$out/$id.installer.yaml" <<YAML
PackageIdentifier: $id
PackageVersion: $version
MinimumOSVersion: 10.0.0.0
InstallerType: nullsoft
Scope: user
InstallModes:
  - interactive
  - silent
  - silentWithProgress
UpgradeBehavior: install
ProductCode: NoGame
Installers:
  - Architecture: x64
    InstallerUrl: $url
    InstallerSha256: $sha
ManifestType: installer
ManifestVersion: $schema
YAML

cat > "$out/$id.locale.en-US.yaml" <<YAML
PackageIdentifier: $id
PackageVersion: $version
PackageLocale: en-US
Publisher: $publisher
PackageName: No-Game
PackageUrl: https://github.com/$repo
License: $license
ShortDescription: Blocks games and distracting websites while you focus, with a Pomodoro and Flow timer, tasks and study stats.
Tags:
  - focus
  - pomodoro
  - app-blocker
  - website-blocker
  - productivity
  - study
ReleaseNotesUrl: https://github.com/$repo/releases/tag/v$version
ManifestType: defaultLocale
ManifestVersion: $schema
YAML
echo "winget manifests for $id $version in $out"
