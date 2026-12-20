# arrgo — design

Source of truth for the project. If the code contradicts this document, this document wins; if this document is wrong, it is fixed here and the change is recorded in `docs/dev/DECISIONS.md`.

## 1. Goal and scope

A Go web application, a single binary, that replaces Sonarr, Radarr, Lidarr, Readarr, Prowlarr and Unpackerr, with Telegram (public and private channels) as a native source.

- Media kinds: movies, TV, music, books. Each one is a plugin of the core (`MediaKind`).
- Multi-user (a group of friends on one instance): roles `admin`, `user`, `viewer`.
- Persistence: SQLite only. No separate database service.
- Images: references only (provider URL or path). Image bytes are never stored.
- Only **trawl** (sidecar) lives outside the binary, for Cloudflare and captchas.
- Code to read for reference: Replacearr (Go, MIT), Sonarr/Radarr (parser and decision logic; GPL: read, do not copy code).

## 2. Stack

| Piece | Choice |
| --- | --- |
| Language | Go 1.24+, `CGO_ENABLED=0` |
| Web | Echo v5 (`github.com/labstack/echo/v5`), handlers `func(c *echo.Context) error` |
| Sessions | `github.com/alexedwards/scs/v2`, own store on `app.db` (`internal/web/sessionstore.go`) |
| Views | templ (`github.com/a-h/templ`) + HTMX; SSE for live data. Design: `static/arrgo.css` (see `docs/dev/design/`) |
| SQLite | `modernc.org/sqlite` (no cgo), WAL, one writer per DB |
| Config | YAML (`gopkg.in/yaml.v3`) in `/config/config.yaml` |
| Passwords | argon2id (`golang.org/x/crypto/argon2`) |
| Telegram | `github.com/gotd/td` (MTProto, user account) |
| Unpacking | `golift.io/xtractr` (rar, 7z, zip, iso; pure Go) |
| HTTP with browser fingerprint | `github.com/bogdanfinn/tls-client` |
| Cloudflare challenge | trawl `ghcr.io/germondai/trawl`, FlareSolverr-compatible API at `http://trawl:8191/v1` |
| Video probe | `ffprobe` (ffmpeg package in the image) |
| Logs | `log/slog` |

## 3. Architecture

Flow: **Sources → Pollers and parser → index.db → Decider → Download router → Clients → Post-processing → /data/media → Media servers.**

Core interfaces (`internal/core/interfaces.go`): `Source`, `IndexRepo`, `Parser`, `Decider`, `Downloader`, `Step`, `MetadataProvider`, `MediaServer`, `Notifier`, `Fetcher`. The core does not know concrete media kinds.

Code layout: one folder per concept.

```
internal/
  core/      shared types and interfaces
  app/       wiring: builds every component and starts the background work
  store/     SQLite repositories and migrations
  catalog/   content databases: the provider chain, providers/<name> (TMDB, MusicBrainz...),
             metadb (local copies), metanode (sync and metadata packs), prebuilt, identify
  indexer/   provider database: pollers, index maintenance, indexpack/ (index packs)
  source/    content providers: torznab, rss, telegram...
  download/  download modules: qbit, usenet, direct...; the router picks one per reference
  search/    decide/ (best release), quality/ (profiles and scales)
  engine/    grab → track → post-process: pipeline/, unpack/, probe/, nfo/
  library/   scanner and organize, importlist/
  media/     media kinds (movie, tv, music, book, game), parse/ (release names), platform/
  notify/    notifiers, mediaserver/ (Plex, Jellyfin, Emby, Kodi)
  telegram/  MTProto connection shared by the Telegram source and downloader
  registry/  builds configured components from app.db
  web/       handlers and views
  kit/       support: config, events, textnorm, auth, pack (signing), fetch (HTTP + solver),
             health, schedule (aligned periodic work)
```

## 4. Download workflow

Triggers:
- Passive: per-source pollers every X minutes; Telegram push updates.
- Active: when an item is added, for the backlog, for upgrades below the cutoff.
- Manual: interactive search from the web.

Phases:
1. **Find**: candidates from the local index (active Torznab `t=search` only for the backlog) → parser → match against the library → decider (rejections + profile) → best release.
2. **Download**: router by `SourceRef` scheme: `magnet:`/torrent → qBittorrent; nzb → SABnzbd/NZBGet; `tg://<channel_id>/<msg_id>` → native Telegram; `http(s)` → direct download with resume. Tracking, stalled-download detection and failures.
3. **Process** (configurable list of `Step`s, the same for every source): verify → unpack → re-match of the real files → ffprobe → import (hardlink on the same FS, copy otherwise; rename with a template) → extras → notify (media servers + notifications) → cleanup (delete extracted files; torrent: seed until ratio/time).

A failure in any phase → the release is blocklisted → back to phase 1 with the next candidate.

States (persisted in `jobs`, idempotent, resumed after a restart):
```
wanted → searching → grabbed → downloading → downloaded → verifying → unpacking → importing → imported
any non-final state → failed → wanted
```

## 5. Sources and indexing

- Everything is normalised to `core.Item` and stored in `index.db`. Searches run against the local index.
- Poller per source: own interval, cursor (last guid/date/msg_id) in `source_cursors`, dedupe by `(source_id, guid)`, parse on indexing (`parsed_ver` to re-parse), exponential backoff, honour `Retry-After` and FloodWait. On start-up: catch-up search.
- After indexing: "new items" event → the decider looks at the `wanted` entities.
- Configurable retention for items that match nothing.
- Torznab/Newznab are already RSS 2.0 with extensions.
- **Telegram**: user account over MTProto (private channels only work this way). Full history the first time, then push updates and a fallback poll. The `access_hash` is per account: it is never shared. Files >2 GB arrive split (`.7z.001`, `.partN.rar`).
- **HTTP**: tier 1 tls-client with a Chrome profile; if `fetch.Challenged()` detects a challenge → trawl. Cookies + UA per domain in `cache.db` (`fetch_sessions`), reused with the same IP and UA.

## 6. Data

Volumes:
```
/config   config.yaml, db/{app,index,cache}.db, meta/meta-<provider>.db,
          telegram/<account>.session, keys/, packs/{incoming,outgoing}, backups/, logs/
/data     downloads/{torrent,usenet,telegram,http}, media/{movies,tv,music,books}, .tmp/unpack, .recycle
```
`/data` is a single mount (hardlinks). Download clients see the same `/data` path.

| DB | Contents | Backup |
| --- | --- | --- |
| app.db | config, users, sessions, library, profiles, jobs, history, blocklist, requests | critical, daily `VACUUM INTO` |
| index.db | items from every source + FTS5 | regenerable |
| cache.db | API responses, fetch sessions | disposable |
| meta-<provider>.db | metadata imported from packs, read-only | regenerable |

SQLite rules: WAL, `synchronous=NORMAL`, `busy_timeout=5000`, `foreign_keys=ON`; write connection `MaxOpenConns=1`; separate read pool; batched inserts (~1000/tx); migrations embedded in `internal/store/migrations/<db>/NNNN_*.sql`.

### Index packs
- `tar.zst` with `manifest.json` + `items.ndjson`; ed25519 signature of the manifest (`internal/kit/pack`). The `.db` is never shared.
- Full + deltas by msg_id range. On import, the source cursor jumps to `to`.
- Verification: signature (TOFU per publisher in `publishers`) + sampling of N messages over MTProto (name and size) before merging. Staging before `index.db`.
- Distribution: uploaded to the channel itself with `#arrgo-index` (the poller detects them), URL or manual upload.

### Metadata packs (group of friends)
- Same binary in `mode: metanode`; each friend maintains one provider and publishes signed lite packs + daily deltas.
- TMDB (daily IDs + API + `/changes`), MusicBrainz (JSON dumps), Open Library (monthly dump + recent changes), IMDb TSV + Wikidata (ID cross-reference). One instance can maintain several providers (`/packs/meta/<provider>/`).
- Resolution: `meta-*.db` → `cache.db` → live API.

## 7. Qualities

Profile = ordered list (lowest → highest) + `min`, `max`, `cutoff` (defaults to `max`), `upgrades`. Implemented in `internal/search/quality` with tests.
- No file: any quality in `[min, max]` is accepted.
- Upgrade only if the candidate is strictly higher and ≤ max, and the current one has not reached the cutoff. Same quality: only PROPER/REPACK.
- Scales: video (source + resolution), music `MP3-192 < MP3-320 < FLAC < FLAC-24bit`, books `pdf < mobi < azw3 < epub`.
- Extras: size limits (MB/min) per quality, delay before grabbing the minimum quality, real verification with ffprobe (if it lies → real quality + blocklist), tie-break score (language, codec, group).

## 8. Library and scanning

1. Walk the root folders (`stat` only), skipping hidden folders.
2. Diff against `library_files` (new, changed, deleted, unchanged).
3. Parse + match what is new; exact if the folder carries an ID (`Dune (2021) {tmdb-438631}`).
4. ffprobe in the background.
5. Status: have, missing (`wanted_missing`), upgradable (below cutoff), unmapped.

When: on start-up, every N hours, after each import (only that folder), fsnotify if `scan.watch` (not on NFS/SMB). Scanning never touches files; moving/renaming only through "organize" with a preview. Partial hash (first + last MB) to detect moved files. Naming templates with the provider ID.

## 9. Web application

- Echo v5: Recover, RequestLogger, Secure, Gzip, CSRF (`form:_csrf,header:X-CSRF-Token`; HTMX sends it with `hx-headers`).
- `/setup` (only when there are no users, creates the admin), `/login`, `/logout` (HttpOnly cookie, SameSite=Lax, Secure if `secure_cookie`), session token renewed on login.
- `/` and `/ui/*` fragments with a session; `/settings` admin only; `/events` SSE.
- `/api/v1/*` with `X-Api-Key` (per-user token, its sha256 is stored).
- Screens: library per kind with filters; search and add; interactive search; wanted; live queue; history; blocklist; requests; settings (profiles, root folders, sources, clients, media servers, users, tokens, packs, health).
- Per-IP login attempt limiter. Later: login through a proxy header (Authelia/Authentik).
- **No design**: semantic HTML without CSS or style classes. Design will be done separately.

## 10. Sonarr/Radarr extras and media servers

Media servers (`notify` step, partial scan by path, path mapping per server, group notifications for one folder in a ~30 s window):
- Plex: `GET /library/sections` to map path→section and `GET /library/sections/{id}/refresh?path=<path>` with `X-Plex-Token`.
- Jellyfin/Emby: `POST /Library/Media/Updated` with `{"Updates":[{"Path":"<path>","UpdateType":"scan"}]}` with `Authorization: MediaBrowser Token="<key>"` (Jellyfin; Emby: `X-Emby-Token`).
- Kodi: JSON-RPC `VideoLibrary.Scan` with a directory.

Features: monitoring options (TV: all/future/missing/first/last season; movies: minimum availability), series types (standard, daily, anime), tags, remote path mapping, recycle bin (`/data/.recycle`), notifications (Telegram, Discord, ntfy, Gotify, email, webhook, script) per event, health checks, backups, manual import, seeding, import and exclusion lists, calendar + iCal, Kodi `.nfo` (off by default), own Newznab feed, user requests with approval.

## 11. Iterations

Each one ends usable end to end, with tests and a "done when" criterion.

| # | Iteration | Done when |
| --- | --- | --- |
| 0 | Skeleton (done, without compiling the part with dependencies) | `make test` passes |
| 1 | Web base: users, tokens, profile and folder settings, SSE, login limiter | Two users with different roles only see what they are allowed to |
| 2 | Movies: live TMDB + cache, Torznab + poller, movie parser, decider, qBittorrent, import, notify Jellyfin/Plex, search/add/queue screens | Add a movie on the web and it shows up in Jellyfin without touching anything |
| 3 | Library: incremental scan, have/missing/upgradable/unmapped views, manual import | An existing library is imported and what is missing is visible |
| 4 | Robustness: xtractr, tls-client + trawl, blocklist and retry, health, notifications, backups | A release in RAR is imported; an indexer behind Cloudflare responds |
| 5 | Telegram: account login from the web, MTProto indexer, native downloader | A private channel is indexed and a movie is downloaded from it |
| 6 | TV: model, SxxEyy parser and season packs, monitoring, daily and anime | A full season is downloaded and imported per episode |
| 7 | User requests | A `user` requests, the admin approves and it is downloaded |
| 8 | Index packs | Export on one instance, verified import on another |
| 9 | Metanode + metadata packs | An instance resolves movies without calling TMDB |
| 10 | Music (MusicBrainz) and books (Open Library) | An album and a book end to end |
| 11 | Extras from section 10 | Each extra with its test |
