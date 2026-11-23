#!/usr/bin/env bash
# Writes THIRD_PARTY_NOTICES.txt: the licence of every Go module compiled
# into the Windows build, the Go standard library's, and the fonts'. Run it
# from the repository root after changing dependencies.
set -euo pipefail
out=THIRD_PARTY_NOTICES.txt
mods=$(GOOS=windows GOARCH=amd64 CGO_ENABLED=1 go list -deps \
	-f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/nogame | sort -u)
licence() { # the licence file in a module's folder
	find "$1" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'LICENCE*' -o -iname 'COPYING*' -o -iname 'UNLICENSE*' \) | sort | head -1
}
{
	echo "No-Game includes the following third-party software. Their licences follow."
	echo
	echo "- The Go standard library (BSD-3-Clause, the Go Authors)"
	echo "- Material Design icons, as drawn by Fyne and for the music player (Apache-2.0, Google)"
	echo "- The Inter, JetBrains Mono, Atkinson Hyperlegible and PT Serif fonts (SIL Open Font License 1.1);"
	echo "  Atkinson Hyperlegible with arrows (← ↑ → ↓) added from Inter (build/fonts/add_arrows.py)"
	while IFS=$'\t' read -r mod dir; do echo "- $mod"; done <<<"$mods"
	echo
	sep() { printf '\n%s\n%s\n\n' "================================================================================" "$1"; }
	sep "The Go standard library"
	cat "$(go env GOROOT)/LICENSE"
	for f in assets/fonts/*-OFL.txt; do
		sep "$(basename "$f" -OFL.txt) font"
		cat "$f"
	done
	while IFS=$'\t' read -r mod dir; do
		sep "$mod"
		l=$(licence "$dir")
		if [ -z "$l" ]; then # a module inside a repository keeps its licence at the top
			l=$(licence "$(dirname "$dir")")
		fi
		if [ -n "$l" ]; then cat "$l"; else echo "(no licence file found; see the module's repository)"; fi
	done <<<"$mods"
} >"$out"
echo "wrote $out"
