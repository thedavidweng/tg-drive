# 0062: Transport pool, dynamic MTProto limits, and batched resumable uploads

## Status

Accepted. Supersedes ADR 0001, ADR 0010, and ADR 0015.

## Context

Three transport and upload limitations surfaced under real multi-gigabyte media workloads:

1. **Inaccurate static upload limits.** Previously `tg-drive` hardcoded 2 GiB (`2,147,483,648` bytes) for free accounts and 4 GiB (`4,294,967,296` bytes) for Premium accounts. Telegram's actual MTProto ceiling is enforced in 512 KiB chunks: `upload_max_fileparts_default` (4000 × 512 KiB = `2,097,152,000` bytes) and `upload_max_fileparts_premium` (8000 × 512 KiB = `4,194,304,000` bytes). Attempting to upload a file between `2,097,152,000` and `2,147,483,648` bytes failed with a late server rejection after transferring hundreds of megabytes.
2. **Single-connection bottleneck and artificial pacing.** The `gotd/td` adapter serialized `UploadSaveBigFilePartRequest`, `UploadSaveFilePartRequest`, and `UploadGetFileRequest` behind a global 20 ms mutex lock on a single DC connection, capping throughput far below what MTProto permits and forcing redundant re-implementation of DC connection pooling and parallel chunked downloads.
3. **Per-part file descriptor churn and SQLite write amplification.** `resumableUploadBig` opened a fresh file descriptor per worker and sorted and flushed `upload_progress` to SQLite on every 512 KiB part confirmation. It also lacked a per-part key schema for multipart files whose slices exceed the single-message MTProto ceiling.

## Decision

- **Dynamic MTProto upload limits from `help.getAppConfig`.** On session startup (and cached per session), query `help.getAppConfig` for `upload_max_fileparts_default` (default `4000`) and `upload_max_fileparts_premium` (default `8000`), multiplied by `524,288` bytes (512 KiB). Account Premium status comes from `self.Premium`. Fallback defaults are `2,097,152,000` bytes (Free) and `4,194,304,000` bytes (Premium). Config keys `limits.free_upload_bytes` and `limits.premium_upload_bytes` adopt these exact values as defaults and remain explicit overrides.
- **Safe multipart slice size.** Files larger than the active upload limit are split into streaming byte slices (ADR 0064). The default slice size is `1950 MiB` (`2,044,723,200` bytes) for Free accounts and `3900 MiB` (`4,089,446,400` bytes) for Premium accounts, keeping comfortable headroom below the 4000/8000-part protocol ceiling. Users can override the slice size explicitly via `limits.part_size_bytes` (validated to be positive and strictly `<=` the active upload limit).
- **Direct Go library reuse of `tdl/core` transport primitives.** Import `github.com/iyear/tdl/core` (`core/dcpool`, `core/downloader`, and `core/middlewares/{recovery,retry,takeout}`) directly inside `adapters/native/telegramgotd`. The module is AGPL-3.0 compatible and verified with `CGO_ENABLED=0` alongside `github.com/gotd/td v0.180.0`. `tg-drive` never shells out to a `tdl` CLI binary.
  - Multi-DC connection pooling uses `core/dcpool` configured by `[transport].pool_size` (default `8`), bounded across concurrent transfers.
  - Parallel chunked downloads reuse `core/downloader` for `td get`, streaming range reads, and integrity verification.
  - Transient connection recovery, bounded retries on idempotent RPCs, and optional takeout sessions use `core/middlewares/{recovery,retry,takeout}`. Message-creating and mutating RPCs (`sendMedia`, `sendMultiMedia`, edits, deletes) remain strictly non-replayed per ADR 0023.
- **Remove the global 20 ms part-pacing lock.** Delete the artificial 20 ms mutex gating `UploadSaveBigFilePartRequest`, `UploadSaveFilePartRequest`, and `UploadGetFileRequest`. Throughput regulation relies instead on `dcpool` concurrency bounds and reactive `FLOOD_WAIT` backoff.
- **Single-FD `io.ReaderAt` resumable big-file uploader with batched checkpoints.**
  - `resumableUploadBig` reads from a single shared `io.ReaderAt` (such as an `*os.File` or an `*io.SectionReader` slice of a multipart file) using offset-based `ReadAt`, eliminating per-worker file opens and avoiding temporary split files on disk.
  - Resume state in `upload_progress` supports both single-message keys (`file:<file-row-id>`) and per-part multipart keys (`file:<file-row-id>:part:<part-index>`).
  - SQLite `upload_progress` writes are batched and throttled (flushing every N confirmed parts or every 500 ms, whichever comes first, plus a mandatory final flush on completion, cancellation, or error on a background context) instead of sorting and writing SQLite on every 512 KiB part.

## Consequences

- Upload planning enforces Telegram's exact `4000 × 512 KiB` / `8000 × 512 KiB` ceilings before bytes leave the machine, eliminating late server rejections near the 2 GiB / 4 GiB boundary.
- Multi-DC pooled connections and removal of the 20 ms global lock significantly improve both upload and download throughput while remaining pure Go (`CGO_ENABLED=0`).
- Batched `upload_progress` persistence cuts SQLite write amplification on gigabyte uploads by an order of magnitude; an abrupt process kill (`SIGKILL`) can lose at most one flush interval of part confirmations, which safely re-upload on resume.
- `adapters/native/telegramgotd` takes a direct dependency on `github.com/iyear/tdl/core`, pinning a compatible `gotd/td` version line.
