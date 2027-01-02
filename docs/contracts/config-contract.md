# Config contract

Default path: `~/.config/tg-drive/config.toml` on Unix, `%APPDATA%\tg-drive\config.toml` on Windows. Data directory: `~/.local/share/tg-drive` on Unix, `%LOCALAPPDATA%\tg-drive` on Windows.

An install that already has `config.toml`, `session.json`, or `gui-session.json` under the previous `tg-drive-cli` config directory keeps using that directory. The same rule applies to `local_cache.db` in the data directory. `TD_CONFIG`, `TD_SESSION`, and `TD_DB` still override these paths. Moving the directories to the `tg-drive` names is optional.

```toml
[telegram]
api_id = 123456
api_hash = "redacted in output"
phone = "+10000000000"

[storage]
db_path = "~/.local/share/tg-drive/local_cache.db"
session_path = "~/.config/tg-drive/session.json"

[caption]
safe_media_caption_utf16_units = 1024
safe_text_message_utf16_units = 4096
margin_utf16_units = 16

[hash]
enabled = true
algorithm = "blake3"

[delete]
mode = "delete"

[limits]
free_upload_bytes = 2097152000
premium_upload_bytes = 4194304000
part_size_bytes = 0

[transport]
pool_size = 8

[upload]
threads = 4
part_size_kb = 0

[transfers]
concurrency = 2

[locks]
ttl_seconds = 900
session_wait_seconds = 30

[rate_limit]
default_wait = false
max_wait_seconds = 300

[[roots]]
local_path = "~/Pictures"
remote_path = "/"
channel_title = "Pictures [TD]"
strategy = "single"

[remotes.media]
channel = "123456789"
profile = "video"

[remotes.books]
channel = "987654321"
profile = "books"

[[routes]]
name = "movies"
local = "~/Library/Movies"
remote = "media:/movies"
profile = "video"
delete = false

[[routes]]
name = "ebooks"
local = "~/Library/Books"
remote = "books:/books"
profile = "books"
lossless = true
```

Every scalar key above (excluding `[[roots]]`, `[remotes.*]`, and `[[routes]]`)
is readable with `td config get <section.key>` and writable with
`td config set`, except `hash.algorithm` (always `blake3`). Integer limits must
be positive (`caption.margin_utf16_units`, `upload.part_size_kb`, and
`limits.part_size_bytes` may be 0).

`limits.free_upload_bytes` (`2,097,152,000` = 4000 × 512 KiB) and
`limits.premium_upload_bytes` (`4,194,304,000` = 8000 × 512 KiB) match
Telegram's MTProto `upload_max_fileparts_default` and
`upload_max_fileparts_premium` ceilings (ADR 0062). At runtime, `tg-drive`
queries `help.getAppConfig` and uses the active account's `self.Premium` state;
config values serve as fallbacks or explicit lower overrides.
`limits.part_size_bytes` overrides the streaming multipart slice size; `0` selects
the safe default (`1950 MiB` Free / `3900 MiB` Premium). Explicit values must
be positive and `<=` the active upload limit.

`transport.pool_size` sets the multi-DC connection pool size (`core/dcpool`,
default `8`) used for parallel uploads and downloads (ADR 0062).

`[remotes.<name>]` defines named remote aliases addressed as `remote:path`
(ADR 0065). Remote names are 2–64 ASCII characters matching
`^[A-Za-z][A-Za-z0-9_-]{1,63}$` so they never collide with single-letter
Windows drive paths. Each remote specifies a bound `channel` (or `root` /
optional `topic_id`) and an optional default `profile`
(`raw`, `books`, `music`, `video`, `photos`; default `raw`).

`[[routes]]` defines declarative sync routes binding a `local` directory to a
`remote` (`remote:path`), an optional `name`, `profile`, `lossless` (for the
`photos` profile; defaults to `true`), optional `delete` default, and optional
`include` / `exclude` glob arrays.

`transfers.concurrency` bounds how many Transfers one process runs at once;
the rest wait `queued`.

A running desktop GUI applies live keys changed from its Settings tab at once:
`transfers.concurrency`, `upload.threads`, `upload.part_size_kb`, `delete.mode`,
`hash.enabled`, `caption.*`, `limits.*`, and `locks.ttl_seconds`. A
`transfers.concurrency` change resizes its Transfer queue immediately:
raising it starts queued Transfers, lowering it lets running ones finish and
holds the queue until fewer run. Any other live change while GUI transfers run
is rejected with `ERR_OPERATION_LOCKED`. For startup-only keys
(`telegram.*`, `storage.*`, `transport.*`, `rate_limit.*`, and
`locks.session_wait_seconds`), the Settings tab reports
`restart_required: true`; they take effect at the next GUI start. Changes made
with `td config set` apply the next time the GUI starts, as they do for the
next td command.

`locks.ttl_seconds` is the lease time of Operation locks and of the Transfer
owner's lease on each Transfer; both renew on a heartbeat at one third of
it, so a Transfer whose owner vanished reads as expired — and is marked
`interrupted` — within about one TTL.

`locks.session_wait_seconds` bounds how long a command that needs Telegram
waits for another process to release the Session lock on the same session
file before failing with `ERR_SESSION_LOCKED`.

The desktop GUI does not use `storage.session_path` itself: its session is
`gui-session.json` beside the resolved CLI session path (see the storage
contract), and it has no config key. Its display preferences — the theme
override (`td-theme`), the language override (`td-locale`), and the Omarchy
switch (`td-omarchy`) — live in the webview's local storage, not here: they
are per-window presentation settings that must apply before the first
paint, before the GUI can call into Go.

Config, session, and database files are kept readable by the current user
only (0600 on POSIX, an owner-only DACL on Windows).

Precedence:

```text
CLI flags > TD_* environment variables > config file > defaults
```
