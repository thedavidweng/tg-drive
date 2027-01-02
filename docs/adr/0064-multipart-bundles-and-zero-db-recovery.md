# 0064: Streaming multipart, logical bundles, and 3-layer zero-DB recovery

## Status

Accepted. Supersedes conflicting clauses of ADR 0013, ADR 0014, ADR 0017, ADR 0018, ADR 0027, ADR 0028, ADR 0029, ADR 0046, and ADR 0059.

## Context

Three structural gaps blocked `tg-drive` from backing up real media libraries cleanly and recovering them quickly on a fresh machine:

1. **Hard single-file size wall.** Files larger than Telegram's MTProto upload ceiling (`2,097,152,000` bytes Free / `4,194,304,000` bytes Premium) failed with `ERR_FILE_TOO_LARGE`. Users had to manually split archives on disk, doubling local scratch space and breaking transparent download, WebDAV, FUSE, and preview playback.
2. **Timeline clutter from sidecar files.** Media directories routinely contain subtitles (`.srt`, `.ass`), artwork (`poster.jpg`, `fanart.jpg`, `cover.jpg`), metadata (`.nfo`, `.opf`), lyrics (`.lrc`), and rip sheets (`.cue`, `.log`). Publishing each sidecar as a top-level channel post flooded the channel timeline.
3. **Slow cold-start recovery.** Rebuilding the local SQLite cache on a new device required scanning the entire channel and discussion history from message 1, even when a recent verified index state could have bootstrapped the database in seconds.

## Decision

### 1. Byte-level streaming multipart (zero scratch disk)

- Files exceeding the active upload limit are sliced virtually via `io.SectionReader` over a single file descriptor (ADR 0062) into `N` contiguous parts of `part_size_bytes` (default `1950 MiB` Free / `3900 MiB` Premium, final part holds the remainder). No temporary split files are written to local disk.
- Each part carries a semantic filename `<name>.part01ofNN` (2-digit zero-padded for `N < 100`, 3-digit zero-padded for `N >= 100`) and shares the primary asset's cover/poster `Thumb`.
- Parts publish in Media Group bubbles of 2–10 parts (`sendMultiMedia`). When `N > 10`, consecutive groups link to each other via private `t.me/c/<ch>/<msg>` links; a trailing lone part (`N mod 10 == 1`) publishes as a single message.
- The anchor post (Part 0) carries the human two-zone caption (ADR 0063) including manual `cat` assembly instructions so the file remains recoverable even without `td`.
- **Authoritative `td-multipart:v1` discussion comment.** Posted on the anchor post's discussion thread (or same-topic reply on forum roots). Contains a header (`path`, `size`, `hash`, `mime`, `parts`, optional `tags`, optional `groups`) followed by `0..N-1` part lines:
  `<idx> <msg_id> <bytes> <part_hash|->`
  To fit within Telegram's 4096 UTF-16 text budget (up to ~170 parts in a single comment), serialization applies deterministic progressive shedding: drop `tags` first, then per-part hashes (emitting `-`), then `groups`. Deletion tombstones use `td-multipart:v1 deleted=true`.
- **Transparent reassembly and O(log N) range seek.**
  - `td get` streams parts sequentially into the destination while verifying the whole-file BLAKE3 digest.
  - `App.ReadPreviewRange` and the pinned `ReadTree` (ADR 0046, ADR 0059) map any `[offset, length]` byte range across `file_parts` via binary search on `byte_offset` in O(log N) time with 0 Telegram RPCs on `Open`. This transparently enables `td webdav`, `td mount`, and GUI media previews over multipart files.

### 2. Logical bundles and sidecars-in-comments

- Under media profiles (`video`, `books`, `music`), sidecar files (`.srt`, `.ass`, `.ssa`, `.sub`, `.idx`, `.sup`, `.nfo`, `poster.jpg`, `fanart.jpg`, `clearlogo.png`, `.opf`, `cover.jpg`, `.lrc`, `.lrcx`, `.cue`, `.log`) belonging to a primary asset are uploaded as media replies inside the primary asset's linked discussion thread via `UploadThreadMedia`.
- Each sidecar records `media_carrier='discussion'` and its own `td-manifest:v1` comment containing `carrier=discussion`, `media_msg=<S>`, and `bundle_post=<P>` (the anchor post ID in the channel).
- Main channel timelines display only primary media assets, while `td ls`, `td tree`, `td get -r`, `td sync`, `td webdav`, and `td mount` expose and restore every sidecar losslessly at its exact original canonical path.
- Forum roots have no separate linked discussion group, so sidecars fall back to same-topic messages (`media_carrier='channel'`).
- Channel and discussion message ID spaces are independent; `files` uniqueness, scan reconciliation, and mutations key on `(channel_id, media_carrier, message_id)`.

### 3. 3-Layer zero-DB recovery

- **L0 — Fast Cold Start (`td-snapshot:v1`).** Periodically (and after sync/scan milestones), `tg-drive` publishes a compressed JSONL snapshot (`.jsonl.zst` using `github.com/klauspost/compress/zstd`) pinned in the linked discussion group (or topic on forum roots). The snapshot encodes active `files`, `file_parts`, `path_segment_slugs`, and `(chan_cursor, disc_cursor)` alongside a BLAKE3 integrity digest. Decompression enforces strict safety bounds: max `64 MiB` compressed input and max `512 MiB` decompressed output (zstd-bomb guard). On a fresh database, `td init --bind-channel` and `td scan` load the verified snapshot and replay only the incremental delta from `(chan_cursor, disc_cursor)` in seconds. `td scan --full` always bypasses L0 and rebuilds directly from L1/L2.
- **L1 — Authoritative Source of Truth.** Per-post discussion comments (`td-manifest:v1`, `td-album:v1`, `td-multipart:v1`) remain the canonical recoverable truth, evaluated under strict reconciliation precedence: sticky caption tombstone > discussion comment record > legacy `td:v1` caption > legacy in-channel reply.
- **L2 — Heuristic Bare-Channel Adoption.** Pass 4 of scan/adopt detects unmanaged media without manifests, including contiguous `.partNNN` or `.partXXofYY` filename runs spanning one or more `grouped_id`s, allowing bare Telegram channels to be adopted into a managed drive.

### 4. SQLite schema migration 9

Migration 9 runs atomically in a single transaction, preserves all existing bindings, files, transfers, and operation history, and applies:

- Create `file_parts (file_id, part_index, message_id, size, byte_offset, content_hash)` with foreign key to `files(id) on delete cascade` and primary key `(file_id, part_index)`.
- Add columns to `files`: `media_carrier text not null default 'channel'`, `bundle_primary_msg_id integer`, `part_count integer not null default 1`, and `local_mtime integer`.
- Replace `idx_files_channel_message` with `idx_files_channel_carrier_message` unique on `(channel_id, media_carrier, message_id) where message_id is not null`, and add `idx_files_bundle_primary` on `(channel_id, bundle_primary_msg_id) where bundle_primary_msg_id is not null`.
- Add `snapshot_message_id integer` to `scan_state`.
- Create `sync_state` for fast incremental sync tracking (ADR 0065).
- Drop legacy `watch_checkpoints` (`drop table if exists watch_checkpoints`).

## Consequences

- Arbitrary file sizes (multi-gigabyte archives, remuxes, backups) upload, download, seek, and mount seamlessly without local scratch duplication.
- Channel feeds stay human-browsable while preserving 100% of subtitle, artwork, and metadata sidecars at their exact original paths.
- Cold-start recovery on a new machine drops from a full history walk to downloading one compressed snapshot plus incremental deltas, while preserving full L1/L2 rebuilds as a zero-trust fallback.
- Deleting a primary asset cleanly retires or re-homes its discussion-carried sidecars under the same operation lock scope.
