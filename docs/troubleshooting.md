# Troubleshooting

## Health

- `GET /api/v1/health` answers `{"status":"ok"}` while the process is up (used by the Docker
  `HEALTHCHECK`).
- **Settings → Health** (and the home page) list the checks arrgo runs every 15 minutes, with
  **Run the checks now**. `GET /api/v1/system/health` returns them as JSON (admin token).
  A check that starts failing sends a `health` notification.

| Check | Problem when |
| --- | --- |
| Root folder | missing, not writable, or less than 5 GiB free |
| Download clients | none enabled, or the connection test fails |
| Sources | none enabled, or failing polls (error after 3 in a row) |
| Media servers | the connection test fails |
| Metadata | a root folder kind has no provider (no TMDB key for movies/TV) |
| ffprobe | not installed |
| Challenge solver | `solver.url` is set but not reachable |
| Config volume | less than 1 GiB free |
| Backups | none yet, or the newest is older than two days |

## Common problems

| Symptom | Cause and fix |
| --- | --- |
| Every page redirects to `/setup` | No users yet: create the admin there. |
| Login works but the next page asks to log in again | `secure_cookie: true` while browsing over plain HTTP. Set it to `false` or use HTTPS. |
| `403 invalid or missing CSRF token` | The page was open too long or cookies are blocked. Reload the page. |
| `/login` answers "Too many failed attempts" | The login limiter blocked your IP after `login.max_attempts` failures; wait for `login.window_minutes` or restart arrgo. |
| A user cannot open Settings | Only `admin` can; change the role in **Settings → General → Users**. |
| A movie stays in **Wanted** | Open it and use **Interactive search**: the *Rejected* table says why each release was refused (quality outside the profile, blocklisted, size, blocked word, delay). |
| "no download client accepts ..." in a job | No enabled client handles that kind of release (e.g. an NZB without a usenet client). |
| "download not found at ..." | The client reports a path arrgo cannot see: set the client's save path or a remote path mapping so both see `/data/...`. |
| Imports copy instead of hardlinking | Downloads and media are on different filesystems: mount one `/data` with both inside. |
| The media server does not show new files | Check **Settings → Media servers → Test**, its path mapping, and that the server's library includes the folder. |
| Source errors in **Settings → Download sources** | Use **Test** on the source; arrgo backs off after errors (1 min doubling up to 6 h). |
| Files show up as unmapped | Name the folder `Title (Year)` (best: `Title (Year) {tmdb-ID}`) and scan again, or assign them in **Library → Unmapped files**. |
| An existing movie was added with the wrong title | Without a TMDB key items are created from folder names; set the key and use folders with `{tmdb-ID}`. |
| "ffprobe not found" in the log | Real qualities are not verified; the official image includes ffmpeg. |
| A RAR release fails with "unpack ..." | The archive is incomplete, encrypted (add the password in Settings → General) or corrupt; the release is blocklisted and the next one is tried. |
| "is behind a challenge and the solver failed" | trawl is down or cannot solve that site; check `solver.url` and trawl's logs. |
| Telegram login says the code is invalid | The code arrives in your Telegram apps, not by SMS; request a new one (codes expire quickly). |
| A Telegram source shows FLOOD_WAIT | Telegram limits the account; arrgo waits the time it asks and continues. Avoid adding many channels at once. |
| "channel ... not found among your chats" | Use the channel's @name or invite link instead of its numeric id. |
| Logs are too quiet | Set `log_level: debug` (or `ARRGO_LOG_LEVEL=debug`). |
