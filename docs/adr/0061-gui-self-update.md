# 0061: td-gui self-update with the Wails v3 updater

## Status

Accepted

## Context

td-gui ships as a dmg, an NSIS installer, a .deb and AppImages. Users on
the standalone packages had no way to learn about or install a new release
short of re-downloading it by hand. An update mechanism must not weaken
the release's integrity story: a compromised or proxied distribution
channel must not be able to push a malicious binary, and operating-system
package managers must stay in charge of the installs they own.

## Decision

Use the Wails v3 updater (`github.com/wailsapp/wails/v3/pkg/updater`),
which ships in the `wails/v3 v3.0.0` module the GUI already pins, so no
new module enters the dependency graph. Updates are described by a signed
`update.json` in the Wails Update Manifest protocol, consumed through the
endpoint provider at
`https://github.com/thedavidweng/tg-drive/releases/latest/download/update.json`.
The GitHub provider was rejected: it verifies digests, not signatures.

Artifacts are signed with an Ed25519 keypair generated once by
`wails3 updater genkey`. The public key is committed at
`cmd/td-gui/updater.pub` and embedded in the binary, which makes
signatures mandatory (fail closed) — a digest-only or unsigned release is
rejected. The private key lives only in the repository's Actions secrets
(`WAILS_UPDATER_PRIVATE_KEY`) and the owner's password manager backup.

The updater cannot install a dmg, msi or NSIS installer, so releases now
carry two additional payload assets: `td-gui_<v>_darwin_universal.zip` (a
`ditto --keepParent` zip of the notarized .app) and
`td-gui_<v>_windows_x86_64.zip` (td-gui.exe as its only entry). Linux
updates reuse the existing AppImages. A `gui-update-manifest` workflow job
signs exactly those four payloads into `update.json` after the three GUI
packaging jobs finish.

On Linux the updater only activates when `$APPIMAGE` is set: a .deb
install is the package manager's territory and never self-updates, so its
menu shows no update item. The menu item "Check for td-gui Updates…" sits
in the app menu after About on macOS and in Help elsewhere; one background
check also runs at startup and offers the update through the framework's
window — nothing installs silently.

## Consequences

- Every release must publish `update.json` plus the two zip payloads, or
  installed copies stop finding updates.
- Losing the private key means shipped copies can never verify an update
  again; rotating it means users must reinstall once.
- `/Applications` must be writable on macOS because the update is staged
  next to the .app.
- After a Windows swap, the "Apps & features" version (the NSIS
  DisplayVersion) is stale until the next installer run.
- `latest/download/update.json` 404s between release creation and the
  manifest job finishing; the check simply fails and retries next launch.
