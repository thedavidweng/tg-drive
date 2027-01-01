# Release and CI

## Tools

- GitHub Actions for CI/CD
- release-please for version and changelog PRs
- GoReleaser v2 for release assets
- nfpm through GoReleaser for deb/rpm/apk packages
- cosign keyless signing for checksums
- syft SBOM generation
- Homebrew cask published to `thedavidweng/homebrew-tap`

For the td-gui artifacts (all driven by the pinned `wails3` CLI, see
"Desktop GUI"):

- nfpm through `wails3 tool package` for the Linux .deb
- linuxdeploy with the GTK plugin through `wails3 generate appimage` for the
  AppImage (downloads linuxdeploy and AppRun from their upstream
  "continuous" releases at package time); `zsyncmake` emits the adjacent
  `.AppImage.zsync` sidecar
- hdiutil through `wails3 tool package -format dmg` for the macOS .dmg
- NSIS (`makensis`) for the Windows installer

## Repository secrets

macOS releases require these repository secrets:

- `APPLE_CERTIFICATE_P12_BASE64`: Developer ID Application certificate and private key, encoded as base64.
- `APPLE_CERTIFICATE_PASSWORD`: password for the P12.
- `APPLE_API_KEY_ID`, `APPLE_API_ISSUER`, and `APPLE_API_KEY_BASE64`: App Store Connect API credentials for notarization.

In-app updates (ADR 0061) require one more repository secret:

- `WAILS_UPDATER_PRIVATE_KEY`: Ed25519 private key (the PEM written by `wails3 updater genkey`) that signs `update.json`. The matching public key is committed at `cmd/td-gui/updater.pub` and embedded in the binary; keep the private key backed up in a password manager, because losing it means shipped copies can never verify an update again.

Both macOS jobs import the P12 into a temporary keychain with a 90-minute
unlock period. They remove the keychain and API key on success or failure.
No Apple ID login is used. The required signing identity is
`Developer ID Application: MOE AI LLC (NCFNX3LJ83)`.

Publishing:

- release-please runs through the shared workflow in `thedavidweng/.github`
  with a token from the `thedavidweng-release` GitHub App
  (`RELEASE_APP_ID` variable, `RELEASE_APP_PRIVATE_KEY` secret). It creates
  the release PR and, after the merge, the tag and the GitHub Release.
- The App's tag push starts the Release workflow through its `v*` tag
  trigger. `workflow_dispatch` is only a manual fallback.
- The Homebrew cask is not pushed from this repo. The tap repository's
  Update casks workflow opens a pull request from the published release
  assets every three hours or on manual dispatch.

`CODECOV_TOKEN` is only
needed for private repos.

## Workflows

- `.github/workflows/ci.yml` has a fast lane for pull requests and a full lane
  that runs every night. A pull request that changes only documentation or
  comments runs neither. One that changes packaging, tools or dependencies runs
  both. A failed nightly run opens a `ready-for-agent` issue.
  - `test` (fast): tidy, fmt, vet, lint, race tests, `make build`, coverage
  - `gui-check` (fast, Ubuntu): `make check-gui`
  - `gui` (full, matrix of ubuntu/macos/windows): `make check-gui`,
    `make gui-build`, and a packaging dry run — `make gui-package-<os>` with
    the placeholder version 0.0.0, uploaded as a workflow artifact. Ubuntu
    22.04 also runs the AppImage permission, metadata, offline non-root, and
    visible-window smoke check. See "Desktop GUI" below.
  - `snapshot` (full): `goreleaser build --snapshot --clean` on its own runner
- `.github/workflows/release-please.yml` manages release PRs, tags, and
  releases, then dispatches packaging.
- `.github/workflows/release.yml` runs on `v*` tags or when dispatched with
  a tag name:
  - `release` (macos-latest, 90m): GoReleaser cross-builds the CGO-free CLI,
    then signs and notarizes each macOS architecture and the universal binary
    before creating archives, checksums, cosign signatures and SBOMs. The hooks
    waits for Apple acceptance and checks the binary ticket online; raw
    binaries cannot hold a stapled ticket. Snapshots skip Apple signing.
  - `gui-linux` (ubuntu-22.04 and ubuntu-22.04-arm), `gui-darwin`
    (macos-latest), `gui-windows` (windows-latest): build td-gui natively
    and upload the packages to the same release. Linux runs the same final
    AppImage smoke acceptance before upload. All three `need` the `release`
    job so the GitHub Release exists before they upload.
  - `gui-update-manifest` (ubuntu-latest): downloads the four swappable
    payloads (the macOS and Windows zips, both AppImages), signs them into
    `update.json` with `wails3 updater manifest`, verifies the manifest, and
    uploads it to the same release. The in-app updater reads it from
    `releases/latest/download/update.json`.
- `.github/workflows/ui-preview.yml` records screenshots and a video of
  the real GUI on UI pull requests (see "UI preview" below).

## Release process

macOS CLI and GUI binaries use Go 1.26.10 to retain the macOS 12 deployment
target. Other platforms use the Go version pinned in `mise.toml`. Go 1.26
stops receiving security fixes when Go 1.28 is released; reassess the macOS
minimum and toolchain before then rather than shipping an unsupported Go
runtime.

1. Merge conventional commits into `main`.
2. release-please opens or updates a release PR.
3. Merge the release PR.
4. release-please creates a tag and the GitHub Release.
5. The tag push starts the Release workflow through its `v*` tag trigger.
6. GoReleaser uploads archives, packages, checksums, signatures, and
   SBOMs to the release.
7. The `gui-linux`, `gui-darwin`, and `gui-windows` jobs build td-gui
   natively per OS and upload the dmg, NSIS installer, AppImage, and deb
   (plus `.sha256` sidecars and Linux `.AppImage.zsync` sidecars) to the same
   release. macOS and Windows additionally upload the update payload zips
   (`td-gui_<v>_darwin_universal.zip`, `td-gui_<v>_windows_x86_64.zip`).
8. The `gui-update-manifest` job signs those payloads and the AppImages
   into `update.json` and uploads it to the release.
9. The tap repository's Update casks workflow opens a pull request for
   the new release (every three hours or manually after a release).

## Desktop GUI

`td-gui` (ADR 0031) is built with the `gui` tag everywhere and the additional
`gtk3` tag on Linux. The latter selects Wails' GTK3/WebKitGTK 4.1 backend,
which is available on the Ubuntu 22.04 glibc 2.35 baseline. It is not part of
the default gates: desktop webviews need cgo, while `mise run check` stays
CGO-free and needs no webview.

The GUI toolchain is pinned in `mise.toml`: Bun is the frontend package
manager, test runner, and Vite runtime (ADR 0042). Node LTS, also pinned
there, is needed only by the site publisher and the UI preview harness
(Playwright), not by the GUI build. The `wails3` CLI is pinned in
the Makefile (`WAILS3_VERSION`) at the exact Wails module version in
`go.mod` and installed into `dist/bin` by `make gui-tools`, which every
target that needs it depends on. It is not a mise tool: mise's Go backend
drops the leading `v` when it invokes `go install`, and that version query
fails on Ubuntu CI.

```sh
mise run check-gui     # or: make check-gui
```

`check-gui` runs, in order:

- `make gui-bindings-check`: regenerates the TypeScript bindings
  (`wails3 generate bindings -f '-tags gui,gtk3' -ts -i -d frontend/bindings
  ./cmd/td-gui`; the layout has `main.go` away from `frontend/`, so Wails'
  default Taskfiles do not apply) and fails on any drift — the bindings are
  committed.
- `make gui-frontend-check`: `bun install --frozen-lockfile`, then the
  frontend type-check (`tsc -b`), lint (`eslint --max-warnings 0`), and
  behaviour tests (`bun test`).
- `make gui-go-check`: builds the frontend into `frontend/dist` (the
  `gui`-tagged `frontend` package embeds it, so the Go side cannot compile
  without it), then `go vet -tags gui,gtk3 ./...` and `go test -tags gui,gtk3`
  over the GUI packages.

`make gui-build` additionally produces `dist/td-gui`.

The CI `gui` job runs the same targets natively on Ubuntu, macOS, and
Windows. On Ubuntu 22.04 it first installs `libgtk-3-dev`,
`libwebkit2gtk-4.1-dev`, and `zsync`; on Windows it installs `make` and `nsis`
via Chocolatey (the runners ship Git Bash but no make). Tools come from
`mise-action` at the pinned versions. `CI Gate` is a required check and
includes this job, so a failure blocks the merge. A pull request runs the job
only if it changes files that need the full run.

### GUI packaging

`.github/workflows/release-acceptance.yml` verifies published Windows assets
on a disposable x86-64 Windows runner without rebuilding them. Its default
acceptance is v1.0.1 GUI install, v1.0.2 overwrite upgrade, five-second
installed GUI startup at each version, and uninstall including shortcuts and
registry state. It also runs the published x86-64 CLI and bash/zsh/fish
completion generation. Downloads must match their release checksum manifests.
Manual dispatch accepts the target and source versions without their `v`
prefixes. The workflow uploads a JSON receipt even if a probe fails.

The receipt records native Authenticode observations for the installer,
installed application and CLI. Installation success does not establish
Windows signing, timestamp or trust-chain acceptance. This workflow does not
test ARM64 execution, interactive login or authenticated Telegram operations.

`make gui-package-<linux|darwin|windows>` builds td-gui and wraps it in the
platform package, writing versioned artifacts and `.sha256` sidecars to
`dist/gui/`. Linux also writes the adjacent
`td-gui_<version>_linux_<arch>.AppImage.zsync` sidecar. The targets depend on
`gui-frontend-build` and `gui-tools`, and each is a thin wrapper over a script
under `build/<os>/package.sh`, so what CI runs is exactly what runs locally:

```sh
make gui-package-linux GUI_VERSION=1.2.3    # .deb + AppImage + .zsync (host arch)
make gui-package-darwin GUI_VERSION=1.2.3   # universal .dmg
make gui-package-windows GUI_VERSION=1.2.3  # NSIS installer (x64)
```

`GUI_VERSION` is the release version without the leading `v`; it defaults to
`0.0.0` for local and pull-request dry runs. The scripts use the pinned
`wails3` CLI for the heavy lifting — nfpm for the .deb, linuxdeploy with its
GTK plugin for the AppImage, hdiutil for the DMG, plus icon (.ico/.icns),
.syso, and WebView2-bootstrapper generation — while the packaging inputs
(desktop file, nfpm config, Info.plist, NSIS script) are plain files under
`build/`, not the Wails Taskfile layout (which assumes `main.go` beside
`frontend/`).

Before upload, Ubuntu 22.04 CI runs
`xvfb-run -a bash scripts/smoke-gui-appimage.sh dist/gui/*.AppImage`.
The smoke check is REQUIRED to find publicly traversable AppImage directories,
executable `AppRun` and `usr/bin/td-gui`, desktop/icon metadata, a non-empty
`.zsync`, and embedded `gh-releases-zsync` update information. It then starts
the extracted AppRun as the non-root runner in an isolated network namespace
under Xvfb, requires a visible window within 30 seconds, keeps the process
alive for three seconds, and stores a screenshot in CI.

macOS release builds set `RELEASE_BUILD=true`. The package script signs
and notarizes the App, staples its ticket and checks Gatekeeper before
creating the DMG. It then signs, notarizes, staples and assesses the DMG
before writing the checksum. Missing credentials or failed verification
stop publication. Local and pull-request dry runs remain ad-hoc signed.
Windows artifacts are unsigned; SmartScreen warnings remain expected. The
NSIS installer is per-user (no UAC prompt) and installs the WebView2 runtime
when the system lacks it.

`python3 build/darwin/test-signing.py` exercises the signing gate with mocked
Apple tools, including rejected submissions and invalid signatures. It
runs in CI; only an actual release can verify Apple acceptance. Until that
release passes, retain the README instructions for older unsigned assets
and the Homebrew quarantine workaround.

The CI `gui` job runs the matching target on every pull request as a dry run
and uploads `dist/gui/` as a workflow artifact, so packaging breakage shows
up before a tag does. The AppImage step downloads linuxdeploy from its
unversioned "continuous" release; that is the one unpinned input in the
pipeline (upstream has no stable tags to pin).

Windows is packaged for x64 only and macOS as a single universal binary;
Linux is packaged natively on both x64 and arm64 runners.

## UI preview

Every pull request that touches `frontend/`, `internal/gui/`,
`cmd/td-gui/`, or the pipeline itself gets screenshots and a screen
recording of the real app in a marked block
(`<!-- td-gui-preview:start -->` … `:end -->`) at the foot of its
description; re-runs replace the block in place. The harness lives in
`ui-preview/` and works identically on a developer machine:

```sh
ui-preview/run.sh out     # seeds, builds, serves, records into out/
```

`run.sh` seeds a drive through the real CLI against the fake Telegram
(`TD_FAKE_TELEGRAM_STATE`, login code `12345`), builds td-gui with
`-tags gui,server` — Wails' headless server mode, CGO-free and needing no
webview — and drives it with Playwright (`record.mjs`, pinned in
`ui-preview/package.json`). It serves three instances: the seeded,
authenticated one the Drive, Settings, and Transfers scenes record (with
the preview's td on its PATH, so Settings → About shows the probed CLI
version); a credential-free one for the setup and login scenes (its fake
account has two-step verification, `TD_FAKE_AUTH_PASSWORD`); and one on a
copy of the seeded drive with Omarchy detection forced on against a
seeded theme (`TD_OMARCHY`, `TD_OMARCHY_THEME`), for the Omarchy scenes,
which also rewrite that theme to record a live theme change. Each scene
is one entry in the scenes list in `record.mjs` (color scheme, locale,
optional theme override or interaction, and `setup` or `omarchy` to
record against those servers);
adding a scene is a new entry plus any seed data in `run.sh`. A scene's
`spawn` names an environment variable `run.sh` exports holding a shell
command to start once the scene's page loaded — how the Transfers scenes
run a CLI upload against the same fake Telegram. The GUI's native file
dialogs are no-ops in server mode, so the build answers them from
`TD_GUI_PICK_FILES` / `TD_GUI_PICK_DIR` (see `cmd/td-gui/picker.go`);
`run.sh` points those at staged files. The seeded photos are real JPEGs
drawn deterministically by `ui-preview/photo.go`, so the image-preview
scene (and the video, which opens and closes the same preview) waits for
the browser to decode the image the media route served. Text and Markdown
scenes assert the rendered content; a large-log scene verifies the initial
2 MiB range and the next range after Load more, and an unsupported-file
scene checks that Download still opens its sheet. Scenes run
in order against shared server state, so a scene that starts something
the next one depends on (or must not see) uses `leave` to restore a clean
state after its shot. The run writes one 2x PNG per scene, `preview.mp4`,
and a `manifest.json` the publisher consumes.

The workflow has two jobs with a strict security split (ADR 0036):

- `record` builds and runs the PR's code, so it holds
  `permissions: contents: read` and checks out the PR with no persisted
  credentials. It uploads the recording as an artifact.
- `publish` holds `contents: write` and `pull-requests: write` but never
  checks out or runs the PR's code: it downloads the artifact, checks out
  only the default branch for `ui-preview/publish.mjs`, pushes the media
  to the `previews` branch (one directory per open PR, force-with-lease,
  closed PRs dropped), and rewrites the PR description block. Fork pull
  requests hold a read-only token regardless, so `publish` skips them.
- The artifact is untrusted because `record` ran the PR's code. `publish`
  copies only plain-named `.png`/`.jpg`/`.jpeg`/`.mp4`/`.webm` files under
  200 MiB (no HTML, scripts, symlinks, nested paths, or anything outside
  the output directory), and reduces the manifest to known fields with
  one-line plain text, so no artifact value can inject markup, close the
  preview block, or break a link. `publish.test.mjs` pins that boundary and
  the `test` job in `ci.yml` runs it, so a change that weakens it fails CI
  before it can reach `publish`.

One-time setup: enable GitHub Pages on the repository (Settings → Pages →
deploy from the `previews` branch, root). The Actions token cannot enable
Pages, so an admin does this once. Until then the block still works: the
screenshots link `raw.githubusercontent.com` and only the video player
page needs Pages. The workflow is informational — never add it to the
required branch-protection checks.

## Project site

The website at <https://tg-drive.blahaj.uk/> is plain static
files in `site/` (HTML, CSS, a little JS). Its images come
from `assets/icon.png` and `assets/screenshot.png`, the same files the
README shows. `.github/workflows/site.yml` runs on pushes to `main` that
touch them (or by hand) and calls `site/publish.mjs publish`, which
replaces the root of the `previews` branch while keeping the UI preview's
`pr-*/` directories (ADR 0040). The UI preview never overwrites the site's
`index.html`.

The showcase is a live demo on wide screens (ADR 0041): the real frontend
built with `bun run build:demo` (`frontend/demo.html`, `src/demo/`) runs
`App` in demo mode on the screen tests' in-memory backend, filled with the
public sample files in `src/demo/samples.ts`. `site.js` loads it into an
iframe only when the showcase scrolls near; the screenshot is only the
fallback for narrow screens, no JavaScript, or a demo that fails to start. The site
workflow also runs on `frontend/**` changes and builds the demo before
publishing, so the demo always matches `main`.

Preview locally:

```sh
(cd frontend && bun run build:demo)
node site/publish.mjs build /tmp/td-site
python3 -m http.server -d /tmp/td-site 8765
```

## Local checks

```sh
make goreleaser-check
make snapshot
```

## Asset names

Archives follow the `archives.name_template` in `.goreleaser.yaml`
(<span v-pre><code>{{ .ProjectName }}_{{ .Os }}_&lt;arch&gt;</code></span>, where amd64 renders as `x86_64` and
the macOS universal binary renders as `universal`):

```text
td_darwin_universal.tar.gz
td_darwin_x86_64.tar.gz
td_darwin_arm64.tar.gz
td_linux_x86_64.tar.gz
td_linux_arm64.tar.gz
td_windows_x86_64.zip
td_windows_arm64.zip
```

Packages use GoReleaser's default nfpm name template. For tag `v1.2.3`:

```text
td_1.2.3_linux_amd64.deb
td_1.2.3_linux_arm64.deb
td_1.2.3_linux_amd64.rpm
td_1.2.3_linux_arm64.rpm
td_1.2.3_linux_amd64.apk
td_1.2.3_linux_arm64.apk
```

Signing, checksums, and SBOMs:

```text
checksums.txt
checksums.txt.sig
*.spdx.json
```

The td-gui artifacts (each with a `.sha256` sidecar), for tag
`v1.2.3`:

```text
td-gui_1.2.3_darwin_universal.dmg
td-gui_1.2.3_windows_x86_64-installer.exe
td-gui_1.2.3_linux_x86_64.AppImage
td-gui_1.2.3_linux_x86_64.AppImage.zsync
td-gui_1.2.3_linux_aarch64.AppImage
td-gui_1.2.3_linux_aarch64.AppImage.zsync
td-gui_1.2.3_linux_amd64.deb
td-gui_1.2.3_linux_arm64.deb
```

The arch names follow each ecosystem's convention: `amd64`/`arm64` for deb,
`x86_64`/`aarch64` for AppImage. The AppImage update information is
`gh-releases-zsync|thedavidweng|tg-drive|latest|td-gui_*_linux_<arch>.AppImage.zsync`.

Published download, executable and unpacked payload measurements are recorded
in [release size accounting](release-size-accounting.md). The Universal macOS
CLI name remains available for the installer and pull-based tap sync; adding
thin macOS archives does not remove the Linux downloads or packages.
