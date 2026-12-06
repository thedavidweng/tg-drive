#!/usr/bin/env bash
# Package td-gui for Windows (amd64): build the CGO-free WebView2 binary
# with an embedded icon and version info, then wrap it in an NSIS
# installer. Requires makensis (CI installs it with `choco install nsis`).
#
# Usage: VERSION=1.2.3 build/windows/package.sh   (version without leading v)
set -euo pipefail

cd "$(dirname "$0")/../.."

VERSION="${VERSION:?set VERSION to the release version without a leading v}"
WAILS3="${WAILS3:-dist/bin/wails3}"
OUT=dist/gui
WORK=dist/gui-windows-work
. build/version.sh

# Chocolatey installs NSIS under Program Files but the current GitHub
# Actions step shell does not inherit the updated machine PATH, so fall
# back to the default install location before giving up.
if ! command -v makensis >/dev/null 2>&1; then
	for d in "/c/Program Files (x86)/NSIS" "/c/Program Files/NSIS"; do
		if [ -x "$d/makensis.exe" ]; then
			PATH="$d:$PATH"
			break
		fi
	done
fi
if ! command -v makensis >/dev/null 2>&1; then
	echo "package.sh: makensis not found; install NSIS (choco install nsis)" >&2
	exit 1
fi

mkdir -p "$OUT" "$WORK"

# Icon and version info are embedded by the Go linker from a .syso file,
# which must sit next to the main package at build time. It is removed
# again when this script exits so the tree stays clean.
"$WAILS3" generate icons -input assets/icon.png \
	-windowsfilename "$WORK/icon.ico" -macfilename "$WORK/icon.icns"
sed "s/@VERSION@/$VERSION/g" build/windows/info.json >"$WORK/info.json"
"$WAILS3" generate syso -arch amd64 \
	-icon "$WORK/icon.ico" \
	-manifest build/windows/wails.exe.manifest \
	-info "$WORK/info.json" \
	-out cmd/td-gui/td-gui_windows_amd64.syso
trap 'rm -f cmd/td-gui/*.syso' EXIT

# The evergreen WebView2 bootstrapper is embedded in the wails3 CLI; the
# installer runs it only when the runtime is missing. This must run BEFORE
# the go build: the generator cleans the output directory first.
"$WAILS3" generate webview2bootstrapper -dir "$WORK"

# Windows WebView2 needs no cgo; windowsgui hides the console window.
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
	go build -tags gui -trimpath -ldflags "-s -w -H windowsgui $VERSION_LDFLAGS" \
	-o "$WORK/td-gui.exe" ./cmd/td-gui
verify_version "$WORK/td-gui.exe"

# makensis is a native Windows tool and only recognizes absolute paths
# with a backslash after the drive letter — "D:/a/..." is treated as
# relative and never found. Hand it cygpath -w form. Backslashes are
# literal in NSIS File specs and pass through the shell untouched in
# single-quoted -D values.
abspath() {
	# cygpath leaves relative paths relative, so anchor at $PWD first.
	if command -v cygpath >/dev/null 2>&1; then
		cygpath -w "$PWD/$1"
	else
		echo "$PWD/$1"
	fi
}
NSI_BINARY="$(abspath "$WORK/td-gui.exe")"
NSI_BOOTSTRAPPER="$(abspath "$WORK/MicrosoftEdgeWebview2Setup.exe")"
NSI_OUTFILE="$(abspath "$OUT/td-gui_${VERSION}_windows_x86_64-installer.exe")"
NSI_SCRIPT="$(abspath build/windows/td-gui.nsi)"

makensis -NOCD \
	-DVERSION="$VERSION" \
	-DBINARY="$NSI_BINARY" \
	-DBOOTSTRAPPER="$NSI_BOOTSTRAPPER" \
	-DOUTFILE="$NSI_OUTFILE" \
	"$NSI_SCRIPT"

# The updater (ADR 0061) cannot swap the NSIS installer in place; it
# installs a zip holding td-gui.exe as its only entry instead. The install
# is per-user under %LOCALAPPDATA%\Programs\td-gui, so the exe can be
# swapped without elevation. Compress-Archive is the one zip tool every
# Windows runner has.
powershell.exe -NoProfile -Command \
	"Compress-Archive -Force -Path '$(abspath "$WORK/td-gui.exe")' -DestinationPath '$(abspath "$OUT/td-gui_${VERSION}_windows_x86_64.zip")'"

cd "$OUT"
sha256sum "td-gui_${VERSION}_windows_x86_64-installer.exe" \
	>"td-gui_${VERSION}_windows_x86_64-installer.exe.sha256"
sha256sum "td-gui_${VERSION}_windows_x86_64.zip" \
	>"td-gui_${VERSION}_windows_x86_64.zip.sha256"
ls -l
