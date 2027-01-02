# 0063: Pure-Go media probing, lossless presentation, and collapsed-quote captions

## Status

Accepted. Supersedes ADR 0016 and ADR 0021; updates the presentation and grouping rules of ADR 0017 and ADR 0027.

## Context

ADR 0016 required callers to pass manual `--as`, `--duration`, `--width`, `--height`, `--streaming`, and `--thumb` flags on single-file uploads only, and rejected presentation flags on recursive runs. As a result, ordinary media libraries (movies, series, music albums, ebooks, comics, and photo shoots) landed in Telegram channels as bare document cards with no durations, dimensions, track tags, or cover art.

At the same time, introducing `ffmpeg` or CGO would break single-binary static builds (`CGO_ENABLED=0`) and cross-platform packaging, while re-encoding or remuxing files would violate `tg-drive`'s core invariant that backups preserve bit-exact original bytes.

Finally, ADR 0021 stripped internal path metadata from captions, leaving only a bare filename. Humans browsing a media channel benefit from clean title lines and expandable technical specs without cluttering the channel feed or leaking internal remote paths.

## Decision

- **Bit-exact preservation, zero `ffmpeg`, zero CGO.** `tg-drive` never invokes external media binaries, never enables CGO, and never re-encodes, remuxes, or alters source file bytes. All probing is read-only header/tag inspection.
- **Pure-Go media probers by asset class.**
  - **Video (`.mp4`, `.mkv`, `.mov`, `.m4v`, `.webm`):**
    - Probe MP4/MOV/M4V containers with `github.com/abema/go-mp4` to extract dimensions, duration, codec hints, and `moov`-before-`mdat` faststart layout.
    - Probe MKV/WebM containers with `github.com/gravity-zero/mkvgo` to extract dimensions, duration, and codec hints.
    - Attach `DocumentAttributeVideo` (`duration`, `w`, `h`, `supports_streaming`). Set `supports_streaming=true` only when the container is MP4/M4V with faststart (`moov` before `mdat`); non-faststart MP4 and MKV/WebM keep original bytes untouched with `supports_streaming=false` while still attaching `DocumentAttributeVideo` and `Thumb`.
    - Reuse sibling `poster.jpg` / `cover.jpg` (resized to `<= 320px` JPEG `<= 200 KiB` via stdlib `image/jpeg`) as `Thumb`, and optionally attach `VideoCover` (`InputPhoto`) on single video posts.
    - Corrupt or unparseable headers degrade cleanly to a plain lossless `document` without failing the upload.
  - **Audio (`.mp3`, `.m4a`, `.flac`, `.ogg`, `.opus`, `.wav`):**
    - Probe tags and duration with `github.com/simonhull/audiometa` (v0.10.0 on Go 1.26) to populate `DocumentAttributeAudio` (`duration`, `title`, `performer`).
    - Extract embedded artwork (or fall back to sibling `cover.jpg`), resized to `<= 320px` JPEG `<= 200 KiB`, as `Thumb`.
    - Audio tracks inside the same folder group into audio-only Media Groups of up to 10 tracks per bubble.
  - **Books & Comics (`.epub`, `.cbz`, `.pdf`, `.mobi`):**
    - Use stdlib `archive/zip` to extract embedded cover images from `.epub` (OPF manifest cover) and `.cbz` (first sorted image page), or reuse sibling `cover.jpg`, attached as `Thumb` on a lossless `document`.
  - **Photos (`.jpg`, `.jpeg`, `.png`, `.webp`, `.heic`, RAW `.arw`/`.dng`/`.raf`/`.cr3`):**
    - Default to lossless `document` plus an auto-generated `<= 320px` JPEG `Thumb`, preserving original bytes, EXIF metadata, and RAW formats.
    - Opt-in `--as photo` (or the `photos` profile with `lossless=false`) sends a native Telegram photo, but automatically degrades to lossless `document` + `Thumb` if the file exceeds 10 MB, `width + height > 10000`, aspect ratio exceeds `20:1`, or the format is RAW/unsupported by Telegram photo compression.
- **Auto-presentation across all upload surfaces.** Automatic probing and presentation run uniformly in single `td cp`, multi-file `td cp`, `td cp -r`, `td copy`, and `td sync`. Explicit CLI presentation overrides (`--as`, `--duration`, `--width`, `--height`, `--streaming`, `--thumb`) remain supported on `td cp` and override probed values.
- **Two-zone captions with native collapsed blockquotes.**
  - Render modern captions using Telegram's native `tg.MessageEntityBlockquote{Collapsed: true}` within the effective UTF-16 budget `B = safe_media_caption_utf16_units - margin_utf16_units` (default `1024 - 16 = 1008` UTF-16 code units).
  - **Zone 1 (visible header, `<= 256` UTF-16 units):** human title, concise quality/edition qualifiers, and a multipart badge when applicable (e.g. `[3 parts]`).
  - **Zone 2 (collapsed blockquote, remainder of `B`):** probed technical specs (resolution, duration, codec, size), sidecar summary hint (e.g., subtitles/metadata stored in comments), and manual `cat` assembly instructions for multipart uploads.
  - Internal remote paths and `#td_*` path tags are still never emitted into captions (preserving ADR 0021's core rule).
- **Offline media inspection command.** Add `td probe <local...> [--profile <raw|books|music|video|photos>] [--json]` to run the exact local prober and planner without contacting Telegram. It reports detected media metadata, planned delivery kind/grouping/multipart slicing, rendered caption preview (with UTF-16 counts), and non-blocking advisory hints (such as `faststart: false`).

## Consequences

- Media libraries render natively in Telegram clients with covers, video cards, audio player metadata, and clean expandable captions while preserving 100% bit-exact backups.
- Static `CGO_ENABLED=0` builds remain intact across macOS, Linux, and Windows with no runtime `ffmpeg` dependency.
- Non-faststart MP4 and MKV files are never silently rewritten; `td probe` surfaces `faststart: false` so users can remux locally beforehand if they want instant stream playback.
- Corrupt or exotic files never block a backup pass; they degrade to plain lossless documents with warnings.
