# Decisions

One entry per decision: date, context, decision, rejected alternative.

## 2026-12-06 — Web framework: Echo v5
Context: a web app with sessions, CSRF and standard middleware is needed.
Decision: Echo v5 + scs (sessions in app.db) + templ/HTMX.
Rejected: Gin (sessions/CSRF as separate packages), Fiber (fasthttp, not net/http), Chi (router only), Beego (heavy).

## 2026-12-06 — Cloudflare: trawl as a sidecar
Decision: trawl (FlareSolverr-compatible API). Plan B: Byparr, same API.

## 2026-12-06 — Images: references only
Decision: the DB stores only the provider URL/path; the UI loads from the provider CDN.

## 2026-12-06 — No design in this phase
Decision: semantic HTML without CSS; design will be done separately.

## 2026-12-06 — English everywhere
Decision: every text in the project (code, UI, logs, docs, commits) is in English.

## 2026-12-06 — Repository and module path
Context: the prototype lived in `tmp/arrgo` with module `github.com/jpandres/arrgo`; the real repository is `github.com/macklus/arrgo`.
Decision: copy the skeleton onto `feature/base` of the real repository and rename the module to `github.com/macklus/arrgo`.
Rejected: keeping the old module path (imports would not match the repository).

## 2026-12-06 — Go 1.26 toolchain
Context: the latest modernc.org/sqlite, x/text and x/tools require Go 1.26.
Decision: `go 1.26.0` in go.mod and `golang:1.26` in both Dockerfiles.
Rejected: pinning older dependency versions to stay on Go 1.24 (stale SQLite).

## 2026-12-06 — htmx is downloaded, not committed
Context: `htmx.min.js` is gitignored; `go:embed static` fails without it.
Decision: embed with `all:static` (so `.gitkeep` keeps the build working), `make check/build/run` download it when missing, the production Dockerfile downloads it during the build.
Rejected: committing the minified file.

## 2026-12-06 — `make clean` keeps `tmp/`
Context: `make clean` deleted `tmp/`, where the original prototype is kept.
Decision: `make clean` only removes `bin/` and generated files. The dev container's root-owned files are chowned back to the host user at the end of `make up` and `make it`.

## 2026-12-06 — Settings: config.yaml seeds, the database rules
Context: profiles, root folders and media servers appear both in config.yaml and as web settings.
Decision: config.yaml values are seeded into app.db only when the matching table is empty; afterwards the web (app.db) is the source of truth.
Rejected: config.yaml always overriding the database (web edits would be lost on restart).

## 2026-12-06 — Wiring in internal/app
Decision: `internal/app` builds every component from the config; `cmd/arrgo` only parses flags and signals. Integration tests reuse `internal/app`.

## 2026-12-06 — CSRF failures answer 403
Context: Echo's CSRF middleware answers 400 when the token is missing and 403 when it is wrong.
Decision: a custom error handler answers 403 in both cases.

## 2026-12-06 — Extra video qualities
Context: the video scale in the design lacked HDTV, common for TV.
Decision: add `HDTV-720p`, `HDTV-1080p` and `HDTV-2160p` below the WEBRip of the same resolution.

## 2026-12-06 — Users reloaded on every request
Decision: the session only stores the user id; the user row is read on every request so role changes and disabling apply immediately. API tokens resolve to their user the same way.

## 2026-12-06 — Reference prefixes for torrent and NZB links
Context: the router picks clients by reference scheme, but `.torrent` and NZB links are plain http(s) URLs, like direct downloads.
Decision: Torznab/Newznab/RSS links are stored as `torrent+https://...` and `nzb+https://...`; clients strip the prefix.
Rejected: a separate protocol column (the design routes by scheme).

## 2026-12-06 — One job per entity cycle
Context: the state machine has `failed → wanted`.
Decision: a job row follows one entity through attempts: wanted → searching → grabbed → ... → imported. A failure blocklists the release, records history and moves the same job back to wanted for the next candidate. At most one non-final job per entity. Cancelling closes the job as failed.

## 2026-12-06 — Queue refresh by polling
Context: the UI may only load `htmx.min.js`, and htmx's SSE support is a separate extension.
Decision: the queue table refreshes with `hx-trigger="every 3s"`; `/events` (SSE) stays for API clients and integrations.
Rejected: loading the htmx SSE extension or inline scripts.

## 2026-12-06 — Who can add
Decision: admins add, edit, delete, grab and remove downloads; users can search (search now, interactive search, search all wanted) and will request (iteration 7); viewers only read.

## 2026-12-06 — Adding without TMDB
Context: TMDB needs a personal API key.
Decision: movies (and later other kinds) can be added by hand (title, year, optional ids) when no metadata provider is configured, so the workflow can be tested without credentials.

## 2026-12-06 — Component settings in tables with generic forms
Decision: sources, download clients, media servers and notifiers live in their own app.db tables with a JSON config; `internal/registry` describes their fields (`Spec`) so one generic web form, test button and REST shape serve them all.

## 2026-12-06 — qBittorrent in the test stack
Context: qBittorrent 4.6+ generates a random WebUI password on first start.
Decision: `deploy/dev/qbittorrent-init.sh`, mounted in linuxserver's `/custom-cont-init.d`, whitelists private networks for the API. Test stack only.

## 2026-12-06 — Interrupted pipelines restart from verify
Decision: steps are idempotent (an import of an already linked file is skipped), so a job found in downloaded/verifying/unpacking/importing after a restart runs the pipeline again from verify.

## 2026-12-06 — Jellyfin authentication header
Context: Jellyfin 12 refuses the legacy `X-MediaBrowser-Token`/`X-Emby-Token` headers and the `api_key` query parameter (tested against the compose's Jellyfin 12.4).
Decision: Jellyfin is called with `Authorization: MediaBrowser Client="arrgo", Token="<key>"`; Emby keeps `X-Emby-Token`. DESIGN section 10 updated.

## 2026-12-06 — Scans add unknown items
Context: "an existing library is imported".
Decision: a scan that finds a folder of an unknown title adds it to the library (monitored), resolved through the metadata provider when available, otherwise from the folder name. Files that cannot be parsed stay unmapped for manual assignment.

## 2026-12-06 — Files gone from disk are kept as "missing"
Decision: removed files keep their row with status `missing` (so moves can be detected and the user sees what disappeared); the item counts as missing and gets a wanted job if monitored.

## 2026-12-06 — tls-client pinned to v1.16.0
Context: tls-client ≥ 1.17 and its fhttp/utls/quic-go-utls/websocket releases require Go 1.27.
Decision: pin tls-client v1.16.0 with fhttp v0.6.9, utls v1.7.8, quic-go-utls v1.0.10, websocket v1.5.6 (the versions it declares) and set `GOTOOLCHAIN=local` in the images so a newer requirement fails loudly instead of downloading a toolchain.

## 2026-12-06 — Solver clearance reuse
Decision: cookies and user agent of a solved challenge are stored per domain in cache.db for 30 minutes; tier 1 reuses them and the original request is retried with them to get raw XML (the solver's browser may render RSS as HTML).

## 2026-12-06 — Test-only RAR writer
Context: no `rar` binary exists to build fixtures, and the "release in RAR" criterion needs a RAR with a video inside.
Decision: `unpack.WriteStoredRAR` writes RAR 4.x stored archives for tests; multi-volume coverage uses xtractr's MIT fixtures in `internal/engine/unpack/testdata`.

## 2026-12-06 — Notifiers in their own table
Decision: notifiers are components (`notifiers` table, migration app/0004) with the events they subscribe to; the dispatcher sends in the background and never blocks the workflow.

## 2026-12-06 — One Telegram account per instance
Decision: a single user account ("main", session `/config/telegram/main.session`) serves every Telegram source and the native downloader. api_id/api_hash come from config.yaml or, if absent, from the web settings.
Rejected: several accounts per instance (more UI and per-source account selection for little gain now).
Superseded on 2026-12-22 by "Download sources and several Telegram accounts".

## 2026-12-06 — Telegram behind an own interface
Decision: `telegram.API` covers login, resolve, history, messages, download and push updates; `GotdAPI` implements it with gotd/td, `telegram.Fake` backs every test. Resolved channels (with their per-account access hash) are cached in app.db settings because resolving usernames is heavily rate limited.

## 2026-12-06 — Split Telegram releases are one item
Decision: parts of one release (`.7z.001`, `.partN.rar`, `.mkv.001`) posted in the same batch become one index item whose reference lists every message (`tg://<chan>/<m1>,<m2>`); the downloader fetches all parts into one folder and the pipeline unpacks them.

## 2026-12-06 — Multi-episode files
Context: `library_files` has one entity per file, but `S01E02E03` belongs to two episodes.
Decision: migration app/0005 adds `file_links(file_id, entity_id)` for the extra episodes; HasFile/BestQuality/FilesForEntity consider links.

## 2026-12-06 — Season packs
Decision: no separate "season job". Episode jobs search normally; a full-season release gets a score bonus when two or more episodes of the season are missing (a penalty otherwise), and episodes covered by a pack already downloading are skipped. The pack is imported per episode and the sibling wanted jobs are closed.

## 2026-12-06 — Index packs only for Telegram sources
Context: Torznab/RSS items carry indexer links that may embed API keys and are not verifiable by others.
Decision: index packs export Telegram channels only (references `tg://<channel_id>/<msg>` without access hashes); importing requires the channel as a local source so items can be sampled over MTProto and later downloaded.

## 2026-12-06 — Trust policy for packs
Decision: trust on first use per publisher key. Packs an admin uploads or fetches by URL trust a new publisher at once (the admin chose the file); packs discovered in channels from unknown publishers wait for approval. A known publisher name with another key is refused. Trust can be changed to auto/ask/blocked.

## 2026-12-06 — Metanode scope: TMDB, popularity-bounded mirror
Context: DESIGN section 6 lists TMDB, MusicBrainz (dump + replication), Open Library (monthly dump) and IMDb TSV + Wikidata as metanode providers; mirroring all of TMDB means ~1M API calls, and the music/book dumps are tens of GB.
Decision: the metanode maintains TMDB (movies and TV) seeded from the daily ID exports above `metanode.min_popularity`, refreshed through `/changes`. Packs are lite (core.Entity records). Music and books resolve through their live APIs. Recorded in PROGRESS as an open point for the user.
Rejected: a full TMDB mirror (cost) and dump-based MusicBrainz/Open Library mirrors in this iteration (done later, see "Metanode for every provider").

## 2026-12-06 — Metadata feeds over HTTP
Decision: a metanode serves `index.json` and its signed packs publicly at `/packs/meta/` (read only, nothing else exposed); friends list feed URLs in Settings → Packs. Signatures, not transport, carry the trust.

## 2026-12-06 — Retry after a lost race on failure
Context: after a failure the immediate re-search may run while the failing pipeline still holds the job, and silently skip it.
Decision: a failed job is saved as wanted with `wait_until = now`, so the next tick searches it if the immediate re-search could not.

## 2026-12-06 — The dev container runs arrgo by itself
Context: the `arrgo` service ran `sleep infinity`, so `make up` showed nothing on :7878 until `make run`; and `go build` failed in the container because git refuses the host-owned `/src` (VCS stamping).
Decision: the dev image marks `/src` as a git safe directory, and `deploy/dev/arrgo-dev.sh` builds and runs arrgo in a loop (`make restart` inside rebuilds it, `make logs` on the host follows it). `make it` starts the container with `ARRGO_AUTOSTART=0` so the integration tests run against a quiet `/data`.

## 2026-12-06 — Name parser rules in the database
Context: downloaded files and Telegram uploads use many naming schemes the hard-coded parser did not know (`Cap.102`, "Temporada 1 Capitulo 3", `2of6`, bare `E05.mkv` inside a season folder), and new ones appear.
Decision: the TV and movie parsers are driven by regular expressions with named groups (`internal/media/parse/rules.go`), stored in `parse_rules` (app migration 0009). Builtin rules are synced from the code on every start (pattern updates ship with arrgo; the enabled flag is the admin's), admin rules are added in Settings → Parsing and must parse their example. The schemes come from the common scene/P2P conventions, fansub naming and Spanish tracker formats (also handled by Sonarr/Radarr, guessit and PTN); no external code was copied. The parse version stored in the index is `Version*100000 + generation`, where the generation is bumped when the hash of the enabled rules changes, so the index is re-parsed after every change. Files inside folders take the missing season/title from up to three parent folders.
Rejected: a hard-coded list only (needs a release for every new scheme); rules in config.yaml (no testing UI, no example check).

## 2026-12-06 — Metanode for every provider
Context: the user asked to extend the metanode beyond TMDB to every provider possible (DESIGN section 6: MusicBrainz, Open Library, IMDb + Wikidata).
Decision: a `metanode.Source` per provider and one node (database, packs, feed) per provider, all on one instance (`metanode.providers`), served at `/packs/meta/<provider>/` with a directory `index.json` so friends add one URL.
- MusicBrainz: the JSON dumps (`release-group.tar.xz`), not the PostgreSQL replication packets (they need a full MusicBrainz database). A new dump is detected through `LATEST` and fully compared; dumps come twice a week, which is fresh enough for albums. Track counts are not in that dump (they were unused anyway).
- Open Library: monthly works and authors dumps (authors through a scratch table, not memory), works without covers skipped by default; between dumps the `recentchanges` feed refreshes the works the node carries (bounded by `max_changes`).
- IMDb: the TSV datasets (ratings → titles above `min_votes`, episodes, basics), TMDB ids from Wikidata SPARQL (P4947 movies, P4983 series; optional). Keyed by IMDb id; it comes after the TMDB API in the chain, so it serves when there is no key and no TMDB packs.
- metadb now stores data only when it changed (deltas carry real changes), sweeps what a full import no longer contains into tombstones (published in deltas), and indexes every id of a record (`entity_ids`) so `imdb:`/`tmdb:` ids resolve across databases. Music and books are searchable as "Artist - Album" / "Author - Title".
Rejected: one provider per instance (more containers for the same friend); keeping everything in memory during dump imports.

## 2026-12-07 — Integrating the UI design
Context: the user delivered a design package (arrgo.css, prototype screens) written for a React app; arrgo renders templ views with htmx.
Decision: the stylesheet is embedded unchanged (`static/arrgo.css`) and the views emit its markup. Server-specific needs go to `static/app.css` (inline action forms, link-based filters, `[hidden]`) and behaviour to a small `static/arrgo.js` (theme, `/` shortcut, menus, result keyboard navigation): no framework and no build step. New server features the design needs: global search (`/search`, `/ui/search`) over the library and every metadata provider, a monitor toggle per item, a month calendar. A logo is optional (`static/logo.svg`). The "no CSS" rule is replaced by "design in arrgo.css".
Fix found on the way: `/static/*` answered 404 for every file (the embedded FS keeps its `static/` prefix), so htmx never loaded; it is served from `fs.Sub` now, with a test.

## 2026-12-07 — First-run setup and access modes
Context: the user asked for a setup on the first start whose first step chooses whether a login is required; with a login there is a single administrator (admins and non-admins must stay distinct), without it everyone enters directly.
Decision: settings `auth.mode` (`users` | `open`) and `setup.step` (`access` → `library` → `done`). Until the setup is done every page redirects to its current step. Step 2 is the "current library" step of the design (root folders per kind, existence and write checks, monitor toggle, background scan); the design's language step is left out (it needs TMDB languages and renaming). In open mode a pseudo user (id 0, role admin) is set on every request and on API calls without a token; account pages redirect to Settings → Users. The single admin is enforced in the web layer (no admin role on create or update) and in `CreateAdmin`. Installs from before the wizard (users exist, no setting) keep requiring a login and skip the setup.
Rejected: open access as read-only viewer (the user asked for direct entry); several admins.

## 2026-12-07 — Library language
Context: the user asked for a setup step after the login with the library language and "force my library to be in this language" for existing and new items or only new ones, warning to pause Plex/Jellyfin during the first rename; stored as a setting.
Decision: settings `metadata.language` (TMDB code) and `library.force_language` (`all` | `new`), editable in Settings → General. The entity title stays the provider's (default TMDB language): release names and searches rely on it. TMDB details append `translations`; the translation goes to `Extra["local_title"]` (also an alternative title for matching) and the overview. Naming uses `media.NameTitle` = `Extra["name_title"]` when set. New items (Engine.Add) get `name_title` in both modes; with `all`, `ApplyLanguage` fetches `/translations` for every movie and series, sets `name_title` and renames through `OrganizeQuiet` (no media server notifications) after the setup scan, when the setting changes and on scans that find new items. Music and books are left out (titles are native).
Rejected: sending TMDB's `language` parameter (the main title would become the translation and searches would miss English-named releases).

## 2026-12-07 — Release images on GitHub Container Registry
Context: the user asked for an image to be built in the GitHub repository on every new release.
Decision: a GitHub Actions workflow on `release: published` (and by hand with a tag) runs `make check`, then builds `deploy/Dockerfile` with buildx for linux/amd64 and linux/arm64 and pushes to `ghcr.io/<owner>/<repo>` with docker/metadata-action semver tags (`X.Y.Z`, `X.Y`, `X`, `latest`; pre-releases only their exact tag). The build stage runs on `$BUILDPLATFORM` and cross-compiles (static Go), so only the final `apk add` needs QEMU. Authentication with `GITHUB_TOKEN`; GitHub Actions cache for layers. The production compose example now uses the published image.
Rejected: Docker Hub (needs an account and secrets); building on every push to main (the user asked for releases).

## 2026-12-07 — Telegram settings as a three-step wizard
Context: the user asked that Settings → Telegram first ask for api_id and api_hash, then only the phone/code/verification login, then only "Logged in as" until logout.
Decision: the step is derived from the state, not stored: no credentials → step 1; credentials but no authorized session (or a login in progress) → step 2; authorized → step 3. Saving requires both values and restarts the Telegram client so new credentials apply. Logout deletes the session and clears the stored api_hash (the api_id stays as a suggestion), which returns to step 1. Before logging in, "Change api_id and api_hash" clears the hash too; it is hidden when the credentials come from config.yaml, which the web cannot change.
Superseded on 2026-12-22: each account has its own page with the login steps, and logging out keeps the account and its application ("Download sources and several Telegram accounts").

## 2026-12-07 — Live item count while a source polls
Context: the user asked that after **Poll now** the item count refresh every 5 seconds so progress is visible.
Decision: the indexer status gains `Polling` (set by PollNow and while a poll runs). The Items cell is a templ component; while `Polling` it carries `hx-get="/settings/sources/:id/items" hx-trigger="every 5s"` and swaps itself, and the fragment without the trigger ends the reloads. Since a Telegram poll reads at most 2000 messages, a source can report `HasMore()`; the indexer then polls again after 3 s and keeps it shown as polling, so the count grows during the first history walk instead of jumping once per interval.
Rejected: server-sent events for the count (more moving parts for one number); polling the whole page.

## 2026-12-07 — Available page
Context: the user asked for a main menu entry next to Calendar to see what is available, with filters by source.
Decision: `/available` (viewer role) lists index.db items through `Index.Browse` (source, kind, FTS title, limit/offset), ordered by id descending (arrival order, uses the rowid; `published_at` is often empty and would need a sort over the whole table). Source pills carry the per-source counts already used by Settings → Download sources. Read-only for now: grabbing from this list is left for later.

## 2026-12-07 — Load all (backfill) for sources
Context: the user asked for an option next to Poll now to load all the content a source already had, warning that it can take long and be rate-limited.
Decision: an optional `core.Backfiller` interface (`Backfill(ctx, token) (items, next, err)`, "" = start / end). Telegram reads its history from message 0 in pages of MaxPerPoll (2000) messages; Torznab/Newznab page `t=search` with `offset` (100 per page) and the indexer manager stops when a page is empty or repeats the previous first GUID (indexers that ignore offsets). The indexer runs it in the background beside the normal poller, stores and announces items like a poll, waits out RetryAfter/FloodWait without counting failures, stops after 5 other consecutive errors, and saves the token in the `backfill.<source id>` setting so a restart or a sources reload resumes it. RSS has no history and no button. The Telegram first poll keeps reading the whole history as before.
Rejected: resetting the poll cursor (would replay the live cursor and hide progress); a separate table for backfill state (one setting per source is enough).

## 2026-12-07 — Available filters, audio and subtitles, episode titles
Context: the user asked for the Available columns to be the filters, columns for video and audio quality, language and subtitles, episodes without the series name, and parse rules for three Telegram naming styles.
Decision: the parser reads `Audio` (codec, channels, Atmos) and `Subs` (multi, language code, or "yes"); the language ignores subtitle words. index.db gains `audio` and `subs` columns (migration 0003); parser version 5 re-parses the index on start. Header selects are filled from `Index.Facets` (distinct values, most common first) with All and None; they submit an empty `<form id="available-filters">` through `form=` attributes and `data-autosubmit` in arrgo.js. Episodes show `SxxEyy` and, when the parsed series title matches a library series (`title_norm`), the episode title found with `tv.Covers` (the user chose this over plain SxxEyy). New rules: clean `telegram-handle` (`@channel`), tv `nxnn-leading` (`34x12 Title`), tv `title-number` (title without digits + 2–3 digit absolute episode, so `Apollo 13` style names with years or 4-digit numbers stay movies); a numeric "group" (`Show - 01`) is not a release group.

## 2026-12-07 — Shared TMDB key in release builds
Context: TMDB's API form asks for many details; Sonarr/Radarr need no user key because they go through their own metadata proxy (SkyHook) with the project's key. The user chose: ship a project key in releases, keep the personal key option, and the user's key always wins.
Decision: `app.DefaultTMDBKey` is set with `-ldflags -X` at build time from the repository secret `TMDB_API_KEY`, passed to `docker build` as a BuildKit secret (`RUN --mount=type=secret`, so it is not in the image history). Precedence: Settings → General key, then config/env `tmdb.api_key`, then the built-in key; Settings → General says which one is in use. The getting started guide explains how to request a personal key.
Rejected: using Sonarr/Radarr's proxy (their infrastructure); a build arg (visible in `docker history`); a public metanode for now (needs an always-on server; packs already allow it later).

## 2026-12-07 — Port of the Sonarr and Radarr parsers
Context: the user asked to review and copy every regex Sonarr and Radarr use, so no content is missed.
Decision: port, not translate. The C# regexes are copied verbatim into `internal/media/parse/arr/{tv,movie,quality,language,group}` and run with `github.com/dlclark/regexp2`, which implements the .NET dialect (lookarounds, backreferences, repeated captures) Go's RE2 lacks; the surrounding C# logic (ParseTitle, ParseMatchCollection, ParseMovieTitle, QualityParser, LanguageParser, ReleaseGroupParser) is ported faithfully and checked with the upstream NUnit cases converted to Go tables. Both projects are GPL-3.0 like arrgo; every file names its upstream path and commit. Title regexes are stored as builtin parse rules with `engine` sonarr/radarr (so they can be disabled, and admins can add rules in that syntax). The full parser runs both: Sonarr's/Radarr's reading wins, arrgo's when it names the season and Sonarr only found an absolute number or a season pack (Sonarr fixes those with scene mappings arrgo lacks); Sonarr results without a series title go to arrgo, which reads folders. Guards for arrgo's movie/TV guessing: a 4-digit "season+episode" or absolute number that is a year is not an episode; release groups that are tags (DL, x265) are dropped; quality guessed only from the file extension is ignored. Performance: about 1.4 ms per name, so the indexer parses on one worker per CPU; patterns starting with `.*` are anchored at the start as .NET does internally.
Rejected: hand-translating the regexes to RE2 (lookarounds and repeated captures do not translate, and the upstream tests could not be reused as is); replacing arrgo's rules (they read Spanish tracker and Telegram names Sonarr does not).

## 2026-12-07 — Connectors tab with media providers and local catalogs
Context: the user wants releases from the sources to be linked to provider entries, starting with a complete first indexing of each provider; Settings → Connectors gets two tabs (the current sources, and media providers to choose what to download, set keys and start the first indexing), the space warned about, and the shared TMDB key only when the catalog is downloaded.
Decision: the metanode sources (IMDb datasets + Wikidata, TMDB exports + API, MusicBrainz JSON dumps, Open Library dumps + changes) also run on normal instances into their meta-<provider>.db, without publishing packs. Per provider settings `catalog.<p>.enabled` and filters (`min_votes`, `min_popularity`, `require_cover`; defaults from config, IMDb 1 vote), a first indexing started by hand, then an hourly check that updates enabled, indexed catalogs on the provider's schedule (paused after an error until the admin acts). Progress shows titles stored, size and free space (statfs of /config). The TMDB key moves from General to this tab. The shared key is used only when the IMDb or TMDB catalog is enabled; the TMDB catalog requires the user's own key (one API call per title would abuse the shared key). Linking indexed releases to catalog entries is the next step.
Rejected: bulk downloads through the provider APIs (hours and rate limits; TheTVDB needs a subscription); keeping the dump files on disk (streamed instead).

## 2026-12-07 — Local catalogs download everything by default
Context: the user asked to download each catalog completely, ignoring popularity and votes.
Decision: catalog defaults are "everything": IMDb 0 votes (also unrated titles; 0 no longer falls back to 1000 in the source, metanodes keep their config default of 1000), TMDB popularity 0, all MusicBrainz release group types, Open Library without the cover filter; each filter stays available per catalog. IMDb's import was rewritten to keep memory bounded: movies are written as they are read, episode titles and episodes go through the meta DB's scratch table keyed `p/<series>/<season><episode>/<id>`, and each series reads its episodes with one ordered range. The first TMDB seed skips titles already stored, so an interrupted 10-hour seed resumes. Estimates shown: about 25 to 40 GB for everything, most of it Open Library (40 million works).

## 2026-12-07 — Catalog imports with small memory
Context: the first real import of the complete IMDb catalog exhausted the user's laptop memory; the user asked to write data to disk every little while.
Decision: the IMDb import keeps only numeric ids in memory (votes and kept series as `map[int32]…`); movies are written as read, series JSON and episode titles go to the scratch space, and series are written with their episodes 100 at a time; the batcher clears its slots after each write. The scratch space moved from a table of the catalog to its own SQLite file `<catalog>.scratch`, deleted after each import (meta migration 0003 drops the old table), so imports leave no free pages behind. Measured: complete IMDb (911k movies, 381k series, about 9 M episodes) in 12 minutes, 186 MB peak RSS.

## 2026-12-08 — Development images
Context: the user wants to deploy unstable builds on a Synology for testing, without any chance of confusing them with a release.
Decision: a separate workflow `dev-image.yml` builds the release Dockerfile (amd64 + arm64, after `make check`) only when run by hand, from any branch (the user does not want a build per push). Tags: `dev` (moving) and `dev-<sha7>` (pinnable); the binary version is `dev-<sha7>`. Release tags and `latest` stay exclusive to `release-image.yml`. A newer run cancels the build in progress.
Rejected: a build on every push (the user's choice); GitHub pre-releases (`vX.Y.Z-dev.N`) for every test build (noise in Releases, manual step each time); adding the dev path to the release workflow (risk of moving `latest`).

## 2026-12-08 — Workflows check out with git clone
Context: the first dev image run failed in `actions/checkout@v4` ("couldn't find remote ref" for a 64-character id): the repository uses SHA-256 object format and the action initialises a SHA-1 repository before fetching by commit id.
Decision: both workflows replace `actions/checkout` with a shallow `git clone --branch <branch or tag>` authenticated with `GITHUB_TOKEN` (the token is removed from the remote URL right after); `git clone` detects the remote's object format. The dev image version comes from the cloned `HEAD`.
Rejected: converting the repository to SHA-1 (rewrites every commit id and the published branch).

## 2026-12-08 — Setup folder browser
Context: the user asked for a way to see the existing folders and pick them in the setup's "Your current library" step.
Decision: the prototype's design (Browse button, `.fs` panel already in `arrgo.css`) rendered by the server: `GET /setup/browse?kind=…` lists the subfolders of the row's input (htmx `hx-include`), or `/data` when empty, or the nearest existing parent of a path that does not exist. A click on a folder opens it and replaces the row's input out of band (`hx-swap-oob`), so the folder shown is the one chosen; `..` goes up; Done removes the panel. Only directories (also symlinked ones) are listed, without hidden, `@` (Synology `@eaDir`) and `#` folders; at most 500 listed, item counts only up to 300 folders (one directory read each). The endpoint uses the setup's guard: only during the library step, the administrator or anyone in open mode, like the step itself.
Rejected: a JSON API plus client-side rendering (the rest of the UI is server-rendered htmx); restricting browsing to `/data` (libraries can be mounted elsewhere, and the step already accepts any path).

## 2026-12-08 — Catalogs in the setup, scan after their first indexing
Context: the user wants to choose the local catalogs (IMDb and the rest) in the setup, before the library folders, so the indexing can identify everything.
Decision: a new setup step 3 *Local catalogs* (the library becomes step 4) lists the catalogs of Media providers with their estimates and filters; IMDb is ticked when none is enabled (minutes, no key, enables the shared TMDB key); the TMDB catalog asks for the user's own key in place. Continue saves the choices and starts the first indexing of the ticked catalogs. Because the scanner turns folders it cannot identify into entities without provider ids, and unchanged files are not identified again, the scan after the setup runs per root folder and waits while a catalog covering its kind runs its first indexing (`App.CatalogFirstIndexing`); the periodic scans skip those roots too (`Scanner.Hold`). Updates of indexed catalogs never hold scans. A failed indexing ends the wait and the scan runs with the live providers.
Rejected: scanning at once and re-identifying unmatched items later (no re-identify step exists yet, and it would rename or move twice with a forced language); waiting for every catalog (Open Library takes hours and would hold movies).

## 2026-12-08 — Prebuilt catalogs
Context: the user asked whether already indexed catalogs can be downloaded instead of waiting hours, through git, an image or another way.
Decision: GitHub release assets. A workflow (weekly and by hand) runs `arrgo catalog build`, which indexes the dumps into a fresh meta DB, VACUUMs it and packs it with zstd into parts of 1.9 GB (asset limit 2 GiB) plus `manifest.json` (format, provider, last meta migration, build time, items, catalog options, size, SHA-256 of the database and of each part). Each provider has a pre-release `catalog-<provider>`; parts are named with the build time and uploaded before the manifest, and old parts deleted after, so a download in progress never breaks. Instances download from `catalog.prebuilt_url`, check every hash, refuse a schema newer than their migrations and less than twice the size free, then replace the content of the open meta DB with SQLite's backup API (online restore: readers keep the old content until it commits, an aborted restore rolls back), apply newer migrations and take the catalog options from the manifest. The sync state travels inside the DB, so later updates are incremental. A failed or missing download falls back to indexing the dumps. Only MusicBrainz (CC0) and Open Library (open data; with covers, since the complete catalog does not fit a hosted runner) are published; IMDb and TMDB terms forbid redistribution. Integrity relies on HTTPS from the project's own repository plus the hashes; no signature, since the signing key would live in the same repository's secrets as the workflow that builds the files.
Rejected: git or Git LFS (100 MB file limit, 1 GB LFS quota); a Docker image with the data (stale, needs an init step to copy into /config, GBs per update); metadata packs (re-importing records takes much longer than restoring the database); swapping the DB file (the open *metadb.DB is shared by the metadata chain).

## 2026-12-08 — Dump downloads retry and resume
Context: the first Open Library prebuilt build failed on a connection reset from Internet Archive (it hosts Open Library's dumps) at the very first request; a reset in the middle of a dump read for hours would lose the whole import.
Decision: every metanode request retries network errors, 429 and 5xx up to 6 times (waits 5 s doubling); HEAD falls back to GET; dump bodies resume after a broken connection with `Range` on the final URL and `If-Range` on the ETag (strong only) or Last-Modified, up to 20 times, and give up when the server answers anything but 206 (file changed or no ranges). 404 and other 4xx are not retried.
Rejected: retrying the whole sync (hours of work lost per reset); downloading the dumps to disk first (several GB of extra space, also on instances).

## 2026-12-10 — Catalogs at start-up
Context: the user asked for the prebuilt catalogs to be downloaded when the service starts, without going through the web.
Decision: `catalog.autostart` (comma separated, so `ARRGO_CATALOG_AUTOSTART` works; lists cannot be set from the environment) enables the listed catalogs at start-up only when their `enabled` setting was never written, so an admin's choice in the web wins; their first indexing uses the prebuilt catalog when one is published. Every first indexing records how it was started (`catalog.<p>.first` = prebuilt or index); at start-up, before the library scan, an enabled catalog with that mark and no `last_sync` starts again the same way, so a download or indexing cut by a restart continues. A sync stopped by the shutdown no longer stores "context canceled" as the catalog's error. Failed catalogs are not retried. Updates stay incremental from the provider's dumps; the weekly prebuilt catalog is not downloaded again.
A real run (fresh /config, both prebuilt catalogs: MusicBrainz 4.7 M release groups in 7.5 min, Open Library 9.6 M books in 9.5 min, about 105 MB RSS) showed that the start-up scan of music and books, postponed while their catalogs were installed, only ran at the next periodic scan (6 hours): the scanner now remembers postponed root folders and scans them as soon as the catalog's first indexing ends (`Scanner.ScanPostponed`). The `-wal`/`-shm` files SQLite leaves next to the downloaded database are removed with it.
Rejected: downloading the prebuilt catalog of every enabled catalog at each start (would replace data the hourly updates already keep current); a list key (not settable from the environment).

## 2026-12-10 — Settings → Metadata providers with metadata provider tiles
Context: the user asked to rename Connectors to Providers, with Metadata providers as the first tab explaining what they are for, one big square button per provider (logo, name below) filling the row, a green border when connected and an amber one with "Click to connect" when not, and a panel below that asks what is needed and, on save, starts working. The user wrote the labels in Spanish; the UI stays in English as the project rules require ("Providers", "Metadata providers", "Click to connect").
Decision: the section pill points to `/settings/providers`; the subnav lists Metadata providers then Sources (URLs unchanged). Tiles are links to `?p=<provider>` that htmx swaps in place (`hx-select="#providers"`, URL pushed), so they also work without JavaScript; the panel is server-rendered. Connected means the catalog is enabled or, for TMDB, a key is in use (own, config or the shared key with IMDb connected). **Connect** does everything in one POST: options saved, catalog enabled, first indexing started (prebuilt when "Download it already indexed" is ticked, the default where published); a catalog already indexed is just enabled again. TMDB's panel asks for the own key; the TMDB catalog is an extra tick (about 10 hours). **Disconnect** turns the catalog off and keeps its database. Tile colours use the design tokens `--ok` and `--upg` (the design's warning colour) in `app.css`; four columns, two on phones.
Logos: `static/providers/<provider>.svg` are simple marks drawn for arrgo in each provider's colours, not the official logos (their brand terms vary; IMDb's is restrictive). Dropping an official SVG with the same name replaces one.
Rejected: client-side tabs or a modal (the rest of the UI is server-rendered htmx and the panel must survive a reload); keeping the separate Save and Start first indexing steps for unconnected providers (the user asked for one action).


## 2026-12-14 — Setup: renaming existing items is coming soon
Context: the user asked that the setup's "Force my library to be in this language" not allow its first option ("For what I have and what is new") and say it will be available soon.
Decision: only the setup step changes. The first radio is rendered `disabled` with "Coming soon: renaming the folders and files you already have will be available here shortly.", the second is always checked, and the Plex/Jellyfin note is not shown. The setup POST stores `library.force_language = new` whatever is sent, so a crafted form cannot turn it on. Settings → General keeps both options unchanged.
Rejected: hiding the option (the user asked for it to be shown with the notice); also disabling it in Settings → General (the user only named the setup).

## 2026-12-14 — reload.sh in the dev container
Context: the user asked for a script to reload from the container that looks at what changed (web, api) and restarts only the parts that need it.
Decision: arrgo is one binary, so the parts are: **static** (CSS, JS, images), **web** (templ views) and **api** (Go, SQL migrations, go.mod/go.sum, config.dev.yaml). The dev compose sets `ARRGO_DEV_STATIC_DIR=/src/internal/web/views/static` and the server then serves `/static/` from disk instead of the embedded copy, so static changes need no restart at all. `deploy/dev/fingerprint.sh` hashes each part (tests and generated `*_templ.go` left out); `arrgo-dev.sh` stores the fingerprint taken before each successful build in `/tmp/arrgo-dev.built`; `reload.sh` compares, and for web/api changes runs `templ generate` + `go build` first and only then stops arrgo (the loop rebuilds from cache and starts it), waiting for `/api/v1/health`. A failed build leaves the running arrgo alone. `deploy/dev` is on the container's PATH; `make reload` runs it too; `make restart` stays as the unconditional restart.
Rejected: a file watcher (air or similar: another tool in the image and restarts on every save); serving templ views from disk (templ compiles them to Go); restarting on test-only changes.

## 2026-12-14 — Live metadata providers
Context: the user asked to add every free metadata provider from a list proposed for all kinds (TheTVDB excluded: it needs a paid subscription or licence; ISBNdb is paid; Spotify left out because its developer terms restrict using its metadata outside Spotify playback; comics and audiobooks would be new media kinds, a scope change).
Decision: live providers have one of three roles. **Search** (TVmaze, AniList, MyAnimeList, AniDB, Discogs, Deezer, Google Books, Hardcover, BookBrainz) implement `core.MetadataProvider` plus `core.IDKeyer`: their ids live under their own key in `Entity.IDs`, and `metadata.Chain` only sends them ids written `<key>:<id>`, so a TVmaze number is never taken for a TMDB one; bare ids and the old prefixes (tmdb, imdb, mbid, olid, isbn, passed bare through `metadata.GetID`) never reach them. They come after the catalogs and TMDB (first with results wins); `<key>: text` in a search goes only to that provider, and keyed lookup results carry `Extra["lookup_key"]` so the add forms use `metadata.Key`. Series without a TMDB id refresh by their keyed id. **Enrich** (Fanart.tv, OMDb, Last.fm, TheAudioDB, ListenBrainz, Wikidata, Anime-Lists) implement `core.Enricher`; the chain runs them after every successful `Get` and they only fill empty values (`metadata.Fill`); failures are ignored. New extra keys: rating_imdb, imdb_votes, rating_rt, rating_metacritic, rated, awards, genres, bio, listeners, popularity, lastfm_listeners, lastfm_playcount, label, catno, series, series_position, pages, publisher, language; new image keys: logo, clearart, banner, thumb. `Extra["tags"]` stays the user's. **Lists**: Trakt import lists (list, watchlist, popular, trending; public data, client id only); entries need a tmdb id (details from TMDB).
Each provider is a package under `internal/catalog/<name>` exposing `Info` (label, kinds, role, about, signup URL, terms, fields) and `New(base, cache, creds)`. Settings → Metadata providers shows them as tiles under Movies and series, Anime, Music, Books and Several kinds; state and keys are settings `provider.<name>.enabled|<field>`; providers are always in the chain behind a gate (`metadata.Gate`/`EnrichGate`) that answers `ErrNotConfigured` while off, so connecting needs no restart. Secrets are never rendered; an empty field keeps the saved one. `JSONGetter` gained `Auth` (credentials outside the cache key), `Post` (GraphQL), `GetRaw` (XML, gzip) and `Check` (errors sent with HTTP 200 — GraphQL, OMDb — are returned and not cached).
No local catalogs for them for now (only TVmaze, Discogs, AniDB titles, ListenBrainz and BookBrainz publish dumps or full listings): they are asked live with answers cached a day (searches) or a week (details). Logos are simple marks drawn for arrgo, like the existing ones.
Unverified: several official docs refused automated fetches (Discogs, Last.fm, Deezer, AniList, MAL, AniDB, Fanart.tv, Trakt); those clients follow the known APIs and are tested against fakes only. AniDB's imdb/tmdb resource codes (43/44) are unconfirmed (the ids stay empty if wrong).
Rejected: merging the results of every search provider (duplicates of the same title with different ids); enrichers overwriting the main provider; storing keys in config.yaml only (the panel is where users connect providers).

## 2026-12-14 — Fewer live providers, connected at start, local copies, tile states
Context: the user asked to remove OMDb, Trakt, MyAnimeList, AniDB, Discogs, Last.fm, TheAudioDB, Google Books, Hardcover and Fanart.tv for now (to be taken up later), to connect the rest directly when the service is installed, to keep local copies where a provider allows it, and to show tiles green when connected, grey when not and with a red border on errors.
Decision: the ten are taken out of `liveDefs` and the Trakt import list types out of the registry; their packages, logos and the import list runner's Trakt support stay in the repo, unregistered, so bringing one back is one line. The seven left need no key and are on by default (`catalog.live_providers`, default true; tests set it false so they never reach the internet); a stored `provider.<name>.enabled` (an admin's Connect/Disconnect) always wins.
Local copies: TVmaze (`/shows?page=N`, ~400 pages) and AniList (GraphQL `Page`, ~450 pages of 50) can list everything, so they get catalogs (`catalogDef.Live`, meta-tvmaze.db / meta-anilist.db) synced by `metanode.TVmazeSource` / `AniListSource`: a full re-read each time (daily / weekly) with a sweep, never sweeping on an empty listing; their pages bypass cache.db. A live copy is on while its provider is connected unless turned off (`catalog.<p>.enabled = false`), starts by itself (at start-up and on Connect), is kept out of the catalog list (shown in the provider's panel, not in the setup) and library scans do not wait for it. `metadata.WithLocal` answers searches from the copy once indexed and details/episodes live, falling back to the copy when the API fails. Not copied: Wikidata (dumps of hundreds of GB), BookBrainz (PostgreSQL dumps only), Deezer and ListenBrainz (nothing suitable); Anime-Lists already downloads its whole file daily.
Tiles: classes `on` (green border), `off` (grey tile, greyscale logo) and `err` (red border, `--miss`) for catalogs and live providers alike. A catalog is red when its last run failed; a live provider when its last call failed (kept in memory by the gates' `Report`, cleared by the next success, a disconnect or a restart) or its local copy failed.

## 2026-12-14 — Games
Context: the user asked for games as a complete media kind (library, search, download, import) for PC, current consoles and retro.
Decision: `core.KindGame`; a game is one title on one platform (`Extra["platform"]`, a slug of `internal/media/platform`, which lists about 50 platforms with release-name aliases, exclusive file extensions and Newznab categories). Folder `Platform/Title (Year)` (`FolderDepth` 2); the whole download is imported keeping its folders (installers need them), junk and empty files left out; `core.ArchiveKeeper` lets games keep `.iso` and single-file `.zip`/`.7z` ROMs as they are while scene `.rar` sets are unpacked. No media-server notification and no `.nfo` for games.
Parsing (`parse.Game`): scene names (title up to the first platform tag, version, year or flag; platform tags count only upper case or with a digit, so "Big Mac" stays a title), repacks, GOG, No-Intro/Redump names (trailing article moved back). Platform from the name, the extension, the category, or PC for PC-only groups. Qualities `Rip < Repack < Scene < Image < DRM-free < Verified`; Verified is set on import when every disc/cartridge file (or the only file of a .zip) has a SHA-1 (or CRC32 and size) listed by the retro catalog for that platform (`rom_hashes` table in the meta DB, migration meta/0004). Default "Games" profile (Repack..Verified, no upgrades, Update/Patch/Crackfix/Hotfix/DLC/Trainer/OST/Soundtrack blocked) also added to existing installs; a games root folder only on new installs. Indexers: plain search with `cat=1000,4000`; category hints 1000–1999, 4000 and 4050 parse as games.
Providers, all keyless: **Retro games** local catalog (`catalogDef.Default`: on from the first start with `catalog.live_providers`, indexed by itself, weekly) built from libretro-database DATs (No-Intro, Redump, FBNeo, libretro dat/ files; metadat for year, developer, publisher, genre); ids `<slug>:<key>` behind `metadata.Keyed` ("libretro:snes:super-mario-world") so the chain routes them; a platform that fails to download keeps its data and nothing is swept that time. **Steam** (store search category 998 = games, appdetails; no local copy: `ISteamApps/GetAppList` is gone and `IStoreService/GetAppList` needs a key). **Wikidata (games)** (wbsearchentities + SPARQL, video games only, platforms mapped from 70 Wikidata items, Steam/IGDB ids); the Wikidata enricher also fills game ids, and its queries now carry `hint:Query hint:optimizer "None"` (they timed out live) and fall back from "en" to "mul" labels. Game searches ask every game provider and list their results together (they cover different platforms); `Query.Platform` narrows them.
Rejected: one entity per game across platforms (downloads, folders and quality are per platform); IGDB, RAWG, TheGamesDB and ScreenScraper for now (they need a key or account, like the providers set aside earlier); MAME's full DAT (6.7 MB) instead of FBNeo's; TOSEC sets (too big).
Credits: libretro-database is CC BY-SA 4.0 (No-Intro, Redump), credited in docs/games.md; the raw DATs are not re-hosted.

## 2026-12-14 — AniList rate limit
Context: the AniList copy failed at page 31 with "retry after 39s: rate limited": AniList allows 90 calls a minute, but 30 while it runs degraded, as it does for long stretches.
Decision: the AniList client waits 2.1 s between calls (under 30 a minute) for live calls and the copy alike; the copy is about 16 minutes. The TVmaze and AniList copies retry a page refused with 429/503 after its Retry-After (plus 2 s, at most 5 minutes, up to 5 times) instead of failing. Keyless local copies (TVmaze, AniList, Retro games) whose first indexing failed start again at the next start-up; the big catalogs still wait for an admin.

## 2026-12-16 — Identification of indexed releases and library items
Context: the user asked for the indexing to work out, for every item of the sources and of the library, its kind and details and to link it with the providers' databases. Releases were only parsed (title, year, season…); library items found on disk without a provider answer stayed without ids forever.
Decision: new package `internal/catalog/identify` (background loop, every minute, woken by new items and by scans). Releases are grouped by **subject** (`store.Subject`: kind|normalised title|year|artist or author|platform, column `items.subject`, index migration 0004; `-` = nothing to identify; rows from before the migration are backfilled by the loop), so one lookup serves every release and episode of a title. Results go to `idents` (status matched/none, key `<provider>:<id>`, ids, title, year, poster, via local/live, live asked) and `ident_ids` (provider, id → subject). Lookups ask each provider of the kind **in turn** (not `metadata.Chain`, which stops at the first provider with any results) and accept a result only through `media.Identify` (title among the original/local/alternative ones, year within one, same artist/author), the rule the scanner already used, now shared. Local catalogs (meta-*.db, no API calls) for every title; live providers (TMDB, MusicBrainz, Open Library, connected live providers) only for titles the catalogs do not know, `index.identify.live_per_minute` (20) a minute; a live failure is not a "none" (tried again next minute) unless another provider answered. "None" is retried after `index.identify.retry_days` (7). A movie nobody knows as a movie is looked up as a series (uncategorised names are guessed as movies); the identified kind is shown, the item's parsed kind is not rewritten (a re-parse would undo it).
Uses: `engine.candidates` adds `Index.ByIdents` (releases identified with one of the item's — or its series' — provider ids), read as releases of the item's title so `Match` keeps checking season, episode and year; newly identified titles search the monitored library items with those ids (`App.searchIdentified`); `Index.Purge` keeps releases identified as library items and drops orphan identifications; the Available page has an *Identified as* column/filter and a progress line. Library items without ids are identified every half hour (and after scans), once per `retry_days` (`Extra["ident_checked"]`): ids, overview, artwork, extras filled (`metadata.Fill`), episodes completed or added unmonitored; title, folder and monitoring kept; an id already used by another item is left alone (`Extra["ident_duplicate_of"]`).
Fix found on the way: `metadb.Lookup` read any text with a colon as `<provider>:<id>`, so "Alien: Romulus" was never found in a local catalog (scans and searches too); now only when neither side has spaces.
Rejected: identifying each release on its own (hundreds of lookups for one series); asking live providers for everything (rate limits: MusicBrainz 1/s, the shared TMDB key); rewriting `items.kind` with the identified kind; Torznab `imdbid`/`tmdbid` attributes as direct identification (would need per-item ids, the identification is per title — possible later).

## 2026-12-20 — Quiet when idle (NAS)

- Context: arrgo runs on NAS boxes; with a 15 s engine tick, a 1 min identification loop, 15 min
  health checks writing test files into the media folders, per-source timers, session rows
  rewritten on every request and a Docker healthcheck, the disks never spun down.
- Decision: periodic work is aligned to the wall clock (`internal/kit/schedule`): sources every
  two hours by default (was 15 minutes) together with health, catalogs, import lists and seeding
  cleanup; backlog every 12 hours; daily maintenance and backup (skipped when app.db did not
  change). Download tracking only ticks while something is active; identification is woken by new
  items. Writes only when data changed (index upserts, cursors, job progress). No session idle
  timeout, static files outside the session, HTMX polling only in visible tabs, no Docker
  HEALTHCHECK, `temp_store=MEMORY`, periodic library scan off by default, Telegram push updates
  optional (`telegram.live_updates`).
- Rejected: one central scheduler object owning every job (more code; aligned timers give the same
  single wake-up per cycle with a 40-line helper).

## 2026-12-20 — Security review fixes

- Context: review of authz, CSRF, open access, SSRF, injection and secrets.
- Decision: without login, only known host names are served (IPs, local names, `base_url`,
  `allowed_hosts`) against DNS rebinding; `X-Forwarded-For` only from `trusted_proxies`; the setup
  only from local addresses; login attempts counted before the password check, at most two argon2
  checks at once and a dummy hash for unknown users; the Newznab feed is admin only (it serves the
  sources' links with their keys); mail subjects encoded and stripped of line breaks; script
  notifiers only from `/config/scripts`; external links in pages only http(s); request logs
  without query strings and direct download URLs redacted.
- Rejected: proxying Newznab downloads through arrgo to hide the keys (more code for a feature
  used by the admin's own tools); a non-root `USER` in the image (breaks existing volumes; left for
  a release note).

## 2026-12-20 — One folder per concept

- Context: 35 top-level packages; content databases spread over `metadata`, `metanode`,
  `prebuilt` and `identify`; support code mixed with domain packages.
- Decision: top-level folders by concept (DESIGN section 3): `catalog` (content databases),
  `indexer` (provider database), `source`, `download`, `search`, `engine`, `library`, `media`,
  `notify`, `web`, plus `kit` for support code. Package names kept except `metadata` → `catalog`.
- Rejected: renaming `indexer` to `index` and `engine` to `workflow` (churn in every file for no
  gain in clarity).

## 2026-12-20 — Self-describing sources and download modules

- Context: a new source or download client meant editing a switch in `registry.go`, its form in
  `specs.go` and sometimes `app.go` (Telegram needed builders injected from `app`).
- Decision: each module declares a `source.Type` / `download.Type` (name, label, fields,
  constructor taking shared `Deps`) next to its code; `internal/registry/plugins.go` lists them.
  The Telegram package is split into the shared connection (`internal/telegram`), the source
  (`source/telegram`) and the download module (`download/telegram`). The *Media kind* field is
  added to every source from `core.Kinds` (it lacked `game`).
- Rejected: `init()` self-registration (hidden side effects, order-dependent tests).

## 2026-12-20 — Site connectors, digital libraries and YouTube

- Context: the owner wants web sites with custom connectors whose domain changes quickly,
  public/private libraries searched on demand, and YouTube channels and searches.
- Decision:
  - `source/site`: a declarative connector (address + paths + CSS selectors) so a new site needs
    no code and a moved site is one field. New dependency `github.com/andybalholm/cascadia`
    (CSS selectors over `golang.org/x/net/html`, already a dependency): writing a selector engine
    is real work.
  - `source/library`: connectors written for each library's API, searched on demand only (Poll
    returns nothing). Built in: Project Gutenberg (Gutendex) and Internet Archive (free downloads
    only). Further libraries, including private ones, are added as connectors there or as site
    connectors.
  - `source/youtube` and `download/youtube` with `yt-dlp` (in the images; `/config/tools/yt-dlp`
    overrides it because YouTube breaks old versions). References `ytdl+<url>`.
  - Book release years in brackets may be any year from 1000 (classics).
- Rejected: a headless browser for sites (trawl already solves challenges); scrapers for shadow
  libraries shipped in the code (the site connector covers sites the user chooses).
- Pending: downloading a whole channel without matching library items (videos that are not
  movies or episodes need a library kind of their own).

## 2026-12-20 — Unified search

- Context: the header search listed library items (matched by title only) and provider results
  with an "Add" link to a second page; it never looked at the sources' index.
- Decision: `internal/search` tells the state of a title found in the content databases: in the
  library (by provider ids), downloading, wanted, available in the sources (releases by provider
  ids and by title, filtered by the kind's matching; count, best quality, sources) or in no source.
  One list of results with one action each: Open, Download / Want it (`POST /search/add`: added
  monitored with the first root folder and searched at once), Request for users.
- Rejected: loading the state of each dropdown row lazily (the index queries are cheap; one
  request keeps the dropdown simple).

## 2026-12-20 — Unused metadata providers removed

- Context: ten providers (AniDB, Discogs, Fanart.tv, Google Books, Hardcover, Last.fm,
  MyAnimeList, OMDb, TheAudioDB, Trakt; ~3.7k lines with tests) were compiled, tested and
  maintained but wired to nothing ("parked" in 2026-12-14).
- Decision: removed; they remain in the git history (before commit "catalog: remove unused
  providers") and come back as one folder plus one line in `app/livedefs.go`.
- Rejected: keeping them parked (cost without use; the owner asked for simpler code).

## 2026-12-20 — Debug mode and logo

- Debug mode: a setting (`debug_limit`, from the setup's catalogs step and Settings → General)
  that makes every local catalog sync stop after 20 records (`metanode.WithLimit`, enforced in
  the batcher all syncs write through and read again every second, so turning it on also stops
  the syncs already running, such as the live providers' copies that start before the setup; a
  stopped sync sweeps what it did not write, so an indexed catalog is cut to 20 too; no prebuilt
  download) and every source read and Load all
  keep 20 items (the Telegram history is not followed). IMDb still reads its dataset files to the
  end (it writes only 20 titles). Rejected: a per-catalog limit field (the owner wants one switch).
- Logo: a lowercase "a" on the accent tile with speed lines (the long "arrrr…" that goes), drawn
  inline in the header and login card so it follows the light and dark themes, and as
  `static/logo.svg` for the favicon. Nothing about pirates.

## 2026-12-20 — Catalog indexing progress on the home page

- Decision: syncs report progress through the context (`metanode.WithProgress`: stage of stages,
  done of total). Dump bytes are counted by the resumable body every MiB (any file of 1 MiB or
  more), TMDB counts ids, Retro games platforms, TVmaze and AniList report only the titles read
  (no total). The app keeps the last value per catalog; the home page renders it with a bar,
  percent done and left, and a time estimate from the pace so far, refreshed every 5 s by htmx
  only while something indexes and the tab is visible.
- Rejected: estimating TVmaze's page count from the highest show id (fragile).

## 2026-12-20 — Available downloads for every user

- Decision (owner): **Download** and **Whole series** on the Available page are offered to every
  logged-in role, viewers included, without the request approval users go through elsewhere.
- Consequence: `viewer` is no longer strictly read-only, and users can add titles to the library
  from there directly.

## 2026-12-20 — bash in the image, current yt-dlp in development

- The production image installs `bash` (about 2 MB) so `docker exec -it arrgo bash` works.
- The development image takes yt-dlp from its GitHub releases (pinned version and SHA-256, the
  Python build that runs on every architecture) instead of Debian's 2023 package, which YouTube no
  longer accepts. Rejected: `pip install yt-dlp` (unpinned, needs pip).

## 2026-12-20 — Port 7879

- Context: 7878 is Radarr's port; on a NAS that still runs Radarr (arrgo replaces it gradually)
  the two collide.
- Decision: arrgo listens on 7879 by default (`listen: ":7879"`), and the images, compose files and
  docs use it inside and outside the container.

## 2026-12-20 — Nothing indexes by itself

- Context: on a fresh start on a NAS, arrgo scanned the default library folders (probing every
  video) and downloaded and indexed the TVmaze, AniList and Retro games copies before the setup,
  loading the NAS.
- Decision: no library scan at start-up (only the setup's folders step, Scan now, imports, watch
  or a periodic scan when configured); no catalog or local copy indexes unless an admin turned it
  on (the `Default` catalog flag is gone; live providers stay connected for live searches).
- Rejected: a config switch for the start-up scan (the owner wants it never).

## 2026-12-20 — Port 7890, trawl only

- Port: arrgo listens on 7890 by default (replaces 7879), inside and outside the container.
- Solver: trawl is the only solver arrgo supports for Cloudflare challenges and captchas for now;
  the docs no longer offer FlareSolverr or Byparr (they speak the same protocol but are not
  tested).

## 2026-12-22 — Security and quality review

Findings and what is still open: `docs/dev/REVIEW.md`, section "Review 2026-12-22".

- **Large bodies.** `fetch.Client.Do` buffers at most 64 MiB and fails with `ErrTooLarge` above it
  (it cut the body silently, so direct downloads over 64 MiB were saved truncated and marked
  done). Large files use `fetch.Client.Stream`: the stored Cloudflare session, the solver once on
  a challenge, no overall timeout, cut after two minutes without bytes. The direct module also
  compares the bytes received with Content-Length and resumes on a mismatch.
- **Secrets in errors.** `*url.Error` carries the full request URL (API keys in query strings,
  Telegram bot tokens in the path) into job errors, health messages shown to every role, logs and
  notifications. `fetch.RedactErr` rewrites it; `fetch.Client` and every plain HTTP call apply it.
- **Torrent references.** Only `xt` parameters of a magnet give its hash, and qBittorrent's
  Status/Remove accept only a 40-hex info-hash (`hashes=all` deletes every torrent).
- **Sessions follow the password.** A session holds a tag of its user's password hash, checked on
  every request: a password change or reset ends the other sessions, and a session never passes
  to a new user who reuses a deleted user's id (users ids are rowids). Existing sessions end once
  after the upgrade. Rejected: an AUTOINCREMENT migration (rebuilds the users table and its
  foreign keys, and still leaves password changes open).
- **Open access.** The API without a token refuses unsafe methods sent cross-site
  (Sec-Fetch-Site, else a foreign Origin); scripts send neither and keep working. The setup also
  checks the host name (DNS rebinding).
- **Limits.** Request bodies at most 4 MiB (an uploaded index pack: the pack limit), server
  read timeout 15 minutes and idle timeout 2 minutes (no write timeout: `/events` streams).
  Password changes share the argon2 slots and the login limiter.
- **Robustness.** Background loops run under `schedule.Go` (a panic is logged with its stack and
  the loop starts again a minute later); a panic while reading a source becomes that source's
  error; `DB.Tx` always rolls back, so a panic cannot hold the single writer; Retry-After is
  clamped to a day (huge values overflowed to a negative wait).
- **Files.** Databases, their WAL files and backups are 0600; direct downloads keep `.url` 0600;
  imports take regular files only (a symbolic link in a download could point at the database);
  file names from servers and Telegram go through `download.SafeFileName`.
- **Build.** htmx is checked against its SHA-256 (the official SRI matched the pinned file);
  `circl` 1.6.3 and `x/net` 0.64.0 for published advisories; the dev workflow passes the branch
  name through `env`. `x/crypto/openpgp` (pulled in by xtractr for RPM) has no fix; it is only
  initialised, never used.


## 2026-12-22 — Download sources and several Telegram accounts

- **Sections.** Settings → Providers is now **Metadata providers**; Sources and Telegram are one
  section, **Download sources**. Its page has a tile per kind of source (logos in
  `static/sources/`, drawn for arrgo like the provider marks) and every source in a compact table;
  each kind has a page (`/settings/sources/<type>`) with what it is, what it still needs, its
  sources and its add button. Kinds are presented by `views.SourceKinds` (label, words, add button,
  nouns); the source types keep only their settings. `/settings/telegram` redirects (301) to
  `/settings/sources/telegram`. Saving, deleting and reading a source come back to the page they were
  made from (`back`, only under `/settings/sources`), else to the page of its kind.
- **Several Telegram accounts.** Table `telegram_accounts` (app/0012; AUTOINCREMENT so an id is never
  given again: channels and cached access hashes are keyed by it). Each account has a session file
  (`account-<id>.session`) and an optional application (empty: config.yaml's). `telegram.Accounts`
  builds one client per account on first use and merges their push updates; `telegram.Picker`
  (implemented by `Accounts` and by a single `Peers`, which keeps the tests of the source, the
  downloader and the packs as they were) chooses the account: a channel source by its `account`
  setting, a `tg://` download and an index pack by the first account that has seen the channel (the
  references do not change, so indexed items stay valid), else the default (first) account.
- **Upgrade.** The migration turns the web-entered application of the single account into account 1
  with `main.session`; with config.yaml credentials, start-up adopts `main.session` as account 1.
  Account 1 keeps the unprefixed `tg_peer:` keys; other accounts prefix them with `tg<id>:`.
  Channels without an account are given the default one at start-up.
- **Rules.** A channel cannot be added until an account exists, and must name an existing account.
  An account that reads channels cannot be deleted. Logging out keeps the account (log in again);
  deleting logs it out and removes its session file. A source whose account is gone fails with
  `ErrNoAccount` instead of reading with another account.
- Rejected: putting the account in `tg://` references (every indexed item and pack would change, and
  two accounts in the same channel can both download it).

## 2026-12-22 — Every indexer of Jackett at once

Decision: the Torznab and RSS pages add every indexer configured in Jackett as a source of its own
(`torznab.JackettIndexers`). The list comes from the Torznab `t=indexers&configured=true` query of the
`all` aggregate, which takes the API key; Jackett's `/api/v2.0/indexers` JSON needs the dashboard
password, which arrgo does not have. Torznab sources get `<base>/api/v2.0/indexers/<id>/results/torznab/`
and the API key; RSS sources get Jackett's own RSS link (`t=search`, the categories, the key in the
query, as Jackett hands it out). An indexer is skipped when a source of the chosen kind already
points at it, so the import can be repeated; a name taken by another source becomes "<name> (Jackett)"
or "(RSS)". The address and key of an existing Jackett source are offered again.
Rejected: one source per indexer chosen from a list (the user asked for all at once; unwanted ones
are deleted or disabled afterwards), and Prowlarr in the same form (another API; not asked for yet).

## 2026-12-23 — Available grouped by series, library in green

- **Groups in SQL.** `Index.BrowseGroups` pages over groups, not releases, so a page holds 100
  lines whatever the size of a series. The group key: an identified series by its provider key
  (`k:tmdb:…`, so translated titles and titles with and without the year are one series); a series
  not identified by its subject (`s:…`); anything else by its id (`i:…`, a line of its own). A
  group with a single release is shown as that release. The releases of a group are loaded the first
  time it is opened (`GET /available/group?key=…` with the page's filters, htmx `click once`); the
  button shows and hides them afterwards (`arrgo.js`, `.gtoggle` with `aria-controls`). At most 100
  releases of a group are listed, newest season and episode first; the filters narrow them.
- **Library.** The library titles are turned into keys `<kind>|<provider>:<id>` (every provider id
  of every top-level entity) and matched against the ids of each identification in `ident_ids`, as
  one JSON argument (`json_each`), so the Library filter is part of the same query. The marks come
  from the same keys plus one query for the files (`App.WithFiles`): an episode is "in library" only
  when every episode it covers (`tv.Covers`) has a file.
- Rejected: grouping only the releases of one page (a series spread over pages would show up
  several times, and pages would hold a variable number of lines).

## 2026-12-23 — Turning the debug mode off indexes the cut catalogs again

- A sync cut by the debug mode counts as finished (`last_sync` is set), so a later update only
  brought the provider's changes since then (TMDB) and the catalog stayed at about 20 titles. The cut
  now also sets the catalog state `limited`. When the debug mode is turned off in Settings → General,
  and at every start-up with it off, `App.ReindexLimitedCatalogs` clears `last_sync` and `limited` of
  each enabled cut catalog and starts its first indexing again, with the prebuilt catalog when the
  first indexing chose it. Until then the tile reads "Connected · 20 titles (debug mode)" and the
  panel explains it.
- The sources keep the releases read in debug mode; their next reads add the new ones, and
  *Load all* reads the older ones.
- Rejected: leaving `last_sync` empty after a cut (the catalog would count as not indexed, and the
  live providers and the library scan would wait for it).

## 2026-12-23 — Background work pauses while the machine is busy

- **Pressure, not CPU percent.** `kit/load.Guard` reads Linux pressure stall information
  (`/proc/pressure/{cpu,io,memory}`, "some avg10") and `MemAvailable`. Pressure says whether tasks
  are *waiting*, which is what makes a NAS unresponsive (a disk-bound SQLite import shows little CPU
  but high I/O pressure). Without `/proc/pressure` (old kernels) the load average stands in for CPU and
  disk. Readings are machine-wide, also in Docker: the machine is what is protected, and other
  programs loading it pause arrgo too.
- **Where it waits.** Between batches, never in the middle of a write: each batch of 1000 catalog
  records (`metanode` batcher, through the context: `load.With`), each file of a library scan and of
  the ffprobe pass, each identification pass, each page of a whole-source load and each re-parse
  batch. Downloads, imports and web requests never wait.
- **Hysteresis**: paused work goes on under 70% of the limits, so it does not start and stop at
  every reading around a threshold. Readings at most once a second.
- **One catalog at a time** (`catalogRunner.turn`): starting several at once (setup, autostart,
  debug mode off) multiplied the load. Waiting catalogs count as running (the library scan still
  waits for their first indexing).
- **Helpers** (ffprobe, yt-dlp and the ffmpeg it runs) get nice 10 and the idle I/O class right after
  they start (`setpriority`, `ioprio_set`; Linux only, errors ignored).
- **Name parsing** uses every CPU but one (`limits.workers`).
- Rejected: `GOMAXPROCS`/`GOMEMLIMIT` caps (they also slow the web and imports, and the Go heap is
  not where the load comes from); niceing the whole process (the web would lag behind other
  programs); a fixed sleep between batches (slow on an idle machine, not enough on a busy one).

## 2026-12-23 — Library scans on the home page

- The home page's *Indexing* section had been left without data when the home page was redone
  (922a21f: the dashboard handler stopped calling `indexingNow`), so it never showed. It is fed
  again, and a test (`TestHomeShowsIndexing`) keeps it.
- It also lists the library: `Scanner.Active` gives each root folder being scanned (new or changed
  files done of the total, after the walk) and each ffprobe pass (files probed of those without a
  probe). Identification passes are not listed: they are short and run all the time, so the section
  would flicker.
- When the work is paused (`load.Guard.Paused`, only while something is listed), a note says why.

## 2026-12-23 — Jackett only as one source per indexer; enable/disable in the tables

Decision: a Torznab source can no longer read Jackett's `all` address (form save and enabling are
refused, `jackettAllRefused`): the owner needs to disable or delete indexers one by one, which the
aggregate cannot do. The Jackett import (Torznab mode) disables any enabled `all` source instead of
only warning; it is not deleted, so its index stays until the owner deletes it. The tables of each
kind get a **Disable/Enable** button (`POST /settings/sources/:id/toggle`), next to **Delete**.
Prowlarr indexers are still added one by one (no import yet).

## 2026-12-23 — Movie release dates by country

Context: the owner wants the calendar to show the release dates of the country chosen in the
setup, with the option to tick more countries and a flag next to each date when there are several.
Of the free providers only TMDB has dates per country and per kind (theatrical, digital, physical);
series providers only have the original air date.

Decision:
- The setup has no country step: the country is the region of the library language (`es-ES` → ES,
  none → US, `views.LanguageCountry`). `calendar.countries` (comma separated) holds the countries
  ticked in Settings → General; empty means "the country of the library language", so changing the
  language moves it, and ticking only that country stores the default again.
- TMDB movie details append `release_dates`; per country arrgo keeps the first theatrical (type 3,
  else limited 2), digital (4) and physical (5) date as JSON in `Extra["release_dates"]`
  (`core.ReleaseDates`). Premieres (1) and TV (6) are left out: they are not when a viewer can see it.
- Movies added from a local catalog do not go through TMDB's details, so the daily maintenance
  fetches `/movie/{id}/release_dates` for movies without dates or released within the last year or
  later; older ones are skipped (quiet NAS), answers are cached for a week, 200 ms between calls.
- Flags are emoji regional indicators (no images), with the country name as title and label; they
  are shown only with more than one country. iCal titles get the flag too.
- A movie with no date in any ticked country falls back to TMDB's general `release_date`.

## 2026-12-23 — Update dates button on the calendar

Decision: wherever the calendar is shown (Calendar page, home page) users and the administrator get
**Update dates** (`POST /calendar/refresh`), which runs in the background what the daily
maintenance does for the calendar: `refreshReleaseDates` and `Engine.RefreshAll` (episodes).
One run at a time (`App.calendarRefreshing`); a second click while it runs only says so. Viewers do
not see it: it calls the providers. It goes back only to `/` or `/calendar…`.

## 2026-12-23 — The calendar update asks for the period shown (replaces the previous entry)

Context: the owner wants the button to ask the APIs for the data of the month the calendar shows,
so those dates are right, and the home page to show the update while it runs.

Decision: the button sends the period shown (`from`, `to`, `label`; at most 62 days) and
`App.RefreshCalendar` asks again, skipping the HTTP cache (`core.Fresh(ctx)`, honoured by
`store.Cache.Get`; answers are still stored): movies with a TMDB id and a date in the period, or
without dates yet; series with an episode airing in the period, or not Ended/Canceled. Progress
(`App.CalendarProgress`: label, done, total) feeds a "calendar" line in the home page's indexing
section, which polls every 5 s while something runs and hides itself when nothing does. The daily
maintenance keeps its own cached, library-wide pass.

## 2026-12-23 — Calendar releases that are not in the library

Context: the owner updated December and January on a test library with one ended series and saw
nothing: the calendar only listed the library. They want the update to fetch the month's releases
from the APIs and keep them, movies and series chosen in the settings, with a configurable
popularity, dimmed with an add button and a library filter.

Decision:
- Table `calendar_releases` (migration 0013): kind, TMDB id, title, day, what (theatrical, digital,
  physical, airs), country (movies), season/episode, poster, popularity. Refreshing a period
  replaces its rows of the kinds asked.
- Movies: `/discover/movie` per chosen country (`region`, `with_release_type=2|3|4|5`, release date
  range, library language, most popular first) until the popularity falls under the minimum, at
  most 5 pages; then `/movie/{id}/release_dates` gives each country's day per kind.
- Series: `/discover/tv` with `air_date` in the period, then the latest season(s) started by then for
  the episodes airing in it (a season that fails does not hide the others).
- Settings `calendar.releases.movies`, `.tv` (on by default) and `.min_popularity` (10). The
  popularity is applied when fetching and when showing, so raising it hides older rows too.
- Shown unless `?show=library`: dimmed (`.notlib`), status "Not in library", linked to the search;
  the administrator gets **+ Add** (`/search/add`, the same as the search page). A release whose
  TMDB id is in the library is not shown twice. The iCal feed follows the same `show` parameter.
- The daily maintenance fetches this month's grid and the next month from the cache when it can,
  and purges releases older than a year. The Update button now says when no TMDB key is in use.

## 2026-12-23 — Calendar releases: only the chosen countries, saved as they come

Context: on the dev stack the update stored 1131 releases, 953 of them episodes of series from any
country (`/discover/tv` had no country), and the calendar stayed empty for the 11 minutes the update
took because the rows were written at the end.

Decision: series are discovered per chosen country (`with_origin_country`) and their rows carry
that country; the calendar shows only releases of the chosen countries, for movies and series, with
the flag when several are chosen. `KeepCalendarCountries` deletes the rows of other countries at the
start of every fetch and when the countries are saved. Each title's rows are saved as soon as it is
asked (`SaveCalendarReleases`); when the fetch ends without error, the period's rows not asked again
since it started are removed (`DeleteStaleCalendarReleases`), replacing the delete-then-insert.

## 2026-12-24 — Waiting catalogs as a *Next* line on the home page

Catalogs waiting for their turn (`catalogWaiting`) no longer get a bar of their own in the home
page's indexing section: a bar that does not move says nothing. `views.Catalog.Waiting` marks them
in `CatalogInfo`, and `indexingNow` moves them to `Indexing.Next` (labels, sorted by start time,
which is the order the turn channel serves them), shown as one *Next: A, B* line under the running
catalog. The section title still counts them as catalogs being indexed.

## 2026-12-24 — Live search grouped by kind, each group loaded on its own

The header dropdown (`/ui/search`) no longer waits for the providers of every kind (up to the
8 s lookup timeout) before showing anything. It answers at once with one `.dd-group` per kind
(the designer's `.dd-group-h` header), and each group loads its rows from
`/ui/search/group?kind=…` with `hx-trigger="load"`, so the kinds whose providers answer first are
shown first. A group is shown for a kind that is enabled or has metadata providers, or, if
neither, has library items matching the query. Five titles per group; a kind's tab asks for ten
(`only=1`). When a new query replaces the dropdown, groups still loading are dropped by htmx
(their element is gone). The full results page (`/search`) is unchanged.

## 2026-12-25 — Faster home page

Context: the home page took long to load.
Decision:
- The *Indexing* section (refreshed every 5 s) and the dashboard used `CatalogInfo`, the whole
  Media providers tab, only to find the running catalogs; that counted the titles of every meta DB
  (`SELECT kind, count(*) … GROUP BY kind`, millions of rows in IMDb and Open Library) on every
  request. They now use `CatalogActivity`, which describes only the catalogs running or waiting.
- Title counts are cached per catalog (`catalogRunner.counts`): an idle catalog's count is reused
  until its `last_sync` changes, a running one's for 30 s; the end of a sync drops it. The Media
  providers tab benefits too.
- The calendar read every episode of every series (one query per series); `App.EpisodesAiring`
  reads only the episodes airing in the period, in one query.
- A running local copy of a live provider (TVmaze, AniList…) is now listed in *Indexing* too.

## 2026-12-25 — qBittorrent 5 login

qBittorrent 5.x answers a good login with `204 No Content` (and a bad one with `401`), where 4.x
answered `200 Ok.` / `200 Fails.`; arrgo only accepted 200, so correct credentials were "refused".
Any 2xx without `Fails.` is now a success; 403 on login says the address is banned after too many
failures (qBittorrent's own protection), not that the password is wrong.

## 2026-12-25 — Every indexer of Prowlarr at once

Context: the owner wants each feed of Jackett or Prowlarr imported as an RSS feed or as it is at the
origin, then edited, enabled and disabled where each kind is managed.
Decision: **Add every indexer of Prowlarr** on the Torznab, Newznab and RSS pages
(`POST /settings/sources/prowlarr`). Prowlarr's `/api/v1/indexer` takes the API key (unlike
Jackett's JSON API) and gives each indexer's id, name, protocol and enabled state. *As in Prowlarr*
adds torrent indexers as Torznab and usenet ones as Newznab at `<base>/<id>/api`, disabled ones
disabled; *RSS feed* adds `<base>/<id>/api?t=search&cat=…&apikey=…`, usenet feeds marked as NZB.
An indexer is skipped when a source of the target type already points at `<base>/<id>/`; taken names
get "(Prowlarr)" / "(RSS)". The address and key of an existing Prowlarr source are offered again
(the key also from an RSS address). The naming and saving is shared with the Jackett import
(`saveImported`). Jackett keeps its own form: its indexers have no enabled state to copy and are all
torrent indexers.
Rejected: detecting Jackett or Prowlarr from one address field (two requests per import and
confusing errors when neither answers).

## 2026-12-25 — Local catalog backups apart from app.db

Context: the owner fears losing the big catalogs (hours to download) when a database fails, and
wants them apart from the rest, exported and imported fast, the indexer going on from the last
update before the backup.
Decision:
- The catalogs already are separate files (`/config/meta/meta-<provider>.db`) and keep their whole
  sync state inside (`last_sync`, `dataset`, `dump`, `changes_day`), so a copy of the file resumes
  where it was. Only their options and enabled state live in app.db; the backup carries the options.
- **Format**: the prebuilt catalogs' (manifest + zstd parts with SHA-256), so restoring reuses
  `prebuilt.Download` (read from disk through `prebuilt.LocalClient`, an `http.FileTransport`) and
  `prebuilt.Restore` (online, readers keep the old content until it commits). The manifest gains
  `last_sync`. `PackWith` compresses at `zstd.SpeedDefault` (fast) with progress; the published
  catalogs keep `SpeedBetterCompression`.
- **Copy**: `VACUUM INTO` on the read pool into `<dir>.partial/`, compressed, the copy removed and
  the folder renamed: a backup cut halfway is never listed (leftovers are pruned). Folder names are
  the UTC time with milliseconds; `backup.catalog_keep` (1) per catalog.
- **Where**: `backup.catalog_dir` (default `/config/backups/catalogs`), meant for another disk;
  backups copied into it from elsewhere are listed, so this also moves catalogs between machines.
- **Runs** go through `startCatalog` (`catalogRun{backup}` / `{restore}`): one catalog job at a time,
  shown on the home page, refused while the catalog runs. A restore enables the catalog, restores its
  options and then syncs at once (incremental), except in debug mode (its cut would sweep the
  restored titles) or for TMDB without the user's own key.
- **Automatic**: off by default (`catalog.backup_auto`, a checkbox on Settings → Backups); when on,
  after a successful sync, if the newest backup is older than a week.
- **Damaged catalog**: a meta DB that fails to open used to stop arrgo from starting. It is now moved
  aside (`.broken-<time>`, with its -wal/-shm), an empty one created, and at start-up
  (`recoverBrokenCatalogs`, before `resumeCatalogs`) its newest backup restored. Without a backup it
  gets a catalog error, so `resumeCatalogs`/`updateCatalogs` do not download it again by themselves.
  Corruption that only shows in queries is not detected at start-up (`PRAGMA quick_check` reads the
  whole file, too slow for multi-GB catalogs at every start).
- Rejected: a plain file copy (needs arrgo stopped or risks a torn copy under WAL); the SQLite backup
  API to a file (same speed, but the copy keeps the free pages); moving the catalogs to another
  volume by default (they already are apart from app.db; the backups are what must survive a disk).

## 2026-12-25 — Catalogs as pure metadata: importing never touches the app (amends the previous entry)

Context: the owner wants to import a provider's database without importing anything of their
configuration: a clean split between "my app" and "metadata databases".
Decision:
- A backup carries no setting (the manifest's `filters` stay empty for backups); importing replaces
  only the meta DB's content and clears the catalog's last error (status about the old content).
  It no longer sets the options nor enables the catalog. An enabled catalog syncs right after
  (incremental from the imported state); one that is off stays off: its titles are used by the
  lookups as with any meta DB, and it updates from there once turned on.
- Plain database files: a `*.db` dropped in `<backup.catalog_dir>/<provider>/` is listed and can be
  imported (`prebuilt.Restore` straight from it). It is checked read-only first: meta schema,
  `entities` table, a known migration, `last_sync` set, and the provider. Each meta DB now stamps its
  provider in `meta_state` (`metadb.StateProvider`) when opened, so a file of another provider is
  refused; files older than the stamp are accepted (the folder names the provider) and stamped on
  import.
- `catalog.dir` (default `/config/meta`) puts the catalogs on a volume of their own; free space
  for prebuilt installs and imports is measured there. Existing installs keep `/config/meta`.
- At start-up a damaged catalog imports the newest backup or file that can be imported.
- Prebuilt catalogs (Media providers, setup) still apply their published options: that is installing
  a published catalog by choice, not importing a database.

## 2026-12-25 — Catalog backups in the owner's GitHub repository, as release assets

Context: the catalogs are only for the owner; they want them in a repository of their own, uploaded
after the updates, and a new installation (setup) importing them, without extra cost or problems.
Git itself does not carry multi-GB binaries well (100 MB per file, ~2 GB per push, history that
grows with each full copy), so the owner chose release assets of a private GitHub repository.
Decision:
- `internal/kit/ghrelease`: a small client of the REST API (repository check, releases, upload to
  the `upload_url` GitHub names, publish, delete release + tag, delete asset) and a download client
  for `prebuilt.Download`: `<base>/<name>` maps to the asset's API address with the token; GitHub's
  redirect to its storage is followed without it (Go drops Authorization across hosts). Fake for
  tests in `ghreleasetest`.
- Credentials: a fine-grained token with Contents: Read and write on that repository only, kept in
  settings like the other credentials (`catalog.github.*`), never shown or logged. Connecting
  refuses a public or empty repository and proves the write permission with a draft release that
  is deleted at once. The token's expiry (`GitHub-Authentication-Token-Expiration`) is stored and
  warned about two weeks ahead.
- One release per catalog backup, tag `arrgo-catalog-<provider>-<backup folder>`, its parts plus
  `manifest.json` (the local backup format; parts now 1 GiB, below the 2 GiB asset limit and small
  enough to resend). Uploaded as a draft, published when complete, then every other release of
  that catalog deleted (keep 1, owner's choice): the published release is always whole.
- When: after a successful update, at most weekly per catalog (`catalog.<prov>.github_pushed`), IMDb
  included (owner's choice); the newest local backup when current, otherwise a new backup in the
  catalog's turn. Uploads run outside the catalogs' turn (they only read the backup and take hours);
  the backup being uploaded is not pruned. A cut upload resumes at start-up
  (`catalog.<prov>.github_pending`) from the assets already in the draft; each asset is tried three
  times.
- Import: `catalogRun.remote` (a tag) downloads and checks the release like a local backup folder
  (shared `restoreFromParts`) and, like any import, changes no setting. New optional setup step 3
  (access, language, GitHub, catalogs, library): connect, tick the catalogs found, import in the
  background; the catalogs step then shows them ticked and indexed, so ticking only turns them on.
- Rejected: plain git with one force-pushed commit per catalog branch (GitHub's repository and push
  limits; the complete Open Library does not fit); Git LFS (paid beyond 1 GB on GitHub); an SSH
  deploy key (releases are an API, the token is what it takes; no git client in the image).

## 2026-12-25 — A failed import from GitHub falls back to indexing (amends the previous entry)

Context: in the setup, a catalog being imported from GitHub (step 3) and ticked in step 4 is not
started there (it is running); if the import then failed, the catalog stayed on and empty, and
nothing would index it (no `last_sync`, no `first` method recorded).
Decision: when a GitHub import fails (not by a shutdown) and the catalog is on, never indexed, and
indexable (its TMDB key when needed), the same run goes on with the first indexing (prebuilt when
published, the dumps otherwise) and records `first` so a restart resumes it. The row says
"Import from GitHub failed: …; indexing from the provider instead". A catalog that is off or
already indexed keeps what it has. Local imports are left as they were: they are chosen by hand
from Settings → Backups, not left behind by the setup.

## 2026-12-26 — Calendar type filter and flags

The calendar gets a third segmented control, **All / Cinemas / Digital / DVD / Blu-ray /
Episodes** (`type=theatrical|digital|physical|tv`), one choice at a time like the other two, kept
in every calendar link and taken by the JSON API and the iCal feed (a feed per kind of release).
Each entry carries its kind (`CalendarEntry.Release`); a movie with only the provider's own
`release_date` counts as cinemas, `digital_release` as digital. An unknown `type` shows everything.

The emoji flags used the class `.flag`, which `arrgo.css` already defines for a 24×16 framed flag
image: the emoji was squeezed into that frame. They now use `.cflag` in `app.css`, with an emoji font
stack. They stay emoji (no flag images to ship); Windows has no emoji flags and shows the two
letters, and the country name is in the tooltip and `aria-label` anyway.

## 2026-12-26 — Naming patterns per kind; the download flow reviewed

Requested: review the flow from **Search** to the file in the library, and let the owner choose how
each kind is named (`{year}/{title}` for movies, `{title}/Season {season}/…` for series,
`{author}/{series}/{title}` for books), seeing the variables and the resulting path in the setup
and in the folder settings.

**Patterns** (`internal/media/naming`): one per kind in the settings table (`naming.<kind>`, empty
= default), literal text and `{variables}` with `/` between folders. Braces rather than the `$name`
of the request: `$` is common in names and `{}` is what Sonarr/Radarr/Plex users know. The last part
names the file for movies, series and books; albums and games keep their files' names (tracks and
installers have no single name), so their pattern names the folder only. The defaults reproduce
the names arrgo always used exactly (the existing tests pass unchanged). Empty values disappear with
the ` - ` before them, then empty brackets and empty folders, so optional variables (series,
collection, episode title of a multi-episode file) need no special syntax. Numbers pad with
`{n:00}`. Validation refuses unknown variables, `..`, patterns that do not tell items apart (an
episode title alone can be empty or repeated, so series need a number, date or code), file-level
variables in folders, and season folders before the series' ones. A file name rendered empty falls
back to the default one.

The item folder is the leading folders that only use the item's variables; it is fixed when the item
is added (`Entity.Path`), so a new pattern affects new items and the names of files imported later,
never existing folders; **Organize** moves an item to the current pattern. A folder may be shared
(`2021/` with every movie of that year): nothing deletes item folders recursively, only empty ones.
For scans, a custom pattern is also read back (`Spec.Match`, `core.PathMatcher`): its folders give
title, year, author..., and items are told apart by title and year, not by folder. The default
patterns keep the kinds' own parsers, which know far more layouts. Movies gain `{collection}` from
TMDB's `belongs_to_collection`.

**Flow changes found in the review:**

- The library language was not used to pick releases: only the profile's languages, as a tie-break
  worth less than one quality step, and empty by default. Now the profile's languages, or the
  library language when it names none, rank above any quality (`multi` next, at half). An upgrade
  must be in a preferred language, or a better English copy would replace the Spanish file.
- The item folder was only created at import. It is now created before the download (searches and
  interactive grabs): a folder that cannot be made stops the grab with the reason on the job,
  without blocklisting the release.
- Direct, YouTube and Telegram downloads were never removed after the import (hardlinked, they kept
  the space; copied, they doubled it). Clients implementing `core.ImportMover` lose the download once
  imported, so the file is moved. Torrents keep seeding; usenet keeps following "Remove after
  seeding".

## 2026-12-26 — New TV default name; season and episode with two digits

Requested: series default to `{title} ({year})/Season {season}/{title} - S{season}E{episode} -
{episode_title}`, with season and episode numbers of two digits at least (season 1 is `01`).

`{season}` and `{episode}` now render with two digits at least (`{season:0}` gives the bare number,
`{episode:000}` pads more), and `{episode}` of a file holding several episodes is `05-E06`, so
`S{season}E{episode}` names multi-episode files as before (`S01E02-E03`). The series folder loses
the `{tvdb-…}` tag and the file its `[quality]`: an upgrade then lands on the same name, which
`place` already handles (the old file goes to the recycle bin first). Daily shows and anime follow
the plain season/episode code in the default; `{episode_code}` keeps the air date and the absolute
number for those who want them. Folders of series already added keep their stored path; only new
series and newly imported files take the new names.

## 2026-12-26 — Library scan review: no lost files, no lost matches

Requested: review the import of existing libraries so everything is indexed and nothing (files
or matches) is lost. Scans never touched files; the risks were in what they recorded, and in what
that triggers (a file gone from disk makes its item wanted, and a monitored wanted item is
searched and downloaded again).

Found and fixed:

- **Unmounted disk.** `filepath.WalkDir` on a missing root, or an empty mount point, listed no
  files and no error: every file became *missing* and every monitored item was searched again. A
  scan now fails when the root folder cannot be read, or is empty while files are recorded in it
  (`CountFilesInRoot`). Deleting a whole library on purpose is the rare case; removing the root
  folder is the way to say it.
- **Unreadable folders and broken links** were skipped silently, so their files went missing too.
  `Walk` now returns them (`Listing.Unreadable`) and their recorded files are left as they were;
  the report counts them.
- **Symbolic links** were not followed, a root folder that is a link included (zero files). They are
  now, with the real paths walked once (loops).
- **Files per kind.** `Walk` used one extension list for every kind: games had no files at all, and
  `.wmv`, `.mov`, `.webm`, `.wav`, `.aac`, `.alac` were never seen. It now asks the kind's handler
  (`MediaFile`), which also leaves samples out. A recorded file still on disk that no longer counts
  is dropped from `library_files`, not reported missing.
- **Matches were redone** for a changed file (tags edited, size or time changed) and for a missing
  file that came back: a file assigned by hand could end unmapped or on another item, and the item
  then became wanted. A file recorded with an item keeps it; a changed one is probed again.
- **Moves across partial scans.** The file watcher scans the changed folder only: a file moved
  between two folders was missing in the first scan and matched again in the second. Files already
  missing are now move candidates too (same size and partial hash).
- **Scan and import at once.** A file imported by a download while a scan ran could be matched
  again by the scan; a new file is now looked up again before it is matched.
- **Upgrades recycled extras.** `recycleReplaced` moved every file of the item to the recycle bin,
  trailers and featurettes found by a scan included (gone after `recycle.days`). For movies and
  episodes, extras by Plex's names (`Trailers/`, `-trailer`…; `media.IsExtra`) now stay. Music
  albums still replace every track, as intended.

Left as they are, noted: a folder without a year matches an item of the same title whatever its
year (`YearClose` with 0); items created by a scan while the provider is unreachable have no ids
until the identifier finds them; the file watcher only watches the root folders known at start-up.

## 2026-12-26 — Minimum seeding per torrent source

Requested: every download source can set a waiting time, e.g. a tracker that requires 7 days of
seeding: arrgo must not remove the torrent from the client before.

- **Per source**, not per client: the rule is the tracker's. `seed_days` (`source.SeedDaysField`)
  on Torznab, RSS and site sources (the ones that bring torrents); none on Newznab, and an RSS feed
  of NZB files ignores it. The Jackett and Prowlarr imports ask for it once for every torrent
  indexer they add.
- **Saved with the release** at grab time (`Release.MinSeedDays`, in the job's release JSON), and
  the larger of that and the source's current value applies: a deleted or edited source cannot make
  arrgo remove a torrent sooner than promised when it was grabbed.
- **qBittorrent seeds that long**: `seedingTimeLimit` = the minimum (or the client's longer limit)
  and `ratioLimit=-1`, since a ratio limit reached first would stop the torrent before the minimum
  and the tracker counts seeding time. qBittorrent then stops it after the minimum and the usual
  cleanup removes it.
- **The cleanup checks the seeding time** reported by the client (`Progress.Seeding`, from
  `seeding_time`, or `completion_on` on old versions) as well as the client's "goals met" state; an
  unknown seeding time never counts as enough.
- **Failed and cancelled jobs** removed their download at once. When the torrent had finished
  downloading and has not seeded its minimum it is now kept in the client (`seed_holds`, migration
  0014) and removed by the cleanup once it has, whatever "Remove after seeding" says (a failed job
  removes its download anyway). Unfinished torrents are removed as before: they were never seeded.

## 2026-12-26 — TMDB catalog indexing in parallel, 10% below the limit

Requested: index the TMDB catalog faster, in parallel, 10% below the theoretical limit.

TMDB has no dump of its details, only daily id exports, so the catalog makes one API call per
title; they were made one after the other, bound by the latency of each answer. TMDB documents its
limit as "somewhere in the 40 requests per second range" per IP with up to 20 simultaneous
connections (developer.themoviedb.org/docs/rate-limiting; an admin has also said 50 in the forum:
the lower figure is taken). `TMDBSource.fetch` now runs `TMDBWorkers` (16, under the 20
connections) requests at a time through one `rate.Limiter` at `TMDBRate` (36 a second = 40 −
10%, burst 1), on a transport that keeps that many connections open (the default keeps 2 per host
and would open a TLS connection per request). A 429 sets a shared pause for its Retry-After, so
every worker waits, not only the one that got it; up to 5 tries per title. Results go through one
goroutine to the batcher (the meta DB writer is not shared), in arrival order; an interrupted seed
still resumes (titles stored are skipped before asking), and on an error what arrived is flushed
first. `Rate` and `Workers` on the source override the constants (tests). With every title (more
than a million) the limit itself means about 10 hours; the minimum popularity is the lever for a
short first indexing.

## 2026-12-26 — Every provider 10% below its limit, in parallel where it helps

Requested: the same as TMDB (parallel, 10% below the limit) for the other catalogs where possible.

The other clients already spaced their calls (`JSONGetter.Interval`: starts spaced, requests
running unlocked), so the rate was set there; a parallel loop only helps when an answer takes
longer than the spacing, which is the case for big listing pages and Open Library.

- `catalog.Below(perSecond)` is the spacing 10% below a limit. TVmaze: 20 calls every 10 s →
  1.8/s (it was 550 ms, about the same). AniList: 90 a minute, 30 while degraded; it starts at
  the old 2.1 s and then follows the `X-RateLimit-Limit` header of each answer
  (`JSONGetter.PerMinute`), so it runs at 81 a minute when AniList allows 90 and drops by
  itself when it degrades. Open Library: 1/s for clients without a contact e-mail, 3/s with one;
  arrgo's User-Agent has none (same for every installation; an owner's address is not sent to
  third parties unasked), so 0.9/s — it was 200 ms, 5 a second, above the limit. MusicBrainz:
  1/s → 0.9/s. Providers without a published limit keep their spacing.
- A 429/503 sets a pause on the getter: every call waits for it, not only the one that got it.
- TVmaze and AniList listings: `pagesParallel`, 3 pages at a time, at most 6 asked ahead of the
  last page handled (a page stuck in a rate-limit wait does not let the others run on), handed to
  the batcher in order, ending at the page that says it is the last; pages asked after it are
  dropped, so a listing gives exactly what the plain loop gave.
- Open Library daily changes (up to 2000 works) and libretro DATs (about 40 platforms, GitHub
  raw files, no published limit: 4 at a time) go through `eachParallel`, results handled in the
  caller so the meta DB keeps one writer.
- Not changed: IMDb, MusicBrainz and Open Library catalogs come from dumps (one download each,
  already resumable), and Wikidata asks a couple of SPARQL queries.

## 2026-12-26 — Deployment bundle with every published image

Context: the published image already holds the compiled arrgo, but deploying it meant writing a
compose by hand: `deploy/docker-compose.prod.yml` needed eight variables with no template and
depended on a `qbittorrent` service it does not define, so it did not start as it was. The owner
wants a deployment to be only starting the service; compiling stays in the development
environment.

Decision: `deploy/bundle.sh <image> <version> <out>` packs `arrgo-deploy-<version>.tar.gz` with one
folder `arrgo/`: `docker-compose.yml` (the production compose with the default image replaced by
the published one), `.env` (`deploy/env.example`, same image), empty `config/arrgo/` and
`data/{downloads,media}/…` owned by 1000:1000 in the archive, and a README. `release-image.yml`
attaches it to the release (`contents: write`); `dev-image.yml` keeps it as a 30-day artifact
pinned to `dev-<sha7>` (a moving `dev` release would trigger `release-image.yml`). The production
compose gets a default for every variable (`./config`, `./data`, 1000:1000, 7890, UTC) and keeps
the owner's variable names, so an existing `.env` still applies; the `qbittorrent` dependency is
gone (a qBittorrent is added to the project or the network and entered in the setup). The
bundle carries no `config.yaml`: the setup and defaults cover it, and the example's fake media
servers would be seeded. `make check` builds a test bundle so a compose edit that breaks the
image substitution fails before a release.

## 2026-12-27 — Telegram flow: nothing lost, nothing blocklisted for the machine's faults

Context: a review of the whole flow (Telegram index → match → grab → download → import) before a
fresh install found that split releases broke when a poll landed between their parts, nameless
videos and videos cut in byte pieces were never importable, a resume after a restart could leave
holes (gotd writes blocks out of order and arrgo resumed from the size of the `.part`), and any
download or import error blocklisted the release by title and deleted the download, although on
Telegram the channel copy is often the only one.

Decision:
- The source leaves a split release for the next poll while it may still be getting parts (its
  newest part under `SplitWait`, 10 minutes, or the page limit ended on it); the cursor stops
  before it, so it is read whole later. No merging of items across polls.
- A nameless document is saved as `message-<id>` plus the extension of its MIME type (an explicit
  table, as the container may have no system MIME table; any `video/*` falls back to `.mp4`).
- `.mkv.001`-style pieces are joined in order (all from 001, none missing) into
  `/data/.tmp/join/<job>` by the unpack step.
- The gotd download writes through a writer that tracks the contiguous complete start and saves it
  (after an fsync) every 32 MB and at the end in `<file>.part.ok`; a resume starts there rounded
  down to 512 KB; a `.part` without a mark starts over. Four threads are kept.
- The Telegram downloader retries every error except "message gone" or "no file" with a pause of
  30 s, 1, 2, 5 and then 15 minutes forever, reporting `core.Progress.Waiting` with the reason; the
  engine shows it in the job's error and does not count it as a stall. Two downloads at a time.
- The import step classifies errors: a machine error (ENOSPC, EACCES, EROFS, EIO, ENAMETOOLONG,
  stale NFS…, or the root folder missing or empty while files are recorded) puts the job back to
  *downloaded* with `wait_until` 30 minutes later and "import failed, trying again at …", announced
  once; the download is kept and nothing is blocklisted. Release errors (no media, broken archive,
  suspicious files) still blocklist.
- Upgrades stage the new file as `<dst>.arrgo-new`, then recycle what it replaces, then rename;
  the files of other names replaced by the upgrade are recycled after all new files are placed.
- Folder and file names are capped at 110 bytes, shortening the longest value of the segment first.
- Blocklisting stays by source+GUID or title: the remaining Telegram failures (message gone, bad
  content) are the release's fault.

## 2026-12-27 — Security review fixes

Context: a code-level security review found nothing critical; the core (argon2id, sessions,
CSRF, parameterised SQL, argv-only commands, templ escaping, zip-slip checks, signed packs) is
sound. It found one high item and several hardening ones.

Decision:
- **Setup behind a proxy.** The setup opens directly only for a local client with no proxy
  headers (`X-Forwarded-For`, `X-Real-Ip`, `Forwarded`, `X-Forwarded-Host`, `CF-Connecting-IP`,
  `True-Client-IP`) unless `trusted_proxies` is set (then the extracted address is real). Anyone
  else enters a 12-character setup code (no look-alike letters) logged at start while the setup is
  not done; a right code marks the session; wrong codes count in the login limiter. Chosen over a
  code for everyone so a novice on the LAN never needs the logs.
- **Open access** answers only the same "directly local" clients (UI and token-less API).
- **Logins** are also limited per username (20 in 15 minutes) besides per address; the limiter
  map is swept when it passes 1024 addresses.
- **Pack uploads**: the 512 MiB body limit applies only when the request already carries an
  admin session (read from the cookie before the session middleware) or comes from an allowed
  open-access client; everyone else gets the 4 MiB limit before the form is parsed.
- **CSP** `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'
  https: http: data:; …; frame-ancestors 'self'`, Referrer-Policy same-origin, HSTS when
  `secure_cookie`. Inline scripts and handlers moved to `theme.js`/`arrgo.js` (`data-shows`,
  `data-hides`, `data-remove-closest`, `data-noimg`); htmx trigger filters (which use eval) became
  `data-poll-visible`, and htmx runs with `allowEval: false`. Inline styles stay (the designer's
  markup uses them). A test fails on any inline script, handler or eval filter in the templates.
- **Links from sources** (`fetch.LinkOK`): a remote source's download or detail links to local
  addresses are dropped unless on the source's own host; a source on the local network is
  trusted (the user's Jackett/Prowlarr). Only http(s) and magnets. DNS names resolving to local
  addresses are not caught (no resolver at index time). Direct downloads stop at 200 GB.
- **Prebuilt catalogs** never read more than the manifest announces (part and database).
- **SSE**: health events go to admins only; each ping rechecks the session, so a disabled or
  logged-out user's stream ends.
- **Password change** can revoke the user's API tokens (opt-in checkbox: integrations would break
  silently otherwise).
- **Docker image** runs as `1000:1000` with `/config` and `/data` owned by it, `HOME=/config`.
- iCalendar text escapes `\r`; workflow actions pinned to commit SHAs (tag in a comment).

## 2026-12-27 — Usability for people new to the *arr apps

Context: a review from the point of view of users with little technical knowledge: the setup ends
without a way to download, the home page does not say what to do, jargon on the main paths,
deletes without confirmation, empty pages without guidance, a crowded menu that hides Settings on
phones, every expert option visible.

Decision (this iteration):
- Home **Getting started** for admins while a required step is missing (folders, an enabled
  source, an enabled client unless a Telegram/YouTube/digital-library source, a first title;
  media server optional), computed on each dashboard refresh; health items link to the page that
  fixes them (`HealthFix`, by check name prefix).
- Wording: Monitored → "Keep looking for it"/"Looked for"; Interactive search → "Choose a copy
  myself"; Poll now → "Check now"; Load all → "Read full history"; blocklist → "don't try this copy
  again"; source tiles "Torrent sites (through Prowlarr or Jackett)", "Usenet"; kinds by their
  label in selects. Internal names (routes, settings, code) unchanged.
- `data-confirm` on every remaining delete/remove form, saying what happens to the files.
- Empty states with the next action; the queue shows one plain sentence (with the waiting or
  import-retry reason) and keeps release name, quality and client under Details.
- `core.Field.Advanced`: forms fold those fields (and source interval, client priority) under
  Advanced; marked: qBittorrent category, save path, ratio, seeding time, path mapping; usenet
  category; media servers' path mapping. Add forms fold root folder, profile, availability, monitor
  and series type under More options (the defaults are the root folder's).
- Menu: kinds without a root folder hidden (shown while on their page); wraps on phones
  (app.css); Settings also in the user menu. Debug mode left the setup (Settings → General only).

Not done yet, proposed as separate work: a setup rebuilt around the goal (sources and qBittorrent
as steps, with detection of the usual hosts), Spanish translation of the interface, quality
presets over the profile editor, qBittorrent bundled and preconfigured in the deployment.

## 2026-12-28 — Setup import from GitHub starts up to date; no-source warning

Context: in the setup, step 3 imports the catalogs kept in GitHub before step 4 turns catalogs
on. The import ends with an update only for an enabled catalog, so an imported catalog waited for
its next scheduled update (step 4 skips catalogs already indexed or running) and the first
library scan ran against data as old as the backup.

Decision:
- Step 3 turns each catalog it imports on (`SaveCatalog(prov, true, nil)`, options untouched)
  before `RestoreCatalogFromGitHub`, so the import run goes on with the update at once. Step 4
  shows it ticked; unticking it turns it off and the update is skipped (`catalogUpdateBlocked`).
- Step 4 starts an update (`StartCatalog`) for a ticked catalog already indexed and not running:
  the import finished but was not updated (TMDB without its own key until this step). Not in
  debug mode, which would cut the update to a few titles and later re-index it from scratch.
- Home page: a highlighted `role="alert"` warning (`.nosrc` in app.css) for everyone while no
  download source is enabled, distinguishing none added from all disabled; admins get a button
  to Settings → Download sources, other users are told to ask the administrator. It sits above
  Getting started, which still lists the source step.
- Setup progress: steps 4 and 5 show `SetupProgress` (the catalogs running or waiting, from
  `CatalogActivity`, with the phase and share the import/update already report), polled every 3 s
  from `/setup/progress` (local only, setup admin of the current step; 204 once the setup is
  done). Empty: a hidden placeholder that stops polling. Uses the designer's `.spin`.

## 2026-12-28 — TMDB catalog: passing failures do not fail the run

Context: one title timing out (`Client.Timeout exceeded while awaiting headers`) failed a whole
TMDB catalog run, and a catalog with an error is no longer updated by the schedule until it is
started by hand.

Decision:
- `core.TemporaryError` / `core.IsTemporary`: the TMDB client wraps transport errors (not when
  the caller's context ended) and 5xx answers in it; 4xx stays permanent, 404 and 429 as before.
- `TMDBSource.fetch` asks a title again on a temporary error up to 4 times, waiting 2 s doubling
  (only that worker waits; a 429 still pauses everyone). Still failing: skipped with a warning and
  a per-kind count in the log; the run succeeds. 50 skipped in a row means TMDB is down: the run
  stops with the error, keeping what arrived. A skipped title is fetched again when it next
  appears in /changes (a skipped first-seed title waits for a new seed): accepted, because
  failing the run would block every scheduled update instead.

## 2026-12-28 — The home page says what each catalog run does

Context: a catalog backup started from Settings → Backups showed on the home page as
"Indexing 1 catalog" with a bar labelled "% indexed", and while waiting for another catalog's
turn only as "Next: MusicBrainz": it did not look like a backup at all.

Decision: `catalogRunner.task` records what each run does (`catalogTask*`: indexing, updating,
importing, backing up; uploads to GitHub report "uploading to GitHub"), set when the run starts
and switched to updating/indexing once an import ends; `views.Catalog.Task` carries it. The
home page and the setup panel show "<label> catalog · <task>", waiting ones as
"<label> (<task>)", and the section title is "Working on …" instead of "Indexing …".

## 2026-12-28 — Backups and indexing run at the same time on different catalogs

Context: every catalog run (indexing, update, import, backup) shared one turn, so a backup
waited for the indexing of any other catalog, and the automatic backup after an update held the
next catalog's indexing.

Decision: two turns (`catalogTurn(ctx, prov, backup)`): indexing runs (index, update, import)
one at a time, as before, to spare the machine; backups one at a time among themselves, so two
big copies do not hit the disk together. `backUpCatalog` takes the backups' turn itself; a sync
run releases the indexing turn before its automatic backup/upload. The same catalog still never
runs twice at once (`catalogs.running`), so it is not backed up while it is written. A backup
waiting shows "Waiting for another backup to finish".

## 2026-12-28 — Skip a catalog's indexing or update

Decision: `App.SkipCatalog(prov)` cancels the run's own context (`catalogs.cancels`, one per
run, child of the app context), so the run stops exactly as at a shutdown (partial data kept,
no error set). Only indexing and updating runs, running or waiting their turn; backups, imports
and uploads are refused (an import cut halfway is not worth offering). `catalog.<prov>.skipped`
(unix time) is set; `resumeCatalogs` does not restart a skipped first indexing, `updateCatalogs`
waits `Every` after the skip; any non-backup start clears it. The postponed library scan runs
after a skip (checked against the app context, not the run's). Admin route
`POST /settings/providers/:prov/skip` (`back=/` returns to the home page); buttons on the home
page (running and waiting catalogs, admins only: `Indexing.SkipCSRF`) and in `CatalogStatus`.

## 2026-12-28 — Upload to GitHub after a manual backup

Context: after **Back up now**, **Upload now** was disabled while the catalog ran and the
Backups page never refreshed, so it stayed disabled until a reload.

Decision: the catalogs' table (`CatalogBackupTable`) polls `/settings/backups` with
`hx-select="#catalog-backup-table"` every 5 s while a catalog runs or uploads (only the table,
so a token typed in the GitHub form above is kept). **Upload now** is enabled during the
catalog's backup: `UploadCatalog` sets `catalogs.uploadAfter[prov]` and the backup run uploads
its backup when it ends; a request left over when the run ends (automatic backup after an
update, or asked as the backup finished) is handled in the run's cleanup through
`UploadCatalog`. During an indexing, update or import it is refused with the reason.

## 2026-12-28 — Progress without a total; Backups page rebuilt

Progress: `CatalogProgress` (providers.templ) is the one bar of a running catalog, used by the
home page, the setup panel, the catalog's panel (`CatalogStatus`, which had no bar and a title
count cached for 30 s) and the Backups cards. Without a total it shows `Catalog.Count()`: titles
read this run, else titles stored, else "Starting…" (never "0 titles read"), plus `Pace()` in the
detail line. "titles indexed" is only added to indexing/updating runs. Live tiles say
"copying… N titles read".

Backups page (from a review of the page: a wide table whose buttons and messages wrapped into
unrelated cells, paths cut mid-word, the GitHub form between the intro and the catalogs, and
buttons offered on catalogs never indexed):
- Sections: Your settings (app.db, Back up now in the header), Local catalogs, GitHub repository
  (bottom; once connected the form folds into a `<details>`, Disconnect in the header).
- One card per catalog with something to back up or import (`CatalogBackups.Shown`); the others
  are named in one line. Card: status badge, progress while running, columns "On this server"
  and "In GitHub", each with its list (current / older than the catalog), its message and its
  button at the bottom. Back up and upload buttons only exist for indexed catalogs; Import stays
  for any catalog with something to import.
- Upload button label from `UploadLabel()`: Upload now / Back up and upload / Upload after this
  backup. Styles: `.bsec`, `.bcard`, `.bcols`, `.blist`, `.bactions` in app.css.
- Checked with headless Chrome screenshots at 1280 px and 400 px.

## 2026-12-28 — Home page: the Calendar page's calendar, and why it was slow

Measured with a library of 4,000 movies, 300 series / 24,000 episodes and 3,000 files (a
throwaway timing test, CPU profile): `/ui/dashboard` took ~310 ms and sent ~420 KB every 60 s;
the calendar was almost all of it: one `HasFile` query per entry (~60 % of the CPU), every movie
decoded whole to read its dates (~19 %), and `EpisodesAiring` reading every episode through the
parent index with `json_extract` (~15 %). Besides, a running catalog was counted inside the
request every 30 s (1.5 M titles: ~160 ms; Open Library's tens of millions: seconds), the first
page after each run counted it again, and Wanted loaded every wanted job to count them.

Decision:
- `store.CalendarMovies` reads only what the calendar shows (json_extract of a few fields);
  the entries' files come from one `WithFiles` query; migration 0015 indexes
  `json_extract(extra_json, '$.air_date')` and `EpisodesAiring` drives from it (`+parent_id`).
- `CountJobs` for Wanted.
- `catalogItems` never makes a page count a catalog (except one never counted, once): the
  count is kept in memory and in meta_state (`items`, `items_sync` = the last_sync it counts),
  refreshed in the background while the catalog runs and at the end of each run.
- The home calendar is `/ui/calendar` (`HomeCalendar` = `CalendarBody`, the Calendar page's
  toolbar and grid, links with hx-get to /ui/calendar and href to /calendar as fallback), in
  a `#home-calendar-box` with `hx-preserve` so the dashboard's 60 s refresh keeps it (and the
  view chosen); it reloads itself every 5 minutes. (hx-preserve on the swapped element itself
  made htmx drop it: hence the box.)
- Result on that library: dashboard ~14 ms / 3.7 KB every 60 s; calendar ~75 ms on load.

## 2026-12-28 — Search in the library language; button feedback; General groups settings

Search:
- `core.Query.Language` (the library language). TMDB's text lookup with a non-English language
  asks `/search` twice at once (default and `language=`, both cached a day): Title stays TMDB's
  default (English) title, which availability (`Finder.Available`) matches against release
  names; the translation goes to `local_title`/`local_language`, unless TMDB answered the
  original title untranslated (`searchResult.translated`). Results found only by their
  translated title are added. The web's `lookupContent` (header search, Add pages, Requests;
  not the API) shows `local_title` as `name_title` when it is in the library language, takes a
  trailing year as `Query.Year`, and sorts by `metadb.EntityMatch` (textnorm.MatchScore over
  title, local, original and alternative titles, ± year), the providers' order breaking ties.
- Local catalogs: FTS with the last word as a prefix (`FTSPrefixQuery`), 60 candidates by
  popularity re-ranked by match (an exact "Up" no longer loses to more popular "Up in the Air"),
  20 returned; `json_remove(data_json, '$.Children')` so a series' episodes are not decoded on
  every keystroke.
- Thumbnails (`thumb`, `SmallImage`): TMDB w92 instead of w342 (a few KB), `decoding="async"`,
  lazy; loaded by the browser from TMDB, arrgo serves nothing.

Buttons: arrgo.js marks `.is-busy` + `aria-busy` on the submit button of a form sent the classic
way (not one cancelled by data-confirm; htmx forms are left to htmx:beforeRequest), on the
button or form submitter of an htmx request (cleared at htmx:afterRequest), and on `a.btn` /
`.seg a` navigations. Not `disabled` (the submitter's name must be sent): pointer-events off and
a second submit refused. Cleared after 20 s (downloads) and on bfcache `pageshow`. CSS in
app.css: pressed (`:active`) and busy states, a spinner `::after` in the text colour.

Settings: `views.Link.Sub`; General holds General, Quality profiles, Import lists, Exclusions,
Parsing, Users (their URLs unchanged). The pills show General as current on any of them and a
`.subnav` tab bar under it; docs say "Settings → General → Users" and so on.

## 2026-12-28 — Titles in the library language everywhere; Available; source language; add folder

- `views.DisplayTitle`: name_title, else local_title when its local_language is the library
  language, else Title; `EntityTitle`/`ChildTitle` use it, so every view shows the library
  language. `views.LibraryLanguage` is kept in memory by the web server (atomic, updated by
  saveLanguage). `CalendarMovies` carries local_title/local_language.
- Available: the Main series column and the group's "N releases · N episodes · newest" line are
  gone. `nameRows` gives each identified row a Name (library entity's DisplayTitle, else TMDB's
  translation via `Backend.LocalTitle` = tmdb.LocalTitle, cached a week in cache.db; asked for
  the distinct titles of the page, 8 at a time, the page waiting 2 s at most while the rest
  finishes in the background for the next load), a NameURL in arrgo (entity page, else
  `/<kind>/add?q=<title>&key=<key>`, the add page showing that one result) and a Poster (ident's,
  else the entity's) shown with `thumb` (w92). Episodes: number · library episode title, else
  `tv.EpisodeName(release)` (after SxxEyy / NxNN, cut at brackets and quality/source/codec words);
  the raw name moved to the cell's title attribute, the source link to a small ↗.
- Source language: `language` field added to every source (registry `languageField`);
  `indexer.SourceLanguage` sets it when the parse left Lang empty or "en" (the parser's default
  when a name says nothing), keeping explicit languages and "multi". `Reload` marks a source's
  items stale (`Index.MarkSourceStale`) when its language changes, and the reparse pass applies
  it again.
- Add pages: `path` field + Browse (`/library/browse-root`, admin, listing only inside the root
  folder via `insideRoot`); `data-fill` in arrgo.js puts the choice in the field. With a folder,
  `Engine.Add` runs without search, then `ScanRoot(root, path)` imports what is there and only then
  `SearchEntity` when Search now was ticked.

## 2026-12-28 — A finished catalog leaves the home page at once

Context: after its bar reached 100% a MusicBrainz update stayed on the home page ("100% done ·
0% left") for a long while: it read the rest of the dump's archive, swept the titles no longer in
it, counted every title for a log line, and then the run counted them again (countCatalog in
the run's cleanup) before it stopped being "running".

Decision: the MusicBrainz source stops reading the archive once release-group is done; the
metanode's "synced" log has no count; the run's count is started in the background after the run
is removed from `catalogs.running`. While a run has read everything but has work left without
progress (`Catalog.Finishing`: indexing/updating, no phase, ≥ 99.9%), the bar is indeterminate
and says "Finishing…".
- Follow-up: `metanode.Progress.Step` (`finishing(ctx, step)`): the sources report
  `StepSaving` before their last flush and `StepSweeping` before `Sweep`; the app copies it to
  `Catalog.Step`, and `CatalogProgress` shows "Downloaded · finishing" with "Now: <step>…".
  `TestUploadAfterIndexing` checks that a catalog whose indexing ended is uploaded by itself
  (first update, repository connected) and that Upload now works then and not while it runs.

## 2026-12-28 — Menu order, live search on Add pages, library scan review

- Main menu: Calendar after Games, before Activity.
- Add pages: the search input queries `/ui/search/group?kind=<kind>&only=1&add=1` as you type
  into `#add-live` (the header search's rows, actions and states); `add=1` sets
  `SearchData.AddPath`, which adds "Options…" (`/<kind>/add?q=&key=`, the full add form with
  root folder, profile and folder). Enter still opens the full results with every option.
- Scanner review (a long scan): Changed was called only at the end, so a scan cut by a restart
  lost the jobs of what it had recorded (the next scan sees those files unchanged); one database
  error on one file aborted the whole scan; `episode()` read all the episodes of a series for
  each of its files. Now: Changed every `changedBatch` (100) items and on any return (not on
  cancellation, whose DB may be closing); a file that cannot be recorded is counted
  (`Report.Failed`) and retried next scan, the scan stopping after `maxFailedInARow` (20); a
  `scanCache` keeps each series' episodes for the scan.
- `ScanRootLimit` / `ScanAllLimit(maxItems)`: `limitItems` keeps the files of the first N top
  folders (path order) of the new and changed ones, counting the rest as `Left`/`LeftItems`;
  removed files are handled in full. Library tools has "Only the first N items" on Scan and Scan
  all, remembered in `scan.max_items`. Its unmapped/missing counts use `CountFilesByStatus`
  instead of loading up to 100,000 rows each.

## 2026-12-28 — Names from channels; identification by other titles; IMDb akas

From the user's examples (the same title identified two ways, `El Arca` / `The Ark`; names not
read at all):
- `parse/prepare.go` runs before both parsers: a squashed name is split (camel case, `1x64K` →
  `1x6 4K`), a trailing `(YYYY)` after quality tags is moved after the title, `.by <name>` /
  `[by …]` signatures are cut. After: `splitAltTitle` moves `Title (Alt)` / `Title / Alt` into
  `core.Parsed.AltTitles` (stored in the index's extra_json). `Guess` falls back to `bareTitle`
  (only words: a movie guess) instead of failing, so those releases get a subject and are
  identified. `validGroup` rejects Audio/Dual/Latino/… ("Dual-Audio"). The alternative resolution
  pattern also takes a lone `4K`. Parser version 7: the index is parsed again. The Sonarr corpus
  test compares the title with its bracketed alternative put back.
- `identify.LookupWith`: tries the title, the alternative titles, `textnorm.Numerals` (last word
  II..X ↔ 2..10) and, for local catalogs with a non-English library language, the parts of a 2–4
  word name (no article alone), accepted only when both parts are titles of the same result; the
  queries carry the library language (`Identifier.Language`), so TMDB returns translated titles.
- IMDb catalog: `IMDbSource.Language` (option "Titles in the library language", default on,
  never for English) reads `title.akas` between ratings and basics into the scratch table (rows of
  kept titles whose language is it, or whose region is one of `akasRegions[lang]`; the language's
  own country sorted first) and `setAkas` puts them in alt_titles, the first as
  local_title/local_language. The dataset state carries `|akas:<lang>`, so changing it imports
  again; a mirror without the file imports without them and tries next time.

## 2026-12-28 — One destination on the add forms

The add forms had a Root folder select and an "Its folder inside the root folder" field ("empty:
arrgo names it"), which made adding something already on disk awkward. Now one Destination:
hidden `root_id` + `path`, the full path shown (`destDefault`: root + the folder the kind's
handler names, `LookupRow.Named` from `h.Folder`), and one Browse (`/library/browse-dest`: the
kind's root folders when there are several, then inside one). Use calls `/library/dest-use`,
which sets the hidden fields and the path shown out of band, closes the browser, and reads an
existing folder (`readFolder`: media files three levels deep, largest first; ParsePath of the
largest for title/year/quality; ids from the folder's tag and `.nfo` files); on the hand form it
fills the title/year/tmdb/imdb inputs left empty (sent with hx-include). Folder naming itself was
already configurable per kind (Settings → Root folders → Folder and file names, e.g.
`{year}/{title} ({year})/…`); the destination links there.

## 2026-12-28 — Library scans slow down near the load limits

The scanner already paused over the limits (Guard.Wait per new or changed file, and per probed
file; ffprobe at nice 10 / idle IO). Two gaps: the listing (Walk stats every file of the library
before anything is processed) never paused, and work ran flat out until the 10-second pressure
average crossed a limit. Now `load.Guard.Throttle` (Wait, then a wait of up to `maxSlow` 500 ms
growing from `slowFrom` 50% of the closest limit) is used per folder by `WalkPaced`, per file by
the scan and per file by the probe pass.


## 2026-12-29 — An imported catalog is used as it is

Context: after importing a catalog (from GitHub in the setup, or a backup in Settings → Backups)
the run went straight on with a provider update: for the dump catalogs that re-reads the whole
dumps and then sweeps the titles the provider no longer has ("Now: removing the titles the
provider no longer has…"), which loads the machine and takes long right when a new installation
should just start working. Also, since the backup's `last_sync` is usually older than the
catalog's interval, the schedule would have started that same update at its next cycle.

Decision (supersedes the 2026-12-28 "Setup import from GitHub starts up to date"):
- A successful import ends the run: no update, so no automatic backup/upload either. It records
  `catalog.<prov>.imported` (unix seconds).
- `updateCatalogs` measures the interval from `max(last_sync, imported)`: the first scheduled
  update comes a full interval after the import. **Update now** still runs it at once.
- The setup's catalogs step no longer starts an update for a catalog already indexed (imported
  in the step before). `catalogUpdateBlocked` is gone.
- A failed import still falls back to indexing from the provider, as before.
- Regular scheduled updates keep their sweep; leftover titles between an import and the next
  update are accepted.

## 2026-12-29 — Catalog worker: IMDb and TMDB synced on GitHub, applied as deltas

Context: even without the post-import update, keeping IMDb current on the NAS means re-reading its
full datasets daily (IMDb publishes no deltas) and touching every row (`seen_at`) for the sweep:
over an hour of CPU and disk. The owner asked for a daily GitHub job and a nightly update in arrgo,
as light as possible on the NAS. Shared catalogs (MusicBrainz, Open Library prebuilt) stay as they
are.

Decision:
- `arrgo catalog worker -provider imdb|tmdb` (`internal/app/catalogworker.go`) runs in the owner's
  private catalogs repository (template `deploy/github/arrgo-catalog-worker.yml`, daily 01:30 UTC
  plus `workflow_dispatch`, image from `ARRGO_IMAGE`). It is stateless: it downloads the newest full
  backup release, applies the published delta, runs the normal `metanode.Node.Sync`, and publishes
  `arrgo-delta-<prov>` (`delta.json` + `delta-<prov>-<to>.ndjson.zst`): every record changed (or
  tombstone) with `updated_at` after the full backup's `last_sync`, each with its time (`Record.At`),
  plus the worker's `meta_state`. Uploads go file first, then `delta.json`, then old files removed.
- Weekly (`-full-every-days`, 7) it publishes a new full backup (same format and tag scheme as the
  instance's uploads, `Filters` with language/min votes/min popularity) and deletes the older one.
  That day's delta still starts from the previous base (`From` unchanged, `Base` = new tag), so an
  instance updated the day before follows without downloading the new full backup.
- Options: flags > the full backup's `Filters` > defaults; old backups without `Filters` take the
  IMDb language from the `dataset` state's `|akas:` mark. Backups now write `Filters` for IMDb/TMDB.
- Instance: `catalog.github.nightly` ("HH:MM", Settings → Backups → GitHub → Daily worker) checked
  every 10 min; once a day after that time `UpdateFromWorker` starts a `catalogRun{delta: true}` per
  enabled IMDb/TMDB catalog (in the catalogs' turn, task *importing*, no TMDB key needed). It
  downloads the full backup only if `last_sync < delta.From`, then `ApplyDelta` stores records with
  `At > last_sync` in 500-record transactions keeping their times, and sets the states
  (`last_sync = delta.To`). After the first successful apply (`catalog.<prov>.delta_to`) the
  catalog is "from the worker": `updateCatalogs` and `autoUploadCatalog` skip it.
- Deltas carry no popularity-only changes (popularity is not in `data_json`), which keeps IMDb's
  daily delta small; the popularity of unchanged titles stays as it was on the instance.
- 2026-12-31: the first real run failed with a bare `GitHub: HTTP 500` right after the sync.
  `ghrelease.Error` now names the call (`(DELETE /releases/assets/…)`), `call` repeats GET, PATCH
  and DELETE up to three times on a 5xx (`RetryWait`, growing; POST never, it could create twice),
  and the worker only warns when it cannot delete an older file of the delta release (the changes
  are already published). A catalog without a full backup (`ErrNoFullBackup`) is a `::warning::`
  on the run and exit 0, not a failure.

## 2026-12-31 — With a GitHub repository connected, catalogs come only from it

Context: the owner chose to download the catalogs from their private repository so the NAS never
spends hours indexing. Until now a connected repository was only a backup target (auto-upload
weekly after updates) and IMDb/TMDB switched to the worker only after a nightly time was set and a
first delta applied; every other catalog went on updating from its provider.

Decision:
- `githubMode` = a repository is connected. Then `startCatalog` turns every sync run (Update now,
  setup, start-up resume, reindex after debug mode; not backups or explicit imports, not with the
  debug limit on) into `catalogRun{github: true}`: `updateFromGitHub` applies the worker's delta when
  `arrgo-delta-<prov>` exists, otherwise imports the newest full backup when its `last_sync` is newer
  than the local one, otherwise does nothing ("nothing newer there"). Only when the repository holds
  nothing of the catalog (`errNotInGitHub`) is it synced from the provider: at once when asked by
  hand (`force`), or at night only if its interval passed (`syncDue`).
- `updateCatalogs` (the provider schedule) does nothing in GitHub mode; `nightlyGitHub` runs every
  enabled catalog once a day at `catalog.github.nightly`, which now defaults to 05:00 (no "off": to
  go back to the providers, disconnect). `UpdateFromWorker` became `UpdateFromGitHub` (all catalogs).
- The automatic upload after updates is gone: in GitHub mode the repository is the source, and a
  catalog synced locally because the repository lacks it would, once uploaded, stop being synced.
  Uploading is by hand (Upload now), which is also how TMDB's first full backup gets there.
- The shareable catalogs in the repository therefore change only when a newer backup is uploaded;
  accepted, as the owner prefers stale titles to local indexing.

## 2027-01-02 — With a GitHub repository connected, arrgo never indexes by itself

Context: the home page showed catalogs indexing every day. The nightly GitHub run synced from the
provider every catalog the repository lacks once its interval passed (`syncDue`): TVmaze and Open
Library (daily), MusicBrainz, AniList, retro games. The owner wants the nightly run to only
download from GitHub.

Decision:
- Same day, tightened by the owner: arrgo indexes only when no repository is connected. In GitHub
  mode every `startCatalog` sync run (by hand, setup, live provider, start-up, debug mode included)
  is a `github` run, which never falls back to the provider (`errNotInGitHub` only records "not in
  the repository"); `catalogRun.force` and `syncDue` are gone, and a failed GitHub import no longer
  indexes instead. The catalog panel shows "Download from GitHub now" (`Catalog.FromGitHub`) and
  hides the prebuilt download.
- The missing catalogs are added by the catalogs workflow instead (next entry).

## 2027-01-02 — The catalogs worker keeps every catalog and builds the missing ones

Context: with a repository connected arrgo now indexes nothing, so every catalog must reach the
repository some other way than an instance indexing and uploading it. The owner asked for the
missing ones to be added to `macklus/arrgo-catalogs`.

Decision:
- `RunCatalogWorker` accepts every catalog (`WorkerProviders`). IMDb and TMDB keep the daily delta.
  The others get no delta (it carries only `entities`; e.g. `rom_hashes` of retro games would be
  lost): when their full backup is `FullEvery` old (7 days) the worker downloads it, syncs and
  publishes a new one; otherwise it returns at once. The instance already imports a newer full
  backup (`updateFromGitHub`).
- No full backup in the repository: the worker indexes the catalog from scratch in the runner and
  publishes it (IMDb also gets an empty delta from it). TMDB is the exception (about 10 hours of API
  calls, longer than a runner's 6 hours): still `ErrNoFullBackup`, a warning.
- First-build options: those of the prebuilt catalogs (`catalogDef.Prebuilt`: MusicBrainz every
  release group, Open Library books with a cover); later runs keep the manifest's. Instance
  uploads now write these options too (`catalogFilters`).
- The workflow's `all` runs every catalog, one at a time. It needs an image with this code:
  `ARRGO_IMAGE` must point to such a build until a release carries it.

- The first worker run failed on AniList: `anilist page 101: HTTP 400`. AniList refuses plain
  pages past the first 5,000 results (100 × 50). Its copy now pages by id (`id_greater` the last
  id read, always page 1), one page at a time (its rate limit sets the pace anyway); a page that
  does not move forward ends the listing. This also fixed instances' own AniList copies, which
  stopped at the same page.
