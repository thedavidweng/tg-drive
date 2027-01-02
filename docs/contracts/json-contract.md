# JSON contract

All JSON command output uses an envelope.

## Success

```json
{
  "ok": true,
  "data": {},
  "meta": {
    "command": "cp",
    "duration_ms": 125,
    "schema_version": "2026-11-01",
    "request_id": "...",
    "warnings": []
  }
}
```

## Error

```json
{
  "ok": false,
  "error": {
    "code": "ERR_CODE",
    "message": "human readable message",
    "category": "api",
    "retryable": true,
    "retry_after_ms": 5000,
    "details": {}
  },
  "meta": {
    "command": "cp",
    "duration_ms": 10,
    "schema_version": "2026-11-01",
    "request_id": "..."
  }
}
```

`ERR_TELEGRAM_RATE_LIMITED` errors carry machine-readable retry hints in
`details`:

```json
{
  "ok": false,
  "error": {
    "code": "ERR_TELEGRAM_RATE_LIMITED",
    "message": "telegram rate limited this account: retry after 23h41m26s (at 2026-07-26 13:15 PDT)",
    "details": {
      "retry_after_seconds": 85286,
      "retry_at": "2026-07-26T20:15:00Z"
    }
  }
}
```

`ERR_SESSION_LOCKED` (category `internal`, retryable, exit code 5) means
another process holds the Session lock on the same Telegram session file and
did not release it within `locks.session_wait_seconds`. `details.wait_seconds`
is the bound that passed. Commands that read only the local index never take
the Session lock, so they never return this code.

```json
{
  "ok": false,
  "error": {
    "code": "ERR_SESSION_LOCKED",
    "message": "the Telegram session is in use by another td process; waited 30s, retry when it finishes",
    "category": "internal",
    "retryable": true,
    "details": {
      "wait_seconds": 30
    }
  }
}
```

`ERR_CANCELLED` (category `cancelled`, `retryable: true`) reports a command
stopped by SIGINT or SIGTERM. Retrying is safe: a large upload resumes from
its confirmed parts.

`ERR_TRANSFER_NOT_FOUND` (category `validation`, exit code 2) means no
Transfer has the ID `td transfers show` was given.

Directory move errors after an operation starts include `operation_id`,
`from`, `to` (the resolved destination), `moved`, `failed`, and `remaining`
in `error.details`. The counts cover indexed files; `remaining` includes
failed and unattempted files. `operation_id` identifies a durable
`directory_move_operations` row. Retrying the same source and requested
destination preserves the resolved destination of the latest unfinished
operation and creates a new history row. Successful `mv` output is unchanged.

Directory deletion reports durable progress in the success result or error
details.

## Sync and copy

`td sync --dry-run --json` and `td copy --dry-run --json` run real index-backed
planning and emit a structured diff plan without mutating Telegram:

```json
{
  "ok": true,
  "data": {
    "dry_run": true,
    "source": "~/Library/Movies",
    "destination": "media:/movies",
    "profile": "video",
    "summary": {
      "create": 2,
      "update": 1,
      "delete": 0,
      "unchanged": 40,
      "ignored": 3,
      "bytes_to_transfer": 5368709120
    },
    "requires_confirm": true,
    "actions": [
      {"op": "create", "path": "/movies/Film (2024)/Film.mkv", "size": 5368600000, "part_count": 3, "carrier": "channel"},
      {"op": "create", "path": "/movies/Film (2024)/Film.en.srt", "size": 109120, "carrier": "discussion", "bundle_primary": "/movies/Film (2024)/Film.mkv"},
      {"op": "update", "path": "/movies/Film (2024)/poster.jpg", "size": 184320, "carrier": "discussion"}
    ],
    "bundles": [
      {"primary": "/movies/Film (2024)/Film.mkv", "sidecars": ["/movies/Film (2024)/Film.en.srt", "/movies/Film (2024)/poster.jpg"]}
    ]
  }
}
```

`requires_confirm` is `true` iff `summary.update > 0 || summary.delete > 0`.
Live `td sync --json` / `td copy --json` emits the executed counts (`created`,
`updated`, `deleted`, `unchanged`, `ignored`, `failed`, `errors`). With
`td sync --watch --json`, each completed pass emits one `sync` success envelope
sharing `meta.request_id`.

Safety limit violations (`--max-delete` exceeded or empty local source against a
non-empty remote without `--allow-empty-source`) return `ERR_SAFETY_LIMIT`
(category `safety`, exit code 10) with structured `details`:

```json
{
  "ok": false,
  "error": {
    "code": "ERR_SAFETY_LIMIT",
    "message": "planned 12 deletions exceed --max-delete=5",
    "category": "safety",
    "retryable": false,
    "details": {
      "reason": "max_delete_exceeded",
      "planned_deletes": 12,
      "max_delete": 5
    }
  }
}
```

## Check

`td check <src> <dst> --json` reports index-first parity (or remote-verified
parity with `--download`):

```json
{
  "ok": true,
  "data": {
    "source": "~/Library/Books",
    "destination": "books:/books",
    "mode": "index",
    "matched": 120,
    "missing_in_dest": [],
    "extra_in_dest": [],
    "size_mismatch": [],
    "hash_mismatch": [],
    "ignored": 2
  }
}
```

When any discrepancy exists, `td check` fails with `ERR_CHECK_MISMATCH`
(exit code 5) carrying the mismatch arrays in `error.details`.

## Probe

`td probe <local...> [--profile <profile>] --json` runs pure-Go header probing
offline and returns per-file metadata, delivery plan, caption preview, and
advisory hints:

```json
{
  "ok": true,
  "data": {
    "profile": "video",
    "items": [
      {
        "source": "./Film.mp4",
        "kind": "video",
        "size": 1073741824,
        "delivery": {
          "as": "video",
          "supports_streaming": false,
          "part_count": 1,
          "carrier": "channel",
          "thumb_source": "./poster.jpg"
        },
        "metadata": {
          "width": 1920,
          "height": 1080,
          "duration_seconds": 5400,
          "faststart": false
        },
        "caption_preview": {
          "visible": "Film (2024) [1080p]",
          "collapsed": "1920x1080 · 1h30m · 1.0 GiB",
          "utf16_units": 48
        },
        "hints": ["faststart: false (moov atom follows mdat; bytes preserved untouched)"]
      }
    ]
  }
}
```

## Catalog

`td catalog update --json` returns the pinned channel TOC post IDs and page
count:

```json
{
  "ok": true,
  "data": {
    "channel_id": "123456789",
    "pinned_message_id": 9001,
    "sub_index_message_ids": [9002],
    "entries": 148
  }
}
```

`td catalog publish --telegraph --confirm --json` returns the disposable
Instant View URL alongside `authoritative: false`.

## Dedupe

`td dedupe [remote-path]` is read-only unless `--delete --confirm` is passed.
The destructive result retains the lexicographically first path in each
duplicate group and reports completed retirements:

```json
{
  "ok": true,
  "data": {
    "path": "/docs",
    "groups": 1,
    "retained": 1,
    "deleted": 1,
    "deleted_paths": ["/docs/copy.txt"],
    "reclaimable_bytes": 1024,
    "verified_remote": false
  }
}
```

Cleanup locks all group paths and rechecks indexed hashes and sizes before the
first Telegram mutation (ADR 0065). Pass `--verify-remote` to opt into
streaming each member's remote bytes through BLAKE3 prior to mutation
(`verified_remote: true`). A changed or missing keeper/duplicate stops cleanup.
Files without hashes are untouched. Locks coordinate cooperating td operations;
they cannot prevent out-of-band Telegram edits after verification.

`groups` and `retained` describe the plan; `deleted` and `deleted_paths` report
completed retirements. On failure these progress fields are in `error.details`,
alongside the original error's details (including FloodWait retry information).
The cleanup root is recorded as `error.details.dedupe_path`; an underlying
failure's `error.details.path` remains the failed member path when present.
Cleanup stops at the first error and never automatically retries.

Deletion follows `delete.mode` and the existing album retirement rules.
`reclaimable_bytes` is the audit estimate, not measured storage freed;
tombstones keep media bytes. A remote success followed by an index commit
failure may be absent from the reported completed count. Run `td scan --full`
to reconcile that window before explicitly retrying. No dedupe batch history
or automatic crash replay is persisted.

## Delete result

```json
{
  "ok": true,
  "data": {
    "path": "/docs/report.pdf",
    "mode": "delete",
    "stale_manifest": true
  }
}
```

For a directory, `deleted`, `failed`, and `remaining` are included when
non-zero. They count indexed files, not directory nodes. `failed` counts
attempted files that failed; `remaining` includes both the failed files still
active in the index and the unattempted files:

```json
{
  "ok": true,
  "data": {
    "path": "/docs",
    "mode": "delete",
    "operation_id": "550e8400-e29b-41d4-a716-446655440000",
    "deleted": 3
  }
}
```

When a later mutation fails, the same counts are present in `error.details`;
the already deleted rows are durable and the command is safe to retry. The
`operation_id` identifies a durable `directory_delete_operations` row; its
latest counters and failed path remain available in the local index after the
command exits.

When a directory mutation's Telegram call returns cancellation, the command
reports `ERR_CANCELLED` with its operation ID and partial counters.
A media mutation rejected with a Telegram flood wait
reports `ERR_TELEGRAM_RATE_LIMITED`, retaining `retry_after_seconds` and
`retry_at` alongside those counters. The command stops rather than retrying the
rejected remote call automatically.

`mode` is `delete` or `tombstone`; album members are always deleted, so they
report `delete`. `stale_manifest` is present only when the file's machine
record was left stale on Telegram: a per-file `td-manifest:v1` record that
could not be deleted or redacted, or a `td-album:v1` inventory that could not
be rewritten (or deleted with the last member). A tombstone whose comment
edit fails falls back to a tombstone caption on the media post; that caption
outranks the live comment during scans, so the result is not stale.

Without `--allow-stale-manifest`, a stale record fails `td rm` with
`ERR_TELEGRAM_RPC` (exit code 4) after the file is already removed and its
row marked deleted, so rerunning the same `td rm` fails with
`ERR_REMOTE_NOT_FOUND`. `details` reports that outcome (ADR 0044):

```json
{
  "ok": false,
  "error": {
    "code": "ERR_TELEGRAM_RPC",
    "message": "/docs/report.pdf was removed, but manifest reply 42 could not be redacted: ...; pass --allow-stale-manifest to accept a stale record",
    "details": {
      "path": "/docs/report.pdf",
      "mode": "delete",
      "stale_manifest": true,
      "manifest_message_id": 42
    }
  }
}
```

## Version

```json
{
  "ok": true,
  "data": {
    "version": "0.1.0",
    "commit": "abc123",
    "date": "2026-07-02T00:00:00Z",
    "built_by": "goreleaser"
  }
}
```

## Upload result (single file)

```json
{
  "ok": true,
  "data": {
    "path": "/Pictures/2024/beach.jpg",
    "channel_id": "123456789",
    "message_id": 8821,
    "manifest_message_id": null,
    "size": 2482911,
    "hash": "blake3:fullhexvalue",
    "invite_link": "https://t.me/+Abc123"
  }
}
```

The `invite_link` field is omitted when the channel has no public/join link.
`manifest_message_id` is the machine record's message id; since ADR 0018 it
lives in the linked discussion group's comment thread for ordinary channels (the row's
`manifest_chat_tg_id` records the peer), so the id is not addressable in the
drive channel itself. For forum roots it is a reply in the selected topic in
the same forum peer; the topic boundary is part of the persisted binding.

A retry that adopted a pending upload and sent only its unconfirmed parts adds
`"resumed": true` (files above 10 MB; the identity — size and content hash —
must match the interrupted attempt). Multipart uploads add `part_count` and
`part_message_ids` (with `message_id` set to the anchor Part 0 post). Sidecars
stored in a primary post's discussion thread report `"media_carrier": "discussion"`
and `bundle_primary_msg_id` (ADR 0064).

## Status

`td status` succeeds before `td init`:

```json
{
  "ok": true,
  "data": {
    "initialized": false,
    "authenticated": true,
    "user_id": 42,
    "display_name": "Test User",
    "channels": [],
    "db_path": "/home/you/.local/share/tg-drive/local_cache.db"
  }
}
```

Once a channel is bound it adds the selected channel and index counters:

```json
{
  "ok": true,
  "data": {
    "initialized": true,
    "channel_id": "1001",
    "channel": {"channel_id": "1001", "title": "Pictures [TD]", "local_root": "/home/you/Pictures"},
    "channels": [{"channel_id": "1001", "title": "Pictures [TD]", "local_root": "/home/you/Pictures"}],
    "files": {"active": 12, "deleted": 1},
    "last_scan_at": "2026-08-14T22:17:54Z",
    "last_full_scan_at": "2026-08-14T22:17:54Z",
    "last_scanned_message_id": 16,
    "scan_errors_pending": 0,
    "orphaned": 0,
    "stale_pending": 0,
    "stale_locks": 0,
    "upload_states": 0,
    "upload_limit_bytes": 2097152000,
    "db_path": "/home/you/.local/share/tg-drive/local_cache.db"
  }
}
```

`authenticated`, `user_id`, and `display_name` are omitted when Telegram is
unreachable. JSON paths are absolute; human output abbreviates the home
directory to `~`.

## Init

`td init` reports the bound channel and the result of its initial full scan:
`indexed_files` (active files found in the channel) on success, or
`scan_error` (message) when the scan failed and `td scan --full` should be
rerun. A re-run on an already bound root returns `already_initialized: true`
instead.

## Doctor

Every check is `pass`, `warn`, `fail`, or `unknown` (not checked, usually
because an earlier check failed). `hints` carries a fix for non-passing
checks. Checks: `config`, `session_file`, `file_permissions`, `auth`, `db`,
`db_wal`, `channel`, `history_read`, `upload`, `delete`, `invite_link`,
`edit_old_caption`, `discussion`, `file_size_limit`, `caption_counter`,
`path_codec`, `saved_history`, `saved_delete`.

`td doctor` includes the Saved Messages capabilities in both the human checks
and JSON data:

```json
{
  "ok": true,
  "data": {
    "checks": {
      "saved_history": "pass",
      "saved_delete": "pass"
    },
    "saved_history_ok": true,
    "saved_delete_ok": true
  }
}
```

`saved_history_ok` gates reading `td import saved`; `saved_delete_ok` reports
whether verified source cleanup is available. The values may be `false` or
absent from a partial/unknown capability probe.

## Upload result (multi-file album)

`td cp <local...> <remote-dir>` and `td cp --recursive` report aggregate
counters plus one entry per sent media group. A lone survivor after skips is
an ordinary single upload: it counts toward `uploaded` but appears in no
group.

```json
{
  "ok": true,
  "data": {
    "uploaded": 12,
    "skipped": 0,
    "errors": [],
    "albums": [
      {
        "grouped_id": 730001,
        "reply_message_id": 8835,
        "message_ids": [8821, 8822, 8823],
        "paths": ["/albums/one.bin", "/albums/two.bin", "/albums/three.bin"]
      }
    ],
    "channel_id": "-100123456789",
    "invite_link": "https://t.me/+Abc123"
  }
}
```

- `uploaded` / `skipped` / `errors` mirror the recursive counters; with the
  default fail policy a planning conflict aborts the whole command before any
  Telegram write, so `errors` stays empty on success.
- `albums` lists every media group in send order; each carries Telegram's
  `grouped_id`, the `td-album:v1` inventory message's id (a comment in the
  linked discussion group per ADR 0018, or a same-topic reply for forum roots), member message ids, and member
  paths. Empty (`[]`) when nothing grouped.
- `--recursive` emits the same shape plus its historical keys.

## NDJSON event stream

Long-running commands such as `td cp --events` emit one JSON envelope per
line (`td scan --events` is described under [Scan](#scan)). Every `td cp --events` form (single file, multi-file album, and
`--recursive`) runs as a Transfer and emits `transfer.stage` and
`transfer.progress` events, then the final `cp` line (or error envelope).
`td get --events` emits `transfer.stage` the same way, then the final `get`
line: downloads have no confirmed parts to report, so there is no
`transfer.progress`.

- `transfer.stage`: one each time the Transfer enters a stage: `queued`,
  then `hashing` (when the file is hashed), `uploading`, `downloading`,
  `publishing`, and finally `completed`, `failed`, or `cancelled`. A
  multi-item Transfer reports each stage once, the first time any of its
  items reaches it, even when the stored current stage later re-enters it.
- `transfer.progress`: one per confirmed upload part, in the order the
  parts confirm. A resumed upload reports only the parts it actually sends.

Both carry, in `data`, the Transfer as `td transfers show` returns it, at
the moment of the event. `transfer.progress` adds `part`, the confirmed
part: `file_name` (the name the upload carries on Telegram), `index`
(0-based), `size` (the part size in bytes), and `uploaded` / `total`, the
bytes confirmed so far and the size of the part's own file. For a
single-file upload these equal the Transfer's `bytes_done` /
`bytes_total`; for an album or recursive Transfer they describe the one
member being sent, while the Transfer itself counts items.

```json
{"ok":true,"data":{"id":"6f1c...","kind":"upload","stage":"queued","channel":"1001","source":"/home/me/big.bin","dest":"/big.bin","bytes_done":0,"bytes_total":12582912,"items_done":0,"items_total":1,"front_end":"cli","cancel_requested":false,"created_at":"2026-10-02T10:40:01.927632222Z","updated_at":"2026-10-02T10:40:01.927632222Z"},"meta":{"command":"transfer.stage","duration_ms":3,"schema_version":"2026-11-01","request_id":"..."}}
{"ok":true,"data":{"id":"6f1c...","kind":"upload","stage":"uploading","channel":"1001","source":"/home/me/big.bin","dest":"/big.bin","bytes_done":4194304,"bytes_total":12582912,"items_done":0,"items_total":1,"front_end":"cli","cancel_requested":false,"created_at":"2026-10-02T10:40:01.927632222Z","updated_at":"2026-10-02T10:40:02.104411873Z","part":{"file_name":"big.bin","index":0,"size":4194304,"uploaded":4194304,"total":12582912}},"meta":{"command":"transfer.progress","duration_ms":180,"schema_version":"2026-11-01","request_id":"..."}}
{"ok":true,"data":{"path":"/big.bin","message_id":1234,"size":12582912},"meta":{"command":"cp","duration_ms":4200,"schema_version":"2026-11-01","request_id":"..."}}
```

The Transfer fields in a `transfer.progress` line are a snapshot: the index
records byte progress at most every 250 ms, so its `updated_at` may lag
the part, while `bytes_done` already counts it.

Schema version `2026-10-03` removed the `cp.progress` event (ADR 0045).
`transfer.progress` carries every field it did: `file_name`, `part`
(now `part.index`), `part_size` (now `part.size`), `uploaded`, and `total`.

## Transfers

`td transfers show <id>` returns one Transfer (ADR 0033); `td transfers
list` returns `{"transfers": [...]}`, newest first, `[]` when none match.
`td transfers retry <id>` re-runs a `failed`, `cancelled`, or `interrupted`
Transfer and returns it once it ends, in the same shape; the Transfer keeps
its `id` and `created_at`, and the retrying process becomes its owner. A
retry of a `running` or `completed` Transfer fails with `ERR_USAGE`, an
unknown ID with `ERR_TRANSFER_NOT_FOUND`, and a failed re-run reports the
call's own error envelope, exactly as the equivalent `cp`/`get` would.
`--events` emits the `transfer.stage` and, for upload kinds,
`transfer.progress` events `td cp --events` emits — a resumed upload
reports only the parts it actually sends — then a final `transfers.retry`
line carrying the ended Transfer.

`td transfers watch --events` (or `--json`) streams `transfer.stage`
events — the same payload shape as `td cp --events` emits — for the
Transfers of every process, not just the watching one. The watch rereads
the index every 250 ms and reports what it observes: a Transfer already
running enters the stream at its current stage, and one that passes a
stage between two polls is reported at its later stage, so events may skip
stages. A Transfer that already ended when the watch started is history
and emits nothing. The stream runs until Ctrl-C, which closes it with the
usual `ERR_CANCELLED` error envelope (exit 130); without `--json` that
error is human text on stderr and the stdout stream holds `transfer.stage`
events only.

```json
{
  "ok": true,
  "data": {
    "id": "6f1c2a7e-3b0d-4c55-9a43-2f0a1b7c9d10",
    "kind": "upload",
    "stage": "cancelled",
    "channel": "1001",
    "source": "/home/me/big.bin",
    "dest": "/big.bin",
    "bytes_done": 2097152,
    "bytes_total": 12582912,
    "items_done": 0,
    "items_total": 1,
    "front_end": "cli",
    "cancel_requested": false,
    "created_at": "2026-10-02T10:40:01.927632222Z",
    "updated_at": "2026-10-02T10:40:02.610447301Z",
    "finished_at": "2026-10-02T10:40:02.610447301Z"
  }
}
```

- `id` is the Transfer ID, a UUID. `kind` is `upload`, `download`,
  `album_upload`, `recursive_upload`, or `recursive_download`.
- `stage` is `queued`, `hashing`, `uploading`, `downloading`, `publishing`,
  `completed`, `failed`, `cancelled`, or `interrupted`. A single-file
  Transfer only moves forward; an album or recursive Transfer can re-enter
  a working stage for a later group. Each visits the
  stages its kind has: an upload `hashing`, `uploading`, `publishing`; a
  download `downloading`. `completed`, `failed`, `cancelled`, and
  `interrupted` are terminal. `cancelled` ends a Transfer its owner
  cancelled — Ctrl-C on the owning command, or `td transfers cancel` from
  any process. `interrupted` ends one whose owner vanished mid-run: a
  reading process marks it once the Transfer's lease expires, and retrying
  it resumes from saved state.
- `channel` is the drive channel's Telegram ID. `source` and `dest` are the
  two ends of the Transfer: for uploads `source` is the absolute local path
  and `dest` the requested remote path; for downloads the reverse, with
  `dest` the absolute local path. An album upload's `source` is empty — its
  sources are many. Once a single-file Transfer completes, `dest` is the
  path actually written.
- `bytes_done` / `bytes_total` are byte progress, refreshed a few times a
  second while the Transfer runs; only single-file Transfers record them.
  `items_done` / `items_failed` / `items_total` count files: done includes
  skipped, and `items_failed` is omitted when nothing failed. A recursive
  Transfer's `items_total` grows as items report.
- `error_code` / `error_message` appear only on a `failed` Transfer and match
  the error envelope its command reported. A `cancelled` or `interrupted`
  Transfer carries no error.
- `front_end` is the front end that created it (`cli` or `gui`).
- `cancel_requested` is set by `td transfers cancel` or the GUI's Transfers
  tab; the owning process polls it on its lease heartbeat and ends the
  Transfer `cancelled`. A retry clears it when it takes the Transfer over,
  so the recorded request never cancels the new owner.
- Timestamps are RFC 3339 UTC; `finished_at` appears once the Transfer ended.

## Channel list

```json
{
  "ok": true,
  "data": {
    "channels": [
      {"id": 123456789, "title": "Pictures [TD]", "username": "", "invite_link": "https://t.me/+Abc123"}
    ]
  }
}
```

## Scan

```json
{
  "ok": true,
  "data": {
    "mode": "full",
    "channel": "123456789",
    "active": 1240,
    "deleted": 0,
    "invalid": 3,
    "missing": 0
  }
}
```

Incremental scans may include `full_scan_warning`. Cold-start scans that
bootstrapped from an L0 `td-snapshot:v1` artifact include `"snapshot_used": true`
(`td scan --full` always bypasses L0, ADR 0064). `--include-deleted` adds
`tombstones`. A full scan that continued an interrupted run adds `"resumed": true`.

With `--events` (ADR 0043), `td scan` streams NDJSON envelopes on stdout,
with or without `--json`, all sharing one `meta.request_id`:

- `scan.stage` — `{"stage":"reading"}` when the history read starts, then
  `{"stage":"indexing"}` when the index rebuild starts.
- `scan.item` — one per message the scan accounts for: `status` is
  `completed` for each file indexed (with its `path`) and `failed` for each
  scan error recorded (with the error's `code` and `message`). `indexed` and
  `failed` are the running tallies including this item.
- `scan` — the final line, carrying the result above. A failed scan ends the
  stream with the error envelope instead.

```json
{"ok":true,"data":{"stage":"reading"},"meta":{"command":"scan.stage","duration_ms":3,"schema_version":"2026-11-01","request_id":"..."}}
{"ok":true,"data":{"stage":"indexing"},"meta":{"command":"scan.stage","duration_ms":910,"schema_version":"2026-11-01","request_id":"..."}}
{"ok":true,"data":{"message_id":7001,"status":"failed","error":{"code":"ERR_ALBUM_INVENTORY_INVALID","message":"..."},"indexed":0,"failed":1},"meta":{"command":"scan.item","duration_ms":912,"schema_version":"2026-11-01","request_id":"..."}}
{"ok":true,"data":{"message_id":7002,"path":"/docs/a.pdf","status":"completed","indexed":1,"failed":1},"meta":{"command":"scan.item","duration_ms":915,"schema_version":"2026-11-01","request_id":"..."}}
{"ok":true,"data":{"active":1,"channel":"1001","deleted":0,"invalid":1,"missing":0,"mode":"full"},"meta":{"command":"scan","duration_ms":930,"schema_version":"2026-11-01","request_id":"..."}}
```

## List

```json
{
  "ok": true,
  "data": {
    "path": "/Pictures/2024",
    "entries": [
      {"type": "dir", "name": "06", "path": "/Pictures/2024/06"},
      {"type": "file", "name": "beach.jpg", "path": "/Pictures/2024/beach.jpg", "size": 2482911, "hash": "blake3:fullhexvalue"}
    ]
  }
}
```

File entries always carry `hash` — the stored BLAKE3 content hash, `""` when
unknown (rows adopted without `--hash`). Directory entries never carry it.
The field is additive: consumers written against earlier versions keep
working.

The example omits two conditional keys for brevity: file entries of active
rows also carry `"status": "active"`, and directory entries may carry
`"ephemeral": true`.

## Tree

```json
{
  "ok": true,
  "data": {
    "path": "/",
    "tree": [{"type": "dir", "name": "Pictures", "path": "/Pictures", "children": []}]
  }
}
```

## Adopt

Emitted by `td adopt`. ADR 0019 renamed the command from `import`; in the
same release the `imported` counter became `adopted` and the per-item
action `import` became `adopt`.

```json
{
  "ok": true,
  "data": {
    "dry_run": true,
    "adopted": 3,
    "skipped": 1,
    "failed": 0,
    "deleted": 0,
    "items": [
      {"message_id": 61, "kind": "video", "path": "/videos/The Bet.mp4", "action": "adopt", "size": 55113768, "file_name": "The Bet.mp4"},
      {"message_id": 114, "kind": "reply", "action": "delete", "reason": "per-file td-manifest:v1 reply"},
      {"message_id": 3, "kind": "photo", "action": "keep", "grouped_id": 99, "caption": "#tag dump"},
      {"message_id": 3, "kind": "album", "action": "album-manifest", "grouped_id": 99, "reason": "one inventory reply for 6 files"}
    ]
  }
}
```

## Import saved

`td import saved` re-uploads Saved Messages content into the bound drive
channel. It preserves forwarded provenance in `td-origin:v1` comments and
records skipped duplicate captions in `td-dupe:v1` comments.

```json
{
  "ok": true,
  "data": {
    "dry_run": false,
    "source": "saved",
    "into": "/saved",
    "photos_as": "document",
    "history_complete": true,
    "imported": 2,
    "skipped": 1,
    "failed": 0,
    "duplicates": 1,
    "captions_merged": 0,
    "sources_deleted": 0,
    "photos": 1,
    "items": [
      {
        "message_id": 101,
        "kind": "video",
        "action": "import",
        "path": "/saved/Trips/clip.mp4",
        "size": 55113768,
        "hash": "blake3:fullhexvalue",
        "new_message_id": 8821,
        "origin_record_id": 8830
      },
      {
        "message_id": 102,
        "kind": "document",
        "action": "skip",
        "path": "/saved/report.pdf",
        "duplicate_of": "/Archive/report.pdf",
        "reason": "duplicate of /Archive/report.pdf",
        "dupe_record_id": 8831
      }
    ]
  }
}
```

`items` contains one entry for every readable saved message, including
unsupported/service messages skipped during planning. `history_complete=false`
means Telegram ended the read before td could prove that all Saved Messages
were covered; a rerun is required to find the remainder. `--photos-as photo`
uses Telegram's native photo representation and therefore does not promise
byte-for-byte hash identity; `--photos-as document` keeps the downloaded
bytes. In non-interactive or `--json` runs, a photo import without
`--photos-as` is `ERR_USAGE`.

With `--events`, each item is emitted as an `import.item` NDJSON envelope and
the final result is emitted as an `import` envelope. `--dry-run` returns this
same result shape without downloading, uploading, writing records, or
deleting sources.

## Caption cleanup

`td repair --captions [path]` removes the former parent-path and path-derived
`#td_*` scaffold from modern discussion-carrier captions. It never rewrites
legacy `td:v1` caption carriers.

```json
{
  "ok": true,
  "data": {
    "dry_run": false,
    "cleaned": 1,
    "planned": 0,
    "skipped": 2,
    "failed": 0,
    "total": 3,
    "items": [
      {"path": "/stash-browse/832/clip.mp4", "message_id": 8821, "action": "clean"},
      {"path": "/stash-browse/832/other.mp4", "message_id": 8822, "action": "skipped", "reason": "already clean or scaffold not exact"}
    ]
  }
}
```

`--dry-run` uses `"action": "would_clean"` and increments `planned` instead
of `cleaned`. `"message not editable"` and `"empty caption"` are reported as
skips. Without `--continue-on-error`, the command stops and returns the first
unexpected per-message error.

## Recursive download

```json
{
  "ok": true,
  "data": {
    "path": "/Pictures",
    "local": "./restore",
    "downloaded": 10,
    "skipped": 1,
    "failed": 0,
    "errors": []
  }
}
```

## Recursive upload result

```json
{
  "ok": true,
  "data": {
    "uploaded": 42,
    "skipped": 1,
    "failed": 0,
    "errors": [],
    "channel_id": "123456789",
    "invite_link": "https://t.me/+Abc123"
  }
}
```

## Forum binding additions (ADR 0057)

Ordinary-channel JSON is unchanged. For a forum binding, `td init` includes
positive numeric `topic_id`; `td status`'s selected `channel` and `channels`
entries include it too. `channel_id` always remains the actual Telegram peer ID.
The selected `channel` is matched by peer **and** topic. `td doctor` includes a
`forum_topic` check rather than a linked-discussion requirement for topic roots.

Desktop `ChannelInfo` adds optional `topic_id` and `selector` only for forum
bindings. `selector` is `root:<absolute-root>` and is accepted by Channels.Select;
ordinary entries omit it and continue to use `channel_id`. Frontend list keys,
selection persistence and status requests use that unique selector, display the
topic ID, and do not offer linked-discussion creation for a forum root. No public
error codes, JSON envelope or NDJSON event kinds change.

## Read-only adapter lifecycle

`td webdav --json` emits a startup success envelope containing `address`
(actual bound IP:port), `remote_root` and `read_only: true`. A cancelled server
shuts down and emits ERR_CANCELLED/130. HTTP payloads are served separately
from the command's stdout stream. `td mount --json` emits
`{ "unmounted": true, "read_only": true }` after a normal external unmount;
command cancellation emits ERR_CANCELLED/130 after requesting unmount.

## Encrypted archive results

`archive keygen` returns `identity_file` (local path) and `recipient` (public
X25519 recipient). The private identity never appears in JSON, Telegram
metadata or the index. `archive put` returns `path`, `archive_version: 1`,
`entries` (including directories), `hash` and `size` of the ciphertext object.
`archive restore` returns `destination`, `archive_version: 1` and `entries`
only after verified exclusive publication. All use the existing success/error
envelope and exit mapping. Cryptographic verification failures map to
ERR_MANIFEST_INVALID; existing destinations/identity files map to
ERR_LOCAL_PATH_EXISTS.
