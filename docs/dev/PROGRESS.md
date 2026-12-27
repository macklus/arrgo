# Progress

Working state for Claude Code. See `docs/dev/BRIEF.md` section 5.
Resume from the first unticked task of the first open iteration.

## Credentials needed from the user

None of these block development (everything is tested with fakes); they are needed for manual tests:

| What | Where it is configured | Needed from |
| --- | --- | --- |
| TMDB API key (v3 key or v4 read token) | `tmdb.api_key` / `ARRGO_TMDB_API_KEY`, or Settings → General | iteration 2 |
| Jellyfin API key | Jellyfin Dashboard → API Keys, then Settings → Media servers | iteration 2 |
| Telegram `api_id` / `api_hash` + a Telegram account | `telegram.api_id`, `telegram.api_hash`, then Settings → Download sources → Telegram | iteration 5 |
| Plex token | Settings → Media servers | optional |

## Iteration 0 — Skeleton

- [x] Layout, interfaces, state machine, quality, store, pipeline, scan, media servers, fetch, unpack, packs
- [x] Web base: Echo v5, scs sessions, setup, login, CSRF, roles, API tokens
- [x] Test compose and Makefile (`up`, `clean`)
- [x] Translate everything still in Spanish to English (DESIGN, code comments, UI strings, messages, migrations)
- [x] Build with real dependencies (`go mod tidy`, templ, htmx) and match the Echo v5 API
- [x] Tests for `internal/store` and `internal/web`
- [x] README Features/Roadmap and first version of `docs/`
- [x] `make check` and `make it` green

Done when: `make up` (arrgo starts by itself) → `http://localhost:7890/setup` creates the admin and lands on `/`.

### How to test (iteration 0)

1. `make up` (the container builds and starts arrgo; `make logs` on the host follows it).
2. Open `http://localhost:7890` → you are redirected to `/setup`.
3. Create `admin` with a password of 10+ characters → you land on `/` ("Signed in as admin (admin)").
4. Log out and log in again; `http://localhost:7890/api/v1/health` answers `{"status":"ok",...}`.

## Iteration 1 — Web base

- [x] Settings table (migration 0003) and seeding of profiles/root folders from config or defaults
- [x] Users management for admins (create, role, disable, reset password, delete, last admin protected)
- [x] Account page: own password and API tokens
- [x] Quality profile and root folder settings (web + API)
- [x] SSE hub and `/events`
- [x] Per-IP login limiter
- [x] Tests: roles visibility, user management, profiles/roots, tokens, limiter, SSE, seeding
- [x] Docs and README

Done when: two users with different roles only see what they are allowed to.

### How to test (iteration 1)

1. `make up`; log in as the admin created in iteration 0 (or create it at `/setup`).
2. **Settings → Users**: create `alice` (role `user`, password `alice password`) and `vera` (role `viewer`).
3. In a private window log in as `alice`: there is no **Settings** link and `http://localhost:7890/settings` answers 403.
4. As admin, change `alice` to `viewer` in **Settings → Users**: her next page shows `(viewer)`; tick **Disabled** and her next page sends her to `/login`.
5. **Account → API tokens**: create a token and run `curl -H "X-Api-Key: <token>" http://localhost:7890/api/v1/me`. With alice's token, `/api/v1/users` answers 403.
6. **Settings → Quality profiles** shows the four default profiles; edit one, set min above max → the form refuses it.
7. **Settings → Root folders** lists `/data/media/{movies,tv,music,books}` with free space.
8. Fail the login 10 times from the same browser → "Too many failed attempts".

## Iteration 2 — Movies

- [x] Repositories: entities, jobs, history, blocklist, library files, components, cache, index (migrations app/0004, index/0002)
- [x] Release parser (movies, plus TV/music/book patterns) and title normalisation
- [x] Movie kind plugin (`core.MediaHandler`): matching, folder naming, file placement
- [x] Decider: profile, upgrades, size limits, blocked words, blocklist, delay, tie-break
- [x] TMDB client with cache.db (v3 key or v4 token), metadata chain
- [x] Torznab/Newznab and RSS sources; indexer with cursors, back-off, Retry-After, active search, re-parse, retention
- [x] qBittorrent client (magnets, .torrent links, info-hash, seeding limits, path mapping)
- [x] Media servers: Jellyfin/Emby, Plex, Kodi; grouped notifications
- [x] Engine: search → grab → track → verify/unpack/import → notify; failures blocklist and retry; RSS sync; backlog
- [x] Registry of components with generic settings forms and test buttons
- [x] Web: movies list/add/detail, interactive search, queue (live), wanted, history, blocklist, general settings; REST API
- [x] Tests: unit tests for every package, app end-to-end test with fakes, integration tests (qBittorrent, Jellyfin, Jackett, trawl, full movie flow); `make it` green
- [x] Docs and README

Done when: add a movie on the web and it shows up in Jellyfin without touching anything.

### How to test (iteration 2)

Needs: a TMDB key (or add the movie by hand), at least one indexer in Jackett (Jackett needs internet).

1. `make up`; log in at `http://localhost:7890`.
2. Jackett at `http://localhost:9117`: add an indexer (e.g. a public one), copy the API key (top right).
3. qBittorrent at `http://localhost:8080`: the test stack lets the compose network in without a password.
4. Jellyfin at `http://localhost:8096`: finish the wizard, add a **Movies** library on `/data/media/movies`, then Dashboard → API Keys → create one.
5. arrgo **Settings**:
   - **General**: paste the TMDB key.
   - **Download sources → Torznab → Add every indexer of Jackett**: `http://jackett:9117`, API key from Jackett, categories `2000` → **Add every indexer**.
   - **Download clients → qBittorrent**: URL `http://qbittorrent:8080`, save path `/data/downloads/torrent` → **Test** → **Save**.
   - **Media servers → jellyfin-1** (seeded from `config.dev.yaml`): paste the API key, tick **Enabled** → **Test** → **Save**.
6. **Movies → Add**: search a well-seeded film, keep *Search now*, **Add**.
7. **Queue** shows the download moving; when done, the movie page lists the file under `/data/media/movies/<Title> (<Year>) {tmdb-<id>}/`, and ~30 s later it appears in Jellyfin.
8. **Interactive search** on the movie page lists accepted and rejected releases with reasons.

## Iteration 3 — Library

- [x] `core.PathParser` and movie `ParsePath` (folder title/year/id tag, file quality)
- [x] Scanner: walk, diff, move detection by partial hash, matching by id tag/title/provider, new items, unmapped, missing
- [x] Scheduling: start-up, interval, fsnotify watch, on demand; background ffprobe
- [x] Views: library overview, have/missing/upgradable/unmapped filters, unmapped and gone files with assignment
- [x] Manual import from any folder; organize with preview
- [x] Tests: scanner, manual import/organize, app test importing an existing library
- [x] Docs (`docs/library.md`) and README

Done when: an existing library is imported and what is missing is visible.

### How to test (iteration 3)

1. Inside `make up`: create an existing library before starting arrgo:
   ```sh
   mkdir -p "/data/media/movies/Heat (1995)" "/data/media/movies/Alien (1979) {tmdb-348}" /data/downloads/manual
   ffmpeg -loglevel error -f lavfi -i testsrc=duration=2:size=1920x1080:rate=5 "/data/media/movies/Heat (1995)/Heat (1995) [Bluray-1080p].mkv"
   ffmpeg -loglevel error -f lavfi -i testsrc=duration=2:size=1280x720:rate=5 "/data/media/movies/Alien (1979) {tmdb-348}/Alien.1979.720p.WEB-DL.mkv"
   cp "/data/media/movies/Heat (1995)/Heat (1995) [Bluray-1080p].mkv" /data/downloads/manual/Ronin.1998.1080p.BluRay.x264-GRP.mkv
   make restart   # arrgo rescans on start
   ```
2. **Library** shows the scan report of `/data/media/movies`; **Movies** lists Heat and Alien (with TMDB details if a key is set).
3. **Movies → Show: upgradable** lists Alien (WEBDL-720p is below the default HD cutoff).
4. Add *Ronin (1998)* by hand: it appears in **Movies → Show: missing** and in **Wanted**.
5. **Library → Manual import**, folder `/data/downloads/manual`: the Ronin file is pre-assigned to Ronin; **Import** → it is now in `/data/media/movies/Ronin (1998)/`.
6. Delete a file on disk and press **Library → Scan**: it appears under *Files gone from disk* and the movie is missing again.
7. On a movie page, **Organize** previews the rename to `Title (Year) [Quality].mkv` and applies it.

## Iteration 4 — Robustness

- [x] Unpacking with xtractr (rar, multi-volume rar, 7z, zip, iso, tar): zip-slip, symlink, bomb and executable protection, archive passwords
- [x] Fetcher tiers: tls-client (Chrome fingerprint) → trawl, clearance cookies + UA reused per domain (cache.db)
- [x] Blocklist and retry (iteration 2) plus quality-lie detection with ffprobe
- [x] Health checks with notifications and a page; system API
- [x] Notifications: Telegram bot, Discord, ntfy, Gotify, email, webhook, script, per event
- [x] Backups: daily, manual, list and download
- [x] Direct HTTP downloads with resume
- [x] Tests: RAR release imported (engine), Cloudflare-protected indexer through the solver (app), notifiers, health, fetch, unpack, direct; `make it` green with qBittorrent, Jellyfin, Jackett and trawl
- [x] Docs and README

Done when: a release in RAR is imported; an indexer behind Cloudflare responds.

### How to test (iteration 4)

1. RAR import: inside `make up`, create a RAR-only "download" and import it by hand through the pipeline test, or watch a real RAR release from an indexer go through **Queue** (states `unpacking` → `importing`); the extracted files under `/data/.tmp/unpack/<job>` disappear after the import.
   Quick check without an indexer: `go test ./internal/engine -run RAR -v`.
2. Cloudflare: add a Torznab source of an indexer protected by Cloudflare (or a Jackett indexer that needs FlareSolverr). With `solver.url: http://trawl:8191/v1` (already in `config.dev.yaml`), **Test** passes and **Settings → Download sources** shows items; trawl's log (`docker compose logs trawl`) shows the solved challenge once, later polls reuse the cookies.
3. **Settings → Notifications → Webhook**: point it at `https://webhook.site/...` or a local `nc -l`, tick *grab/import/failure*, **Test** → a JSON arrives.
4. **Settings → Health**: stop qBittorrent (`docker compose stop qbittorrent`), **Run the checks now** → *Download client ... error*; the home page lists the problem.
5. **Settings → Backups → Back up now** → a new `app-*.db` you can download.

## Iteration 5 — Telegram

- [x] `telegram.API` interface, `GotdAPI` (gotd/td v0.177, user account, file session) and `Fake`
- [x] Account login from the web: application credentials, phone → code → two-step password, logout
- [x] Channel source: @name, t.me links, invite links (joins), numeric ids; full history in batches, cursor by message id, push updates wake the poller, split releases grouped, FloodWait → back-off, `#arrgo-index` hook
- [x] Native downloader: multi-part, resume after restart, file references refreshed, FloodWait waits
- [x] Health check for the account
- [x] Tests: telegram package with the fake, app test (login with 2FA, private channel by invite, index, download, import, push update)
- [x] Docs (`docs/telegram.md`) and README; `make it` green

Done when: a private channel is indexed and a movie is downloaded from it.

### How to test (iteration 5)

Needs: `api_id`/`api_hash` from https://my.telegram.org and a Telegram account; a private channel you can invite yourself to (create one, post a small video file named like `Big.Buck.Bunny.2008.1080p.WEB-DL.x264-TEST.mkv`).

1. `make up`; **Settings → Download sources → Telegram**: enter api_id/api_hash (step 1), then the phone, the code from your Telegram app and the 2FA password if any → "Logged in as ...".
2. **Settings → Download sources → Telegram channel**: paste the private channel's invite link (`https://t.me/+...`) → **Test** → **Save**. The source shows 1 item after the first poll.
3. **Movies → Add** by hand: *Big Buck Bunny*, 2008 (or search it with TMDB), *Search now*.
4. **Queue** shows the `telegram` client downloading; the file lands in `/data/media/movies/Big Buck Bunny (2008)/`.
5. Post another file to the channel: within seconds (push update) it appears in the index (the source's item count grows).

## Iteration 6 — TV

- [x] TV kind plugin: matching (standard SxxEyy and packs, daily air dates, anime absolute numbers), folder/file naming, placement per episode, `ParsePath`
- [x] Multi-episode files (`file_links`, migration app/0005)
- [x] Engine: season pack preference, no duplicate grabs while a pack downloads, packs only upgrade other episodes, sibling jobs closed on import, season search
- [x] Monitoring options on add (all, future, missing, first/last season, none), per episode and per season toggles
- [x] Series refresh from TMDB (daily and on demand)
- [x] Scanner: TV files matched to episodes, multi-episode links
- [x] Tests: TV plugin, engine season pack imported per episode, app test adding a series from the web; `make it` green
- [x] Docs and README

Done when: a full season is downloaded and imported per episode.

### How to test (iteration 6)

Needs a TMDB key and an indexer with TV (Jackett, category 5000).

1. **Settings → Download sources**: make sure the Torznab source polls `2000,5000`.
2. **TV → Add**: search a short, finished series (e.g. a miniseries), monitor *all*, type *standard*, *Search now*.
3. With every episode missing, arrgo prefers a season pack: **Queue** shows a single download for the season.
4. When it finishes, the series page lists each episode with its file, under `/data/media/tv/<Show> (<Year>)/Season 01/<Show> - S01E01 - <Title>.mkv`.
5. Toggle an episode's monitoring, unmonitor a season, use **Search season** and **Refresh episodes**.

## Iteration 7 — User requests

- [x] Migration app/0006: request details, decision, note; per-user auto-approve
- [x] Requests repository (duplicates refused while open)
- [x] Web: new request with metadata search or by title, list per user / all for admins, approve with root folder and profile, decline with reason, withdraw
- [x] Approval adds the item and searches it; requests become available when imported
- [x] Auto-approve per user (Settings → Users), admins auto-approved
- [x] `request` notifications; REST API
- [x] Tests: app test (viewer refused, user requests, admin approves, downloaded, available, auto-approve); `make it` green
- [x] Docs and README

Done when: a `user` requests, the admin approves and it is downloaded.

### How to test (iteration 7)

1. As admin, **Settings → Users**: create `alice` with role `user`.
2. Log in as `alice` (private window) → **Requests → New request: movie** → search a film → **Request**. The list shows it *pending*; alice has no Settings and cannot approve.
3. As admin, **Requests → pending** → choose root folder/profile → **Approve**. The movie appears in **Movies** and is searched; **Queue** shows the download.
4. When imported, alice's **Requests** shows it *available*.
5. Tick **Auto-approve requests** for alice: her next request is approved without the admin.

## Iteration 8 — Index packs

- [x] Pack format: `tar.zst` with signed manifest + items.ndjson; instance signing key in `/config/keys/ed25519`; fingerprints
- [x] Export full or delta per Telegram source; download; post to the channel with `#arrgo-index`
- [x] Import by upload, URL or channel detection; signature + hash; TOFU publishers (impersonation refused, ask/auto/blocked); local source required; MTProto sampling; staging; parse with the local parser; cursor jump
- [x] Settings → Packs page (identity, export, import, received/exported packs, publishers)
- [x] Tests: pack format, service (two instances, delta, forged/tampered/impersonated packs, channel packs waiting for trust), app test across two instances through the web, backup download; `make it` green
- [x] Docs (`docs/packs.md`) and README

Done when: export on one instance, verified import on another.

### How to test (iteration 8)

Needs two arrgo instances whose Telegram accounts can read the same channel (the second can be a copy run with another `config_dir`, e.g. `ARRGO_CONFIG_DIR=/tmp/b ARRGO_LISTEN=:7890 go run ./cmd/arrgo -config config.dev.yaml` inside the container, logged in with another account or the same one).

1. Instance A: a Telegram source indexed (iteration 5). **Settings → Packs**: note the fingerprint, **Export** with *Full* → download the pack from *Exported packs*.
2. Instance B: add the same channel as a Telegram source (set a long poll interval so it does not read it itself), **Settings → Packs → Import** the file → *Received packs* says *imported* with A's name; the source shows the items and its cursor is at the pack's last message.
3. Tamper test: change one byte of the file and import it again → *rejected* with a signature/integrity error.
4. Channel distribution: on A export a *delta* with **Post it to the channel**; B's poller finds the `#arrgo-index` message; since A is already trusted (step 2) it is imported; a pack from an unknown publisher would wait for **Trust and import**.

## Iteration 9 — Metanode and metadata packs

- [x] `meta` migration set and `metadb`: local provider (FTS lookup, get), records, deltas, state
- [x] TMDB daily ID exports and `/changes`
- [x] Metanode: seed by popularity, refresh changes, publish full + delta signed packs with `index.json`, public read-only `/packs/meta/`
- [x] `mode: metanode` runs only the provider sync (plus web, backups)
- [x] Subscriber: feeds in Settings → Packs, full then deltas, TOFU publishers, applies into `meta-tmdb.db`
- [x] Resolution order meta-tmdb.db → live TMDB; movies/TV can be added with packs and no key
- [x] Tests: metanode + subscriber (offline resolution, deltas, impostor), app test with a metanode and a friend without TMDB
- [x] Docs and README

Done when: an instance resolves movies without calling TMDB.

Open point for the user: the metanode maintains TMDB only; MusicBrainz, Open Library and IMDb/Wikidata mirrors from DESIGN section 6 are not implemented (see DECISIONS, "Metanode scope").

### How to test (iteration 9)

1. Run a metanode next to the stack: inside `make up`, `ARRGO_MODE=metanode ARRGO_CONFIG_DIR=/tmp/metanode ARRGO_LISTEN=:7890 ARRGO_TMDB_API_KEY=<key> ARRGO_METANODE_TMDB_MIN_POPULARITY=200 ARRGO_BASE_URL=http://localhost:7890 go run ./cmd/arrgo &` (a high popularity keeps the first seed small).
2. Wait for "metadata pack published" in its log; `curl localhost:7890/packs/meta/index.json` lists a full pack.
3. On the main instance remove the TMDB key (**Settings → General → Remove the stored key**, and no `ARRGO_TMDB_API_KEY`), then **Settings → Packs → Metadata pack feeds**: `http://localhost:7890/packs/meta/` → **Save and sync now** → "meta-tmdb.db: N movie".
4. **Movies → Add**: search a popular film → results come from the local metadata; add it. No TMDB key is set, so nothing could have called TMDB.

## Iteration 10 — Music and books

- [x] MusicBrainz provider (release groups, 1 req/s, neutral User-Agent, cache) and Open Library provider (works, authors, covers)
- [x] Music kind: matching by album/artist/year, `Artist/Album (Year)` with every track, multi-disc prefix, `ParsePath`
- [x] Book kind: matching by title/author/year, best format, `Author/Title (Year)/Title.ext`, `ParsePath`
- [x] Two-level item folders (`core.FolderDepther`) in engine, scanner and organize; scanner checks artist/author
- [x] Engine: files replaced by an upgrade are recycled once per entity (albums have many files)
- [x] Tests: providers, plugins, app test with an album and a book from lookup to import; `make it` green
- [x] Docs and README

Done when: an album and a book end to end.

### How to test (iteration 10)

1. Jackett with an indexer that has music and books; Torznab source with categories `2000,5000,3000,7000`.
2. **Music → Add**: `Artist - Album` → **Add** with *Search now* → the album folder appears under `/data/media/music/<Artist>/<Album> (<Year>)/` with its tracks.
3. **Books → Add**: `Author - Title` → **Add** → `/data/media/books/<Author>/<Title> (<Year>)/<Title>.epub`.
4. Existing music/books libraries in that layout are picked up by **Library → Scan**.

## Iteration 11 — Extras (DESIGN section 10)

Each extra and the test that covers it:

- [x] Monitoring options: series all/future/missing/first/last/none (`TestAddSeriesFromTheWeb`), movie minimum availability (`TestAvailability`)
- [x] Series types standard, daily, anime (`internal/media/tv` tests)
- [x] Tags with library filter (`TestExtras`)
- [x] Remote path mapping: download clients and media servers (`qbit`, `usenet`, `mediaserver` tests)
- [x] Recycle bin: upgrades and deletions go to `/data/.recycle`, retention `recycle.days` (`TestUpgradeRecyclesOldFile`, `TestCleanRecycle`, `TestExtras`)
- [x] Notifications per event (`internal/notify` tests)
- [x] Health checks (`internal/kit/health` tests)
- [x] Backups, download (`TestBackupNowPrunes`, `TestBackupDownload`)
- [x] Manual import (`TestManualImportAndOrganize`, `TestExistingLibraryImport`)
- [x] Seeding limits and removal after seeding (`qbit` tests, `TestNFOAndSeedingRemoval`)
- [x] Import lists (TMDB list, TMDB popular, plain ids) and exclusion list (`internal/library/importlist` tests, `TestExtras`)
- [x] Calendar and iCal (`TestExtras`)
- [x] Kodi `.nfo`, off by default (`TestNFOAndSeedingRemoval`, `TestExtras`)
- [x] Own Newznab/Torznab feed (`TestExtras`)
- [x] User requests with approval (iteration 7)
- [x] Usenet clients SABnzbd and NZBGet from DESIGN section 4 (`internal/download/usenet` tests)
- [x] Fix: full-text search of the index (`TestIndexSearch`); fix a race that could leave a failed job waiting
- [x] `make check` and `make it` green on the final `feature/base`
- [x] Docs and README

Done when: each extra with its test.

### How to test (iteration 11)

1. **Calendar**: add a running series; the page lists upcoming episodes. Create an API token in **Account** and subscribe a calendar app to `http://localhost:7890/api/v1/calendar.ics?apikey=<token>`.
2. **Settings → Import lists → TMDB list**: a public list id → **Sync every list now** → its movies appear in **Movies**.
3. Delete one of them with **Exclude from import lists** and **Also delete the files**: it is in **Settings → Exclusion list**, its file in `/data/.recycle/<date>/`, and the next sync does not add it again.
4. **Edit** a movie with tags `4k` → **Movies** with *Tag* `4k` shows it.
5. **Settings → General → Kodi**: tick .nfo → the next import writes `movie.nfo` next to the file.
6. Own feed: `curl "http://localhost:7890/api/v1/newznab/api?t=search&q=<title>&apikey=<token>"` returns Torznab RSS.
7. Usenet: with a SABnzbd or NZBGet and a Newznab indexer, add them in Settings and grab an NZB release.

## After iteration 11 — Dev container and name parsing rules

- [x] Dev container runs arrgo by itself on :7890 (`deploy/dev/arrgo-dev.sh`); `go build` works on the mounted source (git `safe.directory`); `make restart` and `make logs`
- [x] Regex-driven name parser: clean, tv and movie rules with named groups; about 20 builtin schemes (scene, P2P, fansub, Spanish trackers, word forms in several languages, daily, mini-series, packs) (`internal/media/parse` rules tests)
- [x] Files inside downloads/library take season and title from their folders (`TestTVPath`, `TestPlanSeasonFromFolder`)
- [x] Rules stored in `parse_rules`, builtin ones synced on start; Settings → Parsing tests names, toggles builtin rules, adds/edits/deletes own rules; index re-parsed after changes (`TestParseRulesInDatabase`)
- [x] Docs: `docs/parsing.md`, README, DECISIONS

### How to test (name parsing)

1. `make up`: arrgo is already on `http://localhost:7890` (no `make run` needed); `make logs` on the host follows it.
2. **Settings → Parsing → Test a name**: try `Serie [HDTV 720p][Cap.101_103][AC3 5.1 Castellano]` (S01E01-E03, rule cap-code), `Show Name (2019)/Season 3/05 - The Title.mkv` (file path row: S03E05) and `[ www.site.com ] - Dune.2021.1080p.mkv` (movie Dune 2021).
3. Add a rule: kind tv, name `chap`, priority 5, pattern `\bChap (?P<season>\d+) (?P<episode>\d+)\b`, example `My Show Chap.2.14.mkv` → saved; testing `My.Show.Chap.3.07.mkv` shows S03E07 with rule chap. A wrong example is refused with the reason.
4. Disable a builtin rule (e.g. cap-code) and restart (`make restart` in the container): it stays disabled.
5. Downloaded pack with bare names: in the container `mkdir -p "/data/downloads/manual/Show.S01.1080p" && ffmpeg -loglevel error -f lavfi -i testsrc=duration=2:size=1280x720:rate=5 "/data/downloads/manual/Show.S01.1080p/E02.mkv"`, then **Library → Manual import** of that folder for a series with S01E02 wanted: the file is matched to S01E02.

## After iteration 11 — Metanode for every provider

- [x] `metanode.Source` interface; one node per provider in `metanode.providers`, served under `/packs/meta/<provider>/` with a directory `index.json`; subscribers follow the directory (`TestNodeDirectoryServesEveryProvider`)
- [x] TMDB source (as before), MusicBrainz JSON dumps (`TestMusicBrainzDumps`), Open Library dumps + recent changes (`TestOpenLibraryDumps`), IMDb datasets + Wikidata TMDB ids (`TestIMDbDatasetsWithWikidata`)
- [x] Deltas carry only real changes and removals (tombstones); full imports sweep what disappeared; cross ids (`imdb:` ↔ `tmdb:`) and `Artist - Album` / `Author - Title` searches in every meta database
- [x] Friends resolve movies, series, albums, books and IMDb ids without calling any API (`TestFriendResolvesMoviesFromMetanode`)
- [x] Config `metanode.providers` and per-provider blocks; docs (packs, configuration), README, DECISIONS

### How to test (metanode providers)

Real dumps are large (Open Library about 3 GB, MusicBrainz release groups hundreds of MB); IMDb with a high vote threshold is the quickest.

1. Inside `make up`: `ARRGO_MODE=metanode ARRGO_CONFIG_DIR=/tmp/metanode ARRGO_LISTEN=:7890 ARRGO_BASE_URL=http://localhost:7890 ARRGO_METANODE_PROVIDERS=imdb,musicbrainz ARRGO_METANODE_IMDB_MIN_VOTES=200000 ARRGO_METANODE_MUSICBRAINZ_MAX_ITEMS=5000 go run ./cmd/arrgo &` and wait for "imdb datasets imported" and "musicbrainz dump imported" in the log.
2. `curl -s localhost:7890/packs/meta/index.json` lists `imdb` and `musicbrainz`; `curl -s localhost:7890/packs/meta/imdb/index.json` lists a full pack.
3. In arrgo on :7890 **Settings → Packs → Metadata pack feeds**: `http://localhost:7890/packs/meta/` → **Save and sync now**; the page lists `meta-imdb.db` and `meta-musicbrainz.db` counts.
4. Without a TMDB key, **Movies → Add** finds "The Matrix" from `meta-imdb.db`; **Music → Add** finds albums of the 5000 most voted release groups without calling MusicBrainz (see the log).

## After iteration 11 — UI design

- [x] Design stylesheet embedded as delivered; `app.css` additions; `arrgo.js` (theme, `/`, menus, keyboard) (`TestStaticAssets`)
- [x] Fix: static files were served with a 404 (htmx never loaded)
- [x] Layout: header with logo slot, global search with live dropdown, theme switch, user menu; main menu; Activity sub-menu; Settings section pills; auth card for login/setup
- [x] Global search page and live results over the library and every metadata provider
- [x] Live results grouped by kind, each group loaded on its own as its providers answer (`TestGlobalSearchLibrary`)
- [x] Home (stats, health, coming up), libraries (poster grid / list, filters, per-item actions, monitor toggle), item page (hero, seasons, files, downloads), queue/wanted/history/blocklist, requests, month calendar + agenda, account, settings index and profile form, add page
- [x] Visual check with headless Chrome on sample data (desktop and phone, light and dark)

### How to test (UI design)

1. `make up`, open `http://localhost:7890`: log in; the header shows the search box, theme switch and user menu.
2. Press `/` and type a title: the dropdown shows a group per kind (Movies, TV, Music, Books, Games), each showing "Searching…" until its providers answer, then up to five titles with their state; a tab shows only that kind (up to ten); ↑ ↓ ↵ move and open, Esc closes; "See all results" opens `/search`.
3. **Movies**: poster grid with status strips; switch to the list view; filters; the bookmark toggles monitoring.
4. Switch Light / Dark / System in the header: the choice survives a reload.
5. Narrow the window below 640 px: the search moves to its own row, posters go to three columns, tables become cards.
6. Optional: drop a `logo.svg` into `internal/web/views/static/` and `make restart`.

## After iteration 11 — First-run setup and access modes

- [x] Setup step 1: require a login (single administrator) or open access (`TestSetupLoginHome`, `TestSetupOpenAccess`)
- [x] Setup step 2: library folders per kind, checked, saved and scanned; monitor-found option for the scanner
- [x] Open mode: no login, admin rights, API open, no Account; Settings → Users → Access switches modes
- [x] One administrator: other users are users or viewers (`TestSingleAdministrator`)
- [x] Docs: getting started, users and API, README, DECISIONS

- [x] Setup step 2: library language and "force my library to be in this language" (existing and new / only new) with the Plex/Jellyfin warning; also in Settings → General (`TestLocalTitle`, `TestLibraryLanguage`)

### How to test (setup)

1. `make clean` (removes the volumes) then `make up`; open `http://localhost:7890`: the setup opens.
2. Leave **Require a login** ticked, enter an administrator and continue. Step 2: choose a language and **For what I have and what is new**: the warning about Plex/Jellyfin appears. Step 3: keep the `/data/media/...` folders and **Finish and scan library**: Home opens, the user menu shows the admin with **Log out**. With a TMDB key and movie folders like `Heat (1995) {tmdb-949}`, they are renamed to the translated title (log: `library language applied`).
3. **Settings → Users**: the role list offers only user and viewer; **Turn off login**: a private window opens arrgo without logging in and the user menu says "Login is off".
4. **Turn on login** again: it asks to log in as the administrator.
5. Repeat 1 leaving the box unticked: no login is ever asked.

## After iteration 11 — Telegram settings wizard

- [x] Settings → Download sources → Telegram in three steps: api_id/api_hash → phone, code, 2FA → "Logged in as"; each step hides the others; log out returns to step 1 (`TestPrivateTelegramChannel`)

### How to test (Telegram wizard)

1. **Settings → Download sources → Telegram** with no `telegram.*` in config.yaml: only api_id and api_hash are asked for ("Step 1 of 3").
2. Save them: the credentials disappear and the phone login shows ("Step 2 of 3"); **Change api_id and api_hash** goes back to step 1.
3. Phone → code → 2FA password: only "Logged in as …" and **Log out** remain.
4. **Log out**: step 1 again, with the api_id filled in and the api_hash empty.

## After iteration 11 — Live item count while polling

- [x] **Poll now** (and any running poll) shows "polling…" in the Items column, reloaded every 5 s until the poll ends (`TestSourceItemsReloadsWhilePolling`)
- [x] A source with a backlog (Telegram history, 2000 messages per poll) polls again after 3 s instead of the interval (`TestBacklogPollsAgainSoonAndShowsPolling`)

### How to test (live count)

1. **Settings → Download sources** with a Telegram channel that has thousands of messages; press **Poll now**.
2. The Items cell shows "polling…" and the number grows every few seconds while the history is read; when it ends, "polling…" disappears and the cell stops reloading.

## After iteration 11 — Available page

- [x] **Available** in the main menu after Calendar: indexed items, newest first, filters by source (pills with counts), kind and title, 100 per page (`TestPrivateTelegramChannel`)

### How to test (Available)

1. With at least one source that has polled, open **Available**: the latest items, with "All sources · N" and one pill per source.
2. Click a source pill, then **Movies**: both filters apply (see the address); type a title and **Filter**.
3. With more than 100 items, **Older** / **Newer** page through.

## After iteration 11 — Load all, Available filters, audio and subtitles

- [x] **Load all** next to Poll now for Telegram and Torznab/Newznab sources: paged backfill with confirmation, FloodWait/Retry-After waits, progress saved across restarts (`TestLoadAllPagesThroughTheBacklog`, `TestLoadAllResumesAfterRestart`, `TestPrivateTelegramChannel`)
- [x] Available: column headers are the filters (title, type, quality, video, audio, language, subtitles, source); episodes show `SxxEyy · title` from the library (`TestAddSeriesFromTheWeb`)
- [x] Parser: audio and subtitles (index columns `audio`, `subs`, parser version 5), rules `telegram-handle`, `nxnn-leading`, `title-number`, numeric groups rejected (`TestAudioSubtitlesAndLanguage`, `TestTVNames`)

### How to test (Load all and Available)

1. **Settings → Download sources**: a Telegram channel shows **Load all** next to **Poll now**; press it and accept the warning. The Items cell shows "loading all… N read" and grows every 5 s; it ends by itself.
2. Restart arrgo (`make restart`) in the middle of a Load all: it continues from where it was (log `load all started`).
3. **Available**: pick a value in the Quality, Audio, Subtitles... headers: the list filters at once and the address keeps the filters. **Clear filters** resets them.
4. Add a series to the library and have an episode release of it indexed: its row reads `S01E02 · <episode title>`.
5. Names like `Bola de Dan - 01`, `34x12 Los Simpson @La_Comunidad` and `Magi Sinbad no Bouken 12` show as episodes (check in **Settings → Parsing → Test a name**).

## After iteration 11 — Shared TMDB key

- [x] Release builds include arrgo's TMDB key (repository secret `TMDB_API_KEY` → BuildKit secret → `-X app.DefaultTMDBKey`); the user's key (Settings, then config) always wins; Settings → General shows the source (`TestTMDBKeyPrecedence`)

### How to test (TMDB key)

1. Without any key, `TMDB_API_KEY=<a key> make build` and run `bin/arrgo`: **Settings → General** says "Using arrgo's shared TMDB key" and **Movies → Add** finds titles.
2. Enter another key in **Settings → General**: it says "Using your own TMDB key"; tick **Remove the stored key**: back to the shared key.
3. In GitHub, add the secret `TMDB_API_KEY` and publish a release: the image works without a key.

## After iteration 11 — Sonarr and Radarr parsers

- [x] `internal/media/parse/arr`: Go port of Sonarr's and Radarr's title, quality, language and release group parsers, regexes copied verbatim and run with regexp2 (.NET dialect); upstream test cases ported (tv 869/893, movie all in scope, quality 696, language and group 804/806; the rest need code outside each package and are covered end to end)
- [x] Sonarr/Radarr title regexes stored as builtin parse rules (`engine` column, app migration 0010), listed and toggled in Settings → Parsing; admins can add rules in their syntax
- [x] Full parser: Sonarr/Radarr reading first, arrgo's rules where Sonarr only finds an absolute number or a season pack but the name says the season; quality/languages/group from upstream (`TestSonarrCorpusThroughFullParser`, `TestRadarrTitlesThroughFullParser`, `TestTVNames`)
- [x] Parsing in parallel in the indexer (one worker per CPU; about 1.4 ms per name single-threaded); leading `.*` patterns anchored like .NET does

### How to test (parsers)

1. **Settings → Parsing → Test a name** with `[HorribleSubs] Series Title! - 07 [720p]`, `Series.Title.S01E05E06.720p.HDTV`, `Show.2016.04.18.720p.HDTV`: the Rule column names a `sonarr …` rule. `Pelicula [Cap.102]` and `34x12 Los Simpson @La_Comunidad` use arrgo's rules.
2. A movie such as `Movie.Title.2010.EXTENDED.1080p.BluRay.x264-GRP`: Rule `radarr …`, group GRP, quality Bluray-1080p.
3. Open *Sonarr and Radarr rules*, disable one: the index is parsed again (log `parse rules`).

## After iteration 11 — Providers: metadata providers and local catalogs

- [x] Settings → Connectors with tabs Sources and Media providers
- [x] Local catalogs per provider (IMDb, TMDB, MusicBrainz, Open Library) on normal instances: enable, filters, disk estimates and free space, **Start first indexing** in the background, status refreshed every 5 s, automatic updates afterwards (`TestLocalCatalogFirstIndexing`)
- [x] Catalogs download everything by default (filters optional); IMDb import with bounded memory (episodes through the scratch table), TMDB seed resumes (`TestIMDbWholeCatalog`, `TestTMDBSeedResumes`)
- [x] TMDB key moved to Media providers; the shared key needs a local movies/TV catalog; the TMDB catalog needs the user's own key (`TestTMDBKeyPrecedence`)

- [x] Setup folder browser: **Browse** next to each library folder lists subfolders with item counts, `..` goes up, a click opens and picks a folder (`TestListFolders`, `TestSetupLoginHome`)

- [x] Setup step 3 *Local catalogs* (IMDb ticked by default, TMDB asks for the own key) starts their first indexing; the library scan of a kind waits for its catalog's first indexing, also the periodic scans (`TestSetupCatalogs`, `TestScanWaitsForCatalogs`)

- [x] Settings → Metadata providers: Metadata providers first (tiles with logo, green connected / amber "Click to connect", panel below with Connect in one step, Disconnect), Sources second (`TestLocalCatalogFirstIndexing`)
- [x] Postponed library scans run when the catalog's first indexing ends (`TestScanWaitsForCatalogs`)

- [x] Catalogs at start-up: `catalog.autostart` enables catalogs and installs their prebuilt database; a first indexing cut by a restart starts again (`TestCatalogAutostart`)

- [x] Prebuilt catalogs: `arrgo catalog build`, weekly workflow publishing to `catalog-<provider>` releases, download with hash checks and online restore into the open meta DB, fallback to indexing (`TestPackDownloadRestore`, `TestPrebuiltCatalog`)

- [x] Dev container `reload.sh` (`make reload`): restarts only what changed since the running build; static files served from `/src` need no restart; a failed build keeps the running arrgo (`TestStaticAssetsFromDevDir`)

- [x] Live metadata providers, keyless and connected from the first start (`catalog.live_providers`): search (TVmaze, AniList, Deezer, BookBrainz), enrich (ListenBrainz, Wikidata, Anime-Lists); local copies of TVmaze and AniList; tiles green / grey / red (`TestLiveProviders`, `TestLiveProvidersAutoconnect`, `TestAniListSource`, `TestChainRoutesKeyedIDs`, `TestChainLookupByPrefix`, `TestRefreshKey`). OMDb, Trakt, MyAnimeList, AniDB, Discogs, Last.fm, TheAudioDB, Google Books, Hardcover and Fanart.tv are written but not offered for now

- [x] Games: `core.KindGame`, platform registry, release parser (scene, repacks, GOG, No-Intro/Redump), handler (Platform/Title (Year), whole download, archives kept, empty files skipped), qualities with Verified by hash, Games profile, web section with platform picker and filter, requests with platform, Torznab console/PC search; providers Retro games catalog (libretro-database), Steam, Wikidata games (`TestGame`, `TestMatchByPlatform`, `TestPlanKeepsTheRelease`, `TestPlanVerified`, `TestParsePath`, `TestRetroGamesCatalog`, provider package tests)

### How to test (games)

1. Fresh `/config`: **Settings → Metadata providers** shows **Retro games** indexing, then "N titles"; **Steam** and **Wikidata (games)** green under Games.
2. **Games → Add**, search `Chrono Trigger` with Platform *Super Nintendo*: result from Retro games; add it: folder `Super Nintendo/Chrono Trigger (1995)`.
3. Search `Elden Ring` (any platform): results from Steam and Wikidata; add the Wikidata one choosing *PlayStation 5*.
4. With an indexer that has console/PC categories, **Search** on a game: releases for other platforms are rejected; a `…NSW-GROUP` release imports as Image, a GOG one as DRM-free.
5. Import a No-Intro ROM (`.sfc`, or a `.zip` with one ROM) for a Retro games entry: its quality is **Verified**.
6. Put `Super Nintendo/Super Mario World (1990)/Super Mario World (USA).sfc` in the games root and run a library scan: it is recognised with platform Super Nintendo.

### How to test (live providers)

1. Fresh `/config`: **Settings → Metadata providers** shows the catalogs grey and the live providers green. TVmaze and AniList say "copying…" and then "N titles local" (a few minutes; AniList up to 15).
2. **TV → Add**, search `tvmaze: Severance`: answered from the local copy; add it: its episodes come live.
3. Open **TVmaze** → **Turn off the local copy**: the same search now asks TVmaze live. **Keep a local copy** turns it back on.
4. Stop the network (or block api.tvmaze.com) and search `tvmaze: …` with the copy off: the tile turns red and its panel shows "Last call failed". A successful call turns it green again.
5. **Disconnect** a provider: its tile turns grey and searches with its prefix answer "not configured". With `ARRGO_CATALOG_LIVE_PROVIDERS=false` on a fresh `/config` they all start grey.

### How to test (media providers)

1. **Settings → Metadata providers**: free space shown; with no key, "No TMDB key in use".
2. Click the **IMDb** tile (amber, "Click to connect"), set 0 votes = everything (1000 for a quick test), **Connect**: the tile turns green; "Indexing since…", the number of titles grows; at the end "Indexed" and **Update now**. The TMDB box now says it uses the shared key (release builds).
3. **Movies → Add**: titles are found without a TMDB key of your own.
4. Enable **TMDB** without your own key and start it: refused, it asks for your own key.
5. Start-up: with a fresh `/config` and `ARRGO_CATALOG_AUTOSTART=musicbrainz`, the log shows "catalog enabled by catalog.autostart" and "prebuilt catalog download started"; the MusicBrainz tile is green and its panel shows the download. Restart arrgo in the middle: it starts again (log "catalog first indexing started at start-up").

## After iteration 11 — Identification

- [x] Subjects for indexed releases (index migration 0004, backfill of existing rows), `idents` and `ident_ids` (`TestSubject`, `TestIdentsLifecycle`, `TestBackfillSubjects`)
- [x] `internal/catalog/identify`: local catalogs for every title, live providers within `index.identify.live_per_minute`, movie → series fallback, retry after `retry_days`, live failures wait (`TestIndexedReleasesIdentified`, `TestLiveFailureWaits`, `TestCatalogsOnlyWithoutLive`)
- [x] Library items without provider ids identified: ids, overview, artwork, episodes; duplicates left alone (`TestLibraryItemsIdentified`)
- [x] Engine finds releases by provider ids (translated titles); newly identified releases search their monitored items; retention keeps them (`TestIdentifiedReleaseUnderAnotherTitle`, `TestPurgeKeepsIdentifiedReleases`)
- [x] Available page: *Identified as* column and filter, progress line (app `TestIndexedReleasesIdentified`)
- [x] Shared match rule `media.Identify` (scanner uses it); fix: local catalogs found no title with a colon (`TestLookupTitleWithColon`)
- [x] Docs (`docs/identification.md`, sources, library, configuration), README, DECISIONS

### How to test (identification)

1. `make up` with a local catalog that has data (IMDb or TMDB in **Settings → Metadata providers**) and a source with movies or series.
2. **Available**: the new *Identified as* column fills in within a minute or two (*Waiting* first); the line above the table shows "N identified (P%) as T titles · W titles waiting to be identified".
3. Click an identified title: it opens its page at the provider (TMDB, IMDb, TVmaze…). Filter *Identified as → Not identified* to see what nobody knows.
4. Add to the library a movie that your indexer has under a translated title (e.g. *Fight Club*, with releases named `El.Club.De.La.Lucha.1999…`): its **Interactive search** lists those releases.
5. Library item without ids: put `/data/media/movies/Heat (1995)/Heat.1995.1080p.BluRay.mkv` with no catalog indexed and scan (the item has no TMDB link); index a catalog that knows it: within half an hour (or after the next scan) the item gets its ids, overview and poster, and its history says *identified*.
6. `ARRGO_INDEX_IDENTIFY_LIVE_PER_MINUTE=0`: only the local catalogs are asked (no TMDB/MusicBrainz calls in the log).

## Review 2026-12-20

Full review against the owner's goals: `docs/dev/REVIEW.md` (findings and plan).

- [x] Quiet when idle (NAS): background work aligned to a two-hour cycle, sources every two hours, writes only on change (`docs/nas.md`)
- [x] Security fixes: host check without login, trusted proxies, local-only setup, login hardening, admin-only Newznab, mail/script/link/log fixes
- [x] Layout: one folder per concept (mechanical moves, see REVIEW plan 1)
- [x] Self-describing sources and download modules, listed once in `registry/plugins.go`
- [x] Site connector (declarative, changeable domain) and library connectors
- [x] YouTube source and downloader (yt-dlp); pending: whole-channel download without library items
- [x] Unified search: have / downloading / wanted / available / not available, one-click download or want (`internal/search`)
- [ ] Docs, README, DECISIONS

## Review 2026-12-22

Security and quality review of the whole code: `docs/dev/REVIEW.md` ("Review 2026-12-22"),
decisions in DECISIONS 2026-12-22.

- [x] Direct downloads stream (no 64 MiB cut, size checked, idle timeout), safe file names
- [x] API keys and bot tokens redacted from HTTP errors everywhere
- [x] Magnet hash from `xt` only; qBittorrent refs must be an info-hash
- [x] Sessions bound to the password (change ends other sessions; no id reuse), password change throttled
- [x] Open-access API refuses cross-site writes; setup checks the host; body limit and server timeouts
- [x] Panics recovered in background loops and source polls; `Tx` always rolls back; Retry-After clamped
- [x] DB files 0600, imports skip symlinks, LIKE escaped, htmx checksum, workflow injection, circl/x/net
- [ ] Open items listed in REVIEW (SSRF guard, index/prebuilt pack trust, shared HTTP helper, dead code)

## Download sources 2026-12-22

Settings reorganised (DECISIONS 2026-12-22 "Download sources and several Telegram accounts").

- [x] Providers renamed Metadata providers; Sources and Telegram joined as Download sources
- [x] Tiles with logos per kind, a page per kind with its notes, sources and add button
- [x] Several Telegram accounts (table, sessions, per-account peers, merged updates); old account adopted
- [x] Telegram page: accounts and channels tables, a channel needs an account, account login per account
- [x] Tests: migration, accounts picker, adoption, pages, end-to-end login and channel
- [x] Settings icons in the section pills and the settings index; compact provider and source tiles
- [x] Add every indexer of Jackett as Torznab indexers or RSS feeds (`TestJackettImport`, `TestJackettIndexers`)
- [x] Available: one line per series that opens its releases; library in green; Library filter (`TestBrowseGroups`, `TestAvailableGroupsAndLibrary`)
- [x] Home "Indexing" section fed again (lost in 922a21f), now with library scans and probes (`Scanner.Active`) and the load pause (`TestHomeShowsIndexing`, `TestScanActivityAndPause`)
- [x] Machine load: `kit/load.Guard` pauses background work on CPU/IO/memory pressure; catalogs index one at a time; ffprobe and yt-dlp at nice 10 + idle I/O; name parsing on CPUs − 1 (`load` tests, `TestCatalogsIndexOneAtATime`)
- [x] Jackett only per indexer: the `all` address is refused, the import disables an existing one; Disable/Enable in the source tables (`TestJackettImport`)
- [x] Movie release dates by country in the calendar: library language's country by default, more in Settings → General, flags with several (`TestReleaseDatesByCountry`, `TestReleaseDates`)
- [x] Calendar releases not in the library (TMDB discover), dimmed with + Add, library filter, settings (`TestCalendarReleases`)
- [x] Calendar releases only of the chosen countries (series by origin), saved as they come (`TestCalendarReleases`, `TestCalendarCountriesKept`)
- [x] Update button on the calendar and the home page: the period shown, without cache, with its progress on the home page (`TestReleaseDatesByCountry`)
- [x] Debug mode off: the catalogs it cut are indexed again from scratch; their tiles say "(debug mode)" (`TestDebugModeStopsCatalogs`)
- [x] Faster home page: running catalogs only (`CatalogActivity`), cached title counts, calendar episodes in one query (`TestEpisodesAiring`)
- [x] qBittorrent 5 login (204 No Content) accepted; 403 explained as a ban (`TestLoginQbittorrent5`)
- [x] Add every indexer of Prowlarr, as in Prowlarr (Torznab/Newznab, enabled state) or as RSS feeds (`TestProwlarrImport`, `TestProwlarrIndexers`)
- [x] Local catalog backups: back up / restore in Settings → Backups, weekly automatic option, restore updates from the backup's sync state; damaged catalog moved aside and restored at start-up (`TestCatalogBackupRestore`)
- [x] Catalogs as pure metadata: import never changes settings, plain `meta-<provider>.db` files importable (provider stamped and checked), `catalog.dir` for a volume of their own (`TestCatalogBackupRestore`, `TestCatalogDirApart`)
- [x] Catalog backups in the owner's private GitHub repository as release assets: weekly upload after updates (draft → publish → older deleted, resumable, retries), import from Settings → Backups or the new optional setup step 3 (`TestCatalogGitHub`, `TestReleaseAssets`, `TestParseRepo`)
- [x] A failed import from GitHub of a catalog that is on and never indexed indexes it from the provider instead (`TestCatalogGitHubImportFails`)
- [x] Naming patterns per kind with variables, validation and a live preview in setup step 5 and Settings → Root folders; scans read custom layouts; releases in the library language first; the item folder made before the download; non-seeding downloads removed after import (`TestNamingPatterns`, `TestPatternLanguageAndMove`, `TestFolderFailsBeforeDownload`, `TestScanByPattern`, `TestLanguageFirst`, `internal/media/naming`)
- [x] Calendar type filter (All / Cinemas / Digital / DVD / Blu-ray / Episodes, `type=` also in the API and iCal feed); calendar flags no longer squeezed into the designer's 24×16 image frame (`TestReleaseDatesByCountry`)
- [x] Library scan review: unmounted/unreachable root refused, unreadable folders and broken links left as they were, symbolic links followed (root too), files per kind (games, `.webm`, no samples), matched files keep their item when changed or back, moves across partial scans, scan/import race, upgrades keep extras (`TestScanUnmountedRoot`, `TestScanUnreadableFolder`, `TestScanFollowsLinks`, `TestScanKeepsItems`, `TestScanFilesOfTheKind`, `TestUpgradeRecyclesOldFile`, `TestIsExtra`)
- [x] Minimum seeding per torrent source (`seed_days` on Torznab, RSS and site sources, and in the Jackett/Prowlarr imports): qBittorrent seeding time limit without ratio, no removal before it after import, failure or cancel (`seed_holds`, migration 0014) (`TestMinimumSeedingOfTheSource`, `TestMinimumSeeding`, `TestDownloadSourcesPages`, `TestProwlarrImport`)
- [x] TMDB catalog indexing in parallel: 16 requests at a time, 36 a second (10% below TMDB's ~40/s), a 429 pauses them all, kept connections (`TestTMDBFetchParallel`, `TestTMDBRateBelowTheLimit`, `TestTMDBSeedResumes`)
- [x] Every provider 10% below its published limit (`catalog.Below`): TVmaze 1.8/s, AniList 90% of its announced `X-RateLimit-Limit`, Open Library 0.9/s (was 5/s), MusicBrainz 0.9/s; a 429 pauses every call of the client; TVmaze/AniList pages 3 at a time in order with a bounded look-ahead, Open Library changes 3 at a time, libretro DATs 4 at a time (`TestBelow`, `TestGetterSharedPause`, `TestGetterFollowsAnnouncedLimit`, `TestPagesParallel`, `TestEachParallel`, `TestLimitBelowOpenLibrary`)
- [x] Deployment bundle per published image (`deploy/bundle.sh`, `make bundle`): `arrgo-deploy-<version>.tar.gz` attached to every release, artifact of every dev image run; `deploy/docker-compose.prod.yml` starts with defaults (no undefined `qbittorrent` dependency), `deploy/env.example`; `make check` builds a test bundle (checked by hand: the bundle with `:dev` started with `docker compose up -d`, health 200, setup reached, state written as `PUID:PGID`)
- [x] Telegram flow review fixes: split releases held until complete (newest part under 10 min, or the page ended on it), nameless videos named from their MIME type, videos cut in byte pieces joined, resume from a sidecar mark of the complete start (no holes from out-of-order blocks; offsets rounded to 512 KB), transient download errors retried with backoff and shown (`Progress.Waiting`, not a stall), two downloads at a time, progress no longer counts the offset twice, update state after reconnect; imports failing on this machine (disk, permissions, unmounted or empty root) kept and retried every 30 min without blocklist; upgrades recycle the old file after the new one is placed (staged as `.arrgo-new`); names capped at 110 bytes; index purge through temporary tables (`TestSplitReleaseWaitsForItsParts`, `TestSplitReleaseAcrossPages`, `TestNamelessVideoKeepsItsExtension`, `TestTransientErrorsAreRetried`, `TestResumeFromTheCompletePart`, `TestDownloadsQueue`, `TestMarkWriterCoversOnlyTheCompleteStart`, `TestByteSplitVideoIsJoined`, `TestImportRetriesWhenTheRootIsGone`, `TestFailedUpgradeKeepsTheOldFile`, `TestWaitingDownloadIsNotStalled`, `TestLongNamesFit`, `TestPurgeLargeLibrary`)
- [x] Security review fixes: setup code for clients behind an untrusted proxy or outside the LAN, open access only from the LAN reached directly, per-username login limit, admin-only large pack uploads, CSP without inline scripts or eval (htmx allowEval off) and HSTS with secure cookies, links from remote sources into the LAN dropped, direct downloads capped, prebuilt reads bounded, admin-only health over SSE and session recheck on ping, optional token revocation on password change, non-root image, iCal `\r` escaped, actions pinned by SHA (`TestSetupThroughAProxyNeedsTheCode`, `TestOpenAccessOnlyFromTheLocalNetwork`, `TestLoginLimitPerUser`, `TestLargeUploadOnlyForAdmins`, `TestContentSecurityPolicy`, `TestLinkOK`, `TestSafeLinks`, `TestDownloadLimit`, `TestSSEFollowsTheRole`, `TestPasswordChangeRevokesTokens`, `TestICSEscape`)
- [x] Usability for novices: Getting started on the home page, Fix it links on health problems, plainer wording, confirmations on every delete, guiding empty states, plain-sentence queue with Details, Advanced/More options folding in forms, menu without kinds lacking a folder and wrapping on phones, Settings in the user menu, debug mode out of the setup (`TestGettingStarted`, `TestHomeCalendarAndQueue`)

### How to test (download sources)

1. Settings → Download sources: seven tiles; open Telegram → **+ Add channel** is greyed out.
2. **+ Add account** with the application and phone, enter the code (and the two-step password).
3. **+ Add channel**: choose the account, paste the channel; the channels table shows the account.
4. Add a second account and try to delete the first one: refused while it reads channels.
5. Torznab page → **Add every indexer of Prowlarr**: `http://prowlarr:9696` and its API key, *As in
   Prowlarr* → torrent indexers appear on the Torznab page, usenet ones on the Newznab page, the ones
   disabled in Prowlarr disabled. Run it again: "already added". Then with *RSS feed* on the RSS page.
6. qBittorrent 5: Settings → Download clients → qBittorrent → **Test** with the right password passes.
7. Catalog backups: with a catalog indexed, Settings → Backups → **Back up now** (progress on the
   home page), then **Import**: same titles, settings untouched, and the update that follows does
   not download the dump again. Copy a `meta-<provider>.db` from another installation into the
   provider's folder shown there: it is listed and imports; one of another provider is refused. Stop arrgo, overwrite `/config/meta/meta-<provider>.db` with garbage, start it: it starts,
   the file is kept as `.broken-…` and the backup is restored.
8. Catalogs on GitHub: create the private repository and the fine-grained token as in
   `docs/backups.md`; Settings → Backups → **Connect** (try a public repository first: refused).
   **Upload now** on an indexed catalog: a draft release appears in GitHub, then it is published.
   Upload again after a new backup: the older release and its tag are gone. On a new installation
   (empty `/config`), setup step 3 → **Connect** → **Import and continue**: the catalog arrives
   without downloading the provider's dump, and step 4 shows it ticked and already indexed.
9. Calendar: with two countries in Settings → General, each date has an unframed flag; **Cinemas**,
   **Digital**, **DVD / Blu-ray** and **Episodes** show only that kind, kept when switching Month /
   Agenda, the month and All releases / My library.
10. Naming: Settings → Root folders → *Folder and file names*: type `{year}/{title}` for movies and
    watch the preview; try `{year}` (refused). Save, add a movie and search it: the year folder
    appears before the download ends, the file lands as `2024/Title.mkv`. With the library language
    Spanish, a `SPANISH` 720p release is picked over an English 1080p one. A direct-link download is
    gone from `/data/downloads` after the import.
11. Library scan: with movies recorded, unmount (or rename) the root folder and press **Scan all
    root folders**: the scan fails saying the disk may not be mounted, and nothing appears under
    *gone from disk*. Mount it again: the next scan reports everything unchanged. Assign an
    unmapped file by hand, touch it (`touch file.mkv`) and scan: it stays assigned.
12. Minimum seeding: set **Minimum seeding (days)** to 1 on a Torznab source and grab a release from
    it: in qBittorrent the torrent has a seeding time limit of 1440 minutes and no ratio limit.
    Pause it there once it has finished: arrgo does not remove it until a day of seeding has passed.

## Status

All 12 iterations are done, plus the work above. Open points for the user:

- Manual tests need real credentials: TMDB key, Jellyfin API key, Telegram api_id/api_hash and account, Plex token (optional).
