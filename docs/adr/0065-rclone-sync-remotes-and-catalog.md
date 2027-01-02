# 0065: Rclone-style sync, named remotes, catalog navigation, and tdl extension

## Status

Accepted. Replaces ADR 0058 (removed) and supersedes ADR 0056's mandatory-download verification default; extends ADR 0004, ADR 0050, and ADR 0054.

## Context

The earlier `td watch` design (ADR 0058) re-read local files and downloaded remote bytes on every polling pass to detect drift, lacked filter rules, had no dry-run plan surface, and used a separate `watch_checkpoints` table disconnected from one-shot directory sync. Similarly, `td dedupe --delete` unconditionally streamed every remote duplicate's bytes even when the local index was fresh.

Users backing up multi-terabyte media libraries need an rclone-familiar workflow: named remotes (`media:/movies`), declarative profile-aware routes, fast incremental `sync` and `copy` driven by local metadata without downloading remote bytes, safe `--dry-run --json` plans with deletion guards, offline `check`, human-browsable channel catalogs, and first-class interoperability for existing `tdl` users.

## Decision

### 1. Named remotes, `remote:path` addressing, and declarative routes

- Add `[remotes.<name>]` sections in `config.toml` mapping a short remote alias to a bound channel/topic and default profile/root. Remote names are 2–64 ASCII characters (`[A-Za-z0-9_-]`, starting with a letter) so `remote:path` never collides with single-letter Windows drive paths (`C:\...`).
- Commands accept `remote:path` selectors alongside the existing `--channel` and `--root` flags. Combining `remote:path` with an explicit `--channel` or `--root` fails fast with `ERR_FLAG_CONFLICT` (exit 2).
- Add declarative `[[routes]]` entries in `config.toml` binding a local directory, a remote destination (`remote:path`), a media profile (`raw`, `books`, `music`, `video`, `photos`), optional per-route ignore rules, and optional sync defaults so `td sync` can run named or all configured routes consistently.

### 2. Rclone-style command surface

- **`td sync <src> <dst>`** — one-way incremental mirror (local→remote or remote→local) with optional `--delete`, `--transfers N`, `--checksum`, `--size-only`, `--dry-run`, `--confirm`, `--max-delete N`, `--allow-empty-source`, and `--watch` (`--interval 30s`, `--settle 2s`). Replaces `td watch`.
- **`td copy <src> <dst>`** — auto-recursive, non-deleting incremental copy sharing the exact sync engine, filters, bundling, and media probing (`td cp` and `td get` remain preserved for compatibility).
- **`td check <src> <dst>`** — index-first parity verification reporting missing, extra, size-mismatched, and hash-mismatched paths without downloading remote bytes; pass `--download` to opt into streaming remote byte verification. Mismatches fail with `ERR_CHECK_MISMATCH` (exit 5).
- **`td probe <local...>`** — offline media probing, bundle/multipart planning, and caption preview (ADR 0063).
- **`td dedupe`** — defaults to index-verified duplicate detection and cleanup (locking paths and re-reading indexed hashes/sizes) instead of downloading every remote copy; pass `--verify-remote` to opt into streaming remote BLAKE3 verification before deletion.

### 3. Fast incremental comparison and shared filter engine

- Track synced local/remote metadata in SQLite `sync_state` (migration 9, ADR 0064).
- **Comparison modes:** default `size+mtime` skips unchanged files in O(1) without hashing or remote RPCs; when `size` matches and `mtime` drifted, compute a lazy single-file local BLAKE3 digest and compare against the indexed remote hash before deciding to upload. `--checksum` compares BLAKE3 hashes across all files; `--size-only` compares sizes only. Remote bytes are never downloaded during sync comparison.
- **Shared filter engine:** `--include`, `--exclude`, `--exclude-from`, directory-scoped `.tgignore` files, and `--no-default-ignore`. Built-in defaults exclude `.DS_Store`, `._*`, `Icon\r`, `Thumbs.db`, `desktop.ini`, `.Spotlight-V100`, `.Trashes`, `#recycle`, `@eaDir`, `*.part`, `*.crdownload`, and `.tgignore`.
- **Filesystem edge cases:** symlinks and special files are skipped cleanly and recorded in the `ignored` summary unless `--strict-symlinks` is set (which fails with `ERR_PATH_INVALID`). macOS NFD filenames are automatically normalized to NFC for canonical path matching. Zero-byte regular files are handled cleanly without uploader errors.

### 4. Structured dry-run plans and safety gates

- `td sync --dry-run --json` (and `td copy --dry-run --json`) executes real index-backed planning and returns a structured diff plan containing `summary`, `actions`, `bundles`, and `requires_confirm`.
- **Confirmation rule:** `--confirm` is required if and only if the plan mutates or deletes existing remote content (`update > 0 || delete > 0`). Purely additive uploads (`create`-only) do not require `--confirm`.
- **Safety limits (`ERR_SAFETY_LIMIT`, exit 10):**
  - `--max-delete N` aborts before any mutation if planned deletions exceed `N`.
  - Syncing from an empty local source directory when the remote target has active files aborts unless `--allow-empty-source` is explicitly passed (protecting against unmounted external disks wiping a channel).
- `--transfers N` runs concurrent file transfers bounded by the shared transport pool (ADR 0062).

### 5. Human catalog navigation

- **`td catalog update`** builds and maintains a pinned directory table of contents inside the channel using private `t.me/c/<ch>/<msg>` deep links inside collapsed blockquotes (`tg.MessageEntityBlockquote{Collapsed: true}`). When the TOC exceeds Telegram's 4096 UTF-16 unit text message limit, it pages cleanly into linked sub-index posts.
- **`td catalog publish --telegraph --confirm`** is an opt-in command that publishes a disposable Telegraph Instant View catalog page for human browsing. Because Telegraph pages are external and public by URL, `--confirm` is mandatory and Telegraph output is never treated as an authoritative storage record.

### 6. Companion `tdl` extension

- Ship `cmd/tdl-tg-drive` using `github.com/iyear/tdl/extension` so native `tdl` users can invoke `tg-drive` workflows directly through `tdl` while reusing `tg-drive`'s core service, index, and session/API surface without duplicating business logic.

## Consequences

- `td watch` and `watch_checkpoints` are removed cleanly with no legacy compatibility burden; `td sync --watch` provides continuous synchronization on the same incremental engine.
- Routine `sync`, `copy`, `check`, and `dedupe` runs consume zero remote download bandwidth by default, making multi-terabyte backups practical on home connections.
- Safety gates prevent accidental channel wipes from unmounted drives or broad filter mistakes, while dry-run plans make every action inspectable before confirmation.
- `cmd/tdl-tg-drive` becomes an additional binary target in the module sharing `internal/*` and `core/*`.
