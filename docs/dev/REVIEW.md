# Full review — 2026-12-20

A review of the whole project against the owner's goals, and the plan that follows from it.
Tasks are tracked in `PROGRESS.md` (iteration "Review 2026-12-20").

## Goals (from the owner)

1. Local content databases (movies, series, books, music, games) to identify what we have and
   what sources offer.
2. The library indexed and linked to those content databases.
3. Content providers (sources): Telegram channels; RSS/Torznab (Jackett); YouTube (whole channels
   or searches); public and private libraries with custom connectors; web sites with custom
   connectors whose domain can be changed quickly.
4. Sources re-read every two hours by default to keep the provider database up to date.
5. Downloads by torrent, direct download, Telegram, YouTube or other modules.
6. Captchas solved when possible.
7. Flow: search → resolved in the content databases (exact work and its data) → checked in our
   databases → **have it** (open its page) / **available** in a source (download) / **not
   available** (want it: downloaded automatically when it appears, like Radarr/Sonarr).
8. Usability, security, simple code with one folder per basic concept, clear interfaces to grow
   quickly, and no disk activity on a NAS when nobody uses it.

## Findings

### NAS idle activity — fixed (commit "quality: quiet when idle")
15 s engine tick, 1 min identification loop with a heavy GROUP BY, 15 min health checks writing a
test file into every media root, per-source timers at 15 min, index rows and cursors rewritten on
every poll, session rows rewritten on every request (also for static files), periodic full
library scans re-probing unreadable files, daily backups of unchanged databases, Docker
HEALTHCHECK every 60 s. See `docs/nas.md` and DECISIONS 2026-12-20.

### Security — fixed (commit "web: security review fixes")
No critical issue; medium: DNS rebinding in open-access mode, Newznab feed leaking indexer keys
to viewers, argon2 memory DoS and limiter race, X-Forwarded-For trusted from any private peer,
setup claimable on an exposed instance; low: mail header injection, `javascript:` links from
indexers, secrets in logs, scripts runnable from anywhere. Still open (low): index packs read in
full before the trust decision; password changes do not end other sessions; image runs as root.

### Architecture
The core interfaces are sound (`core.Source`, `Downloader`, `MetadataProvider`, `MediaHandler`),
but every extension point is spread over several packages:
- a source or download client needs its package plus edits in `registry/registry.go` (switch),
  `registry/specs.go` (form) and sometimes `app/app.go`;
- a metadata provider with a local copy touches 8 files in 5 packages;
- the games kind touched 31 existing files in 14 packages;
- "catalog" is spread over `metadata`, `metadata/metadb`, `metanode`, `prebuilt` and four files in
  `app`; Telegram mixes the MTProto client, a source and a downloader in one package;
- `internal/app` holds ~40 % domain logic; `web` holds request and manual-import logic;
- ten metadata providers (2.5k lines) are compiled and tested but wired to nothing;
- bug from the duplication: the source "Media kind" field did not offer `game`.

### Usability
- The global search resolves titles in the providers and hides library items **by title only**;
  it never looks at the sources' index, so "available to download" does not exist; adding is
  4–6 clicks through a second search page.
- 11 menu entries and 16 settings tabs; internals exposed (parser rules, packs, metanode, the
  Available page with parser columns and no actions).
- The setup never asks for a source or a download client, so nothing downloads after it.

### Missing features
YouTube source and downloader; library connectors (Anna's Archive, LibGen, Internet Archive,
Gutenberg...); web-site connectors with a changeable domain; the three-state search flow.

## Plan

1. **Layout: one folder per concept** (mechanical moves, behaviour unchanged):

   ```
   internal/
     core/      shared types and interfaces
     app/       wiring only
     store/     SQLite repositories and migrations
     catalog/   content databases: chain, providers/<name>, metadb (local copies),
                metanode (sync and packs), prebuilt, identify
     indexer/   provider database: pollers, index maintenance, pack/ (index packs)
     source/    providers of content: torznab, rss, telegram, youtube, web, library
     download/  download modules: qbit, usenet, direct, telegram, youtube
     search/    unified search, decide/, quality/
     engine/    grab → track → post-process: unpack/, probe/, nfo/
     library/   scanner, organize, importlist/
     media/     kinds (movie, tv, music, book, game), parse/, platform/
     notify/    notifiers, mediaserver/
     telegram/  the MTProto connection shared by the Telegram source and downloader
     web/       handlers and views
     kit/       config, events, textnorm, auth, pack (signing), fetch (HTTP + solver),
                health, schedule
   ```
2. **Self-describing components**: each source and download module declares its type, label,
   settings fields and constructor next to its code and is listed once in `app/plugins.go`;
   `registry` loses its switches. Adding a source = one folder + one line.
3. **New sources**: a generic *site* connector (declarative: base URL, search path, CSS
   selectors; the domain is one field), library connectors built on it, and YouTube (yt-dlp) as
   source and downloader.
4. **Unified search**: one result card per title with *Have* / *Downloading* / *Available (N
   releases, best quality)* / *Not available → Want it*, availability from the index by provider
   ids; one-click download or want.
5. Later: catalog descriptor (one place per metadata provider), media-kind descriptor, menu and
   settings simplification, setup asks for a source and a download client.

# Review 2026-12-22 — security and quality

Whole code (55k lines of Go) read by area, plus `govulncheck`, `staticcheck` and `go test -race`.
Fixed items are in DECISIONS 2026-12-22. Still open, by priority:

## Security

1. **SSRF guard** (medium). Links from remote data are fetched as they come: the site connector
   follows detail links to any host (`source/site/site.go` around `page.Parse(link)`), and
   Torznab/RSS enclosures and Gutendex formats reach the direct downloader. Plan: a dialer
   `Control` hook in `kit/fetch` refusing loopback, link-local and private ranges for URLs taken
   from remote data (configurable for LAN indexers); the site connector keeps to its base host.
2. **Index packs from Telegram** (medium). Downloaded without a size check, read fully (up to
   512 MiB in memory) before the trust decision, rejected files never deleted, partial files never
   retried (`indexer/indexpack/indexpack.go`, `kit/pack/archive.go`). Plan: size cap before the
   download, manifest first and verified before the items, `.part` then rename, delete on reject.
3. **Prebuilt catalogs and metadata feeds** (medium). Prebuilt manifests are not signed (only
   hashed, from the same host) and their `Filters` go into settings unchecked; feed plans come
   from the unsigned `index.json` and publishers are trusted by name on first use. Plan: sign the
   prebuilt manifest with a key built into the binary; check signed `From/To` against the plan;
   pin the key per feed.
4. **Index pack cursor** (low-medium). A pack's `To` moves the source cursor without checking for
   gaps (`indexpack.go`, cursor update).
5. **Manual import** (low, admin only). The `quality` form field reaches the file name unchecked
   and `place` does not check the destination stays in the root folder; reuse `unpack.SafeJoin`.
6. **Shared download folders** (low-medium). Direct and YouTube folders are keyed by the URL hash,
   so two jobs for one link share a folder and a failed one deletes the other's data.
7. **Shutdown** does not wait for background work before closing the databases; ApplyLanguage
   saves the whole entity after a slow call (lost concurrent edits).
8. Lower: plaintext secrets in `config_json` (protected by 0600 now), Docker image without
   `USER` (the compose file sets it), base images and actions pinned by tag, not digest; first
   come claims the setup on the LAN; SMTP without timeout; media-server path prefixes without a
   separator boundary; yt-dlp without `--ignore-config`.

## Quality and performance

1. **One HTTP helper** in `kit/fetch` (`Get`/`JSON` with limit, typed not-found, clamped
   Retry-After, redacted errors) for the ~12 copies of "GET, check status, LimitReader, ReadAll"
   in catalog providers, sources, packs and prebuilt; one default client instead of nine
   `&http.Client{Timeout: …}` fallbacks; `tmdb.get` onto `catalog.JSONGetter`.
2. **Metadata packs stream** instead of loading the whole catalog 2–3 times
   (`metadb.Since` → `EncodeRecords` → one transaction); `metadb.PutAt` prepares its statements
   once per batch.
3. **Dead code in the Sonarr/Radarr port** (~330 lines: subtitle language parsing, roman
   numerals, movie/tv helpers with no caller) and unused store/registry functions. Decide: delete,
   or keep for upstream parity and say so here. Add `deadcode` to CI.
4. Built-in arr patterns compiled three times at start-up; N+1 queries in the unified search
   (`search.InLibrary` and `Finder.Available` per result); small duplicates (`YearOf`,
   `PlainText`, `slicesHas`, the jobs map in direct/youtube/telegram, repository scan loops).
5. `internal/app` still holds domain logic (catalog runner, Telegram fallbacks).

`TestBacklogPollsAgainSoonAndShowsPolling` can fail under `-race` on a loaded machine (timing,
also before this review).
