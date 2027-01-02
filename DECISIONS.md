# tg-drive Decisions

This document exists to prevent implementation drift. Do not replace these choices without opening a decision-changing issue.

## Product

- Build a CLI-first Telegram-backed file tree, with a desktop front end in the same module.
- Binary names are `td`, `td-gui`, and the companion `tdl` extension `tdl-tg-drive` (ADR 0065).
- One Telegram channel per initialized root.
- File move/rename stays within the selected channel.
- Indexed-directory move/delete commits each file independently, retains partial operation history, and requires explicit retries after cancellation or rate limits.
- Initialized roots select persisted channel bindings; each root retains one channel and a channel-scoped index/lock namespace.
- Dedupe reports duplicate indexed content and supports explicit, confirmed
  cleanup while retaining one hash group member; cleanup is index-verified by
  default with opt-in `--verify-remote` remote byte checks (ADR 0056, ADR 0065).
- Existing forum topics are logical roots with operation-scoped routing and same-topic records (ADR 0057); authenticated acceptance remains tracked in #24.
- Incremental `td sync` (including `--watch`), `td copy`, `td check`, `td probe`, named remotes (`remote:path`), declarative media `[[routes]]`, and human `td catalog` navigation provide the rclone-style backup workflow (ADR 0063, ADR 0065). WebDAV/FUSE share a pinned read-only subtree with loopback HTTP, native driver boundaries, and O(log N) multipart range seek (ADR 0059, ADR 0064). Pure-Go read-only media probing preserves bit-exact file bytes with zero `ffmpeg` and zero CGO (ADR 0063). Multi-account switching remains tracked in [issues](https://github.com/thedavidweng/tg-drive/issues).
- Empty directories are local-only and disappear after a full scan.

## Repository

- Module path: `github.com/thedavidweng/tg-drive`.
- Main package: `./cmd/td`.
- License: AGPL-3.0-only.
- Go version: 1.26.
- Package layout is `cmd/td`, `cmd/td-gui`, `cmd/tdl-tg-drive`, `frontend/`, `internal/{app,gui,service,transfer,config,output}`, `core/*`, and `adapters/*`.

## CLI

- CLI framework: Cobra.
- Human output is default.
- `--json` produces stable JSON envelopes.
- JSON success and error envelopes are global and invariant.
- Logs and prompts go to stderr.
- JSON output goes to stdout.
- Environment prefix is `TD_` only.
- `--verbose` diagnostics go to stderr and never include secrets (ADR 0023).
- Config, session, and database files are owner-only (ADR 0023).

## Telegram

- Use MTProto user login through `gotd/td` and reuse `github.com/iyear/tdl/core` (`core/dcpool`, `core/downloader`, `core/middlewares/{recovery,retry,takeout}`) directly as a pure-Go library inside `adapters/native/telegramgotd` (never shelling out to `tdl` CLI), with multi-DC pooling (`pool_size` default 8) and no global 20 ms part-pacing lock (ADR 0062).
- Require `TD_API_ID`, `TD_API_HASH`, and phone login.
- Do not use Bot API for storage operations.
- Treat Telegram behavior as capability-based.
- `td doctor` reports edit/delete/upload/invite capabilities.
- Caption edit on old messages is not assumed.
- Only idempotent RPCs are retried after transient server errors; sends,
  edits, and deletes are never replayed (ADR 0023).
- File upload limit is dynamically fetched from `help.getAppConfig` (`upload_max_fileparts_default` = 4000 × 512 KiB = `2,097,152,000` bytes Free; `upload_max_fileparts_premium` = 8000 × 512 KiB = `4,194,304,000` bytes Premium). Files exceeding the upload limit split into streaming `io.SectionReader` multipart uploads (default `1950 MiB` Free / `3900 MiB` Premium, ADR 0062, ADR 0064).

## Storage

- SQLite is a cache and operation index.
- Telegram messages are the recoverable source via 3-layer zero-DB recovery: L0 discussion-pinned `td-snapshot:v1` (`.jsonl.zst`), L1 authoritative per-post discussion comments (`td-manifest:v1`, `td-album:v1`, `td-multipart:v1`), and L2 heuristic bare-channel adoption (ADR 0064).
- Use WAL.
- Use foreign keys.
- Use `files.node_id on delete set null`.
- Use partial unique indexes for active and pending paths, and key Telegram message identity on `(channel_id, media_carrier, message_id)` so discussion-carried sidecars never collide with channel post IDs (ADR 0064).
- Use `operation_locks` with path-level keys.
- Use one lock namespace: `path:<channel_id>:<canonical_path>`.

## Paths

- Canonical paths are NFC-normalized UTF-8 POSIX paths.
- Canonical paths are case-sensitive.
- Canonical paths always begin with `/`.
- Reject `.` and `..` segments.
- Reject file-vs-directory conflicts.
- If `td mv file existing-dir`, move into the directory using the source basename.

## Manifest and caption

- Machine reconstruction uses `td-manifest:v1` / `td-album:v1` / `td-multipart:v1` comment records first (with L0 `td-snapshot:v1` fast cold-start when not running `--full`), then legacy `td:v1` captions and in-channel replies — never hashtags (ADR 0018, ADR 0064).
- Machine records and media-profile sidecar files live in the linked discussion group's comment threads (ADR 0018, ADR 0064; forum roots fall back to same-topic channel messages).
- Modern media captions use a two-zone UTF-16 budget with native `tg.MessageEntityBlockquote{Collapsed: true}`: visible header (`<= 256` UTF-16 units) plus collapsed specs, sidecar hint, and multipart `cat` assembly hint (ADR 0063).
- A Telegram media album or multipart group is one human post and one machine inventory: human caption on the first item, one `td-album:v1` or `td-multipart:v1` comment on the anchor member's thread.
- New captions never include the remote parent path or path-derived `#td_*` tags. Existing modern captions can be cleaned with `td repair --captions`; legacy `td:v1` caption carriers are preserved.
- Media caption budget is 1024 UTF-16 code units with 16-unit margin.
- Text manifest budget is 4096 UTF-16 code units with 16-unit margin.
- Minimal caption overflow returns `ERR_CAPTION_TOO_LONG` (legacy caption carrier only).
- Path-derived tags remain index and discussion-manifest data; they are not an authoritative storage model or a modern caption surface.

## Slugs and hashtags

- Hashtags are native Telegram UX helpers.
- Hashtags are not the authoritative storage model.
- Slugs use pinyin for Chinese, unidecode for other Unicode, and BLAKE3 suffixes.
- Runtime slug suffix is 8 base32 characters, then 13, then 26 on collision; still colliding fails with `ERR_SLUG_COLLISION`. Readable prefix is at most 24 characters.
- `path_segment_slugs` stores segment slug mappings.
- `path_tags` stores per-file final tag chains.

## Release

- Use GitHub Actions.
- Use release-please for release PRs and changelog.
- Use GoReleaser v2 for artifacts.
- Publish darwin/linux/windows archives.
- Publish deb/rpm/apk packages through nfpm.
- Publish Homebrew cask to `thedavidweng/homebrew-tap`.
- Sign checksums with cosign.
- Generate SBOMs with syft.

- Encrypted archives use age X25519 recipients and a versioned tar manifest; names and hashes stay inside ciphertext. Private identities belong to the user and are never stored in remote/index/config state. Restore authenticates the entire stream before exclusive native directory publication (ADR 0060).
