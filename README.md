# arrgo

A single Go binary web app that replaces Sonarr, Radarr, Lidarr, Readarr, Prowlarr and Unpackerr,
with Telegram as a native source.

> Built on `feature/base`. Design: [`docs/dev/DESIGN.md`](docs/dev/DESIGN.md).
> User documentation: [`docs/`](docs/README.md).

## Features

Only features that work today are listed here.

### Web and users
- Search in one step, in the library language (English when a title has no translation), the exact title first, a trailing year taken as the year, small posters: the header search resolves the words in the content databases of every kind and tells, for each title, whether it is **in the library** (open it), **downloading**, **wanted**, **available** in the sources (number of releases, best quality, sources: download it with one click) or **in no source yet** (want it: downloaded as soon as a source has it); users request instead. Live results while typing, grouped by kind (movies, series, music, books, games), each group shown as soon as its providers answer; keyboard navigation, `/` to focus.
- Home page: a highlighted warning at the top while no download source is enabled (none added, or all disabled), with a button to Settings → Download sources for the administrator; a **Getting started** list for the administrator until arrgo can download (folders, a source, a download client unless Telegram or YouTube, a first title; Jellyfin/Plex optional), each step with its button; health problems with a **Fix it** link; library counters, what is being indexed, health problems (only when there are any), this month's calendar with the same views and filters as the Calendar page (month or agenda, all releases or the library, type of release; reloaded in place and kept across the home page's refreshes) and, under it at full width, the download queue with each item's state and progress (refreshed every 5 s).
- Every button shows it was pressed and a spinner until its answer arrives (forms, htmx requests, button links), and takes no second click meanwhile.
- Available: identified releases by name in the library language with a small poster, the name opening the title's page in arrgo (its library page, or its add page as the *arr apps do); episodes as `S05E01 · Gala 1` (the library's episode title, else the one in the release name); the raw name on hover.
- Names from channels and Spanish trackers: squashed names (`ElCastillo1x64KUHD`), the year after the tags, uploaders' signatures, two titles (`Animales (Animals)`), bare titles (`El Arca`) and `4K` are read; the alternative titles, the sequel number written the other way and, in a non-English library, a name holding two titles side by side are tried when identifying. The IMDb catalog adds the titles in the library language (title.akas), and TMDB is asked in it.
- Per-source language ("Language of its releases"): applied to the releases whose names do not say theirs; changing it parses the source's items again.
- Add pages: the search works as the header search does, as you type, filtered to the page's kind (Options… opens the full add form of a result).
- Library scans can explore only the first N new or changed items (the rest at the next scan); they hand on their changes every 100 items, survive a file that cannot be recorded, and read each series' episodes once.
- Add pages: one Destination (root folder and folder as one path, named by the kind's naming pattern by default) with a browser over the kind's root folders; an existing folder is read (its files, title, year, quality, ids from its tag or .nfo, filling the hand form) and imported before any search.
- Media servers page: a tile with the logo of each server (Jellyfin, Emby, Plex, Kodi), green when connected, the logo in the list and the form.
- Settings sections: General groups Quality profiles, Import lists, Exclusions, Parsing and Users under a tab bar of its own.
- Designed interface: header with the search, main menu, light/dark/system theme, poster grids or lists, month calendar, mobile layout.
- Home page progress of the work in the background ("Working on…"), each catalog with what it is doing (indexing, updating, importing, backing up, uploading to GitHub) and, for providers that do not say their size, the titles read so far and the pace, also those waiting their turn, with a **Skip** button for administrators on an indexing or update (also in the catalog's panel; a skipped first indexing is not restarted by itself, a skipped update waits for the next interval): library folders being scanned and probed (files done of the total), sources being read (Load all with the releases read so far) and local catalogs: a bar for the catalog indexing now with the share done and left, the current step and an estimate of the time left (live while the tab is visible), and the ones waiting their turn in a single *Next:* line under it, in the order they will run; catalogs whose size the provider does not tell show the titles read. It says when the work is paused because the machine is busy.
- Machine load control: catalogs index one at a time, and the background work (indexing, scans, probes, identification) pauses while the machine is short of CPU, disk or memory; helper programs run at low priority.
- Debug mode (Settings → General): each local catalog and each source indexes only 20 items, to try arrgo in minutes; turning it off indexes the cut catalogs again in full.
- First-run setup: access (login with a single administrator, or open access without login), library language, the local catalogs to download (their first indexing starts at once), and the folders of the existing library (typed or picked with a folder browser), scanned once the catalogs of their kind are indexed. Access can be switched later in Settings → General → Users. The setup opens directly from the local network; from outside or behind an untrusted reverse proxy it asks for the setup code written in the log. Open access answers only the local network.
- Library language: titles and overviews from TMDB translations; folders and files forced to that language for existing and new items, or only for new ones (Settings → General; the setup offers only new ones for now, renaming existing items is shown as coming soon). Releases named in that language match too.
- Login/logout with server-side sessions stored in SQLite, CSRF protection on every form, a Content-Security-Policy without inline scripts or eval, HSTS behind HTTPS.
- Roles `admin`, `user` and `viewer`.
- Simple wording for people new to the *arr apps: "Keep looking for it", "Choose a copy myself", "Read full history", "Torrent sites (through Prowlarr or Jackett)"; every delete asks first and says what it does to your files; empty pages say what to do next; the queue tells in a sentence what is happening (release name, quality and client under **Details**); forms fold the fields whose defaults work under **Advanced** (qBittorrent category, save path, seeding limits, path mappings, intervals) and **Add movie** folds folder, quality and episode choices under **More options**; the menu hides kinds without a library folder, wraps on phones, and Settings is also in the user menu.
- Per-user API tokens (`X-Api-Key`), stored hashed, managed from the Account page.
- User management for admins (create, role, disable, reset password, delete; the last admin is protected).
- Login limiter per address and per username with `Retry-After`; a password change can revoke the user's API tokens.
- Live updates over Server-Sent Events (`/events`); health events for admins only, streams end when their session does.
- User requests with admin approval (or auto-approve per user), availability tracking and notifications.
- REST API for profiles, root folders, users, library items, lookup, search, queue, wanted, history and blocklist.

### Library
- Movies: add from TMDB search (or by hand without a TMDB key), monitored flag, quality profile, minimum availability.
- Music: albums from MusicBrainz (artist, year, track count), tracks imported into `Artist/Album (Year)`, multi-disc aware.
- Books: works from Open Library (author, year, ISBN, cover), best format imported into `Author/Title (Year)`.
- TV: series with seasons and episodes from TMDB, monitoring options (all, future, missing, first or last season, none), per episode and per season monitoring, standard, daily and anime series, season packs imported per episode, multi-episode files, daily refresh of new episodes.
- Library pages per kind with filters (missing, downloaded, unmonitored), item page with files, downloads and history.
- Folder and file names per kind from a pattern with variables (`{year}/{title}`, `{title}/Season {season}/{episode:00} - {episode_title}`, `{author}/{series}/{title}`…), set in the setup and in Settings → Root folders with the list of variables and a live preview of where a new item goes; by default `Title (Year) {tmdb-ID}/Title (Year) [Quality].ext` for movies and `Title (Year)/Season 01/Title - S01E01 - Episode title.ext` for series. Scans read libraries laid out by the pattern.
- Incremental library scan (start-up, interval, optional fsnotify watch): imports an existing library, detects moved and deleted files, never touches files; follows symbolic links, refuses an unmounted or unreachable root folder instead of marking everything gone, leaves unreadable folders as they were and keeps the item of a file that changes, comes back or was assigned by hand. Upgrades leave a movie's extras (trailers, featurettes) in place.
- Views of what you have, what is missing, what is upgradable and unmapped files; assign unmapped files by hand.
- Manual import from any folder and **Organize** (rename to the naming scheme with a preview).

### Sources
- Every indexer of Jackett at once: its address and API key, then one Torznab indexer (read and searched) or one RSS feed (new releases only) per configured indexer; already added indexers are skipped, so it can be run again. Jackett's single "all" address is refused; an existing one is disabled by the import.
- Every indexer of Prowlarr at once: as it is in Prowlarr (torrent indexers as Torznab, usenet ones as Newznab, disabled ones disabled) or as RSS feeds; each is then edited, disabled or deleted on its own.
- Enable or disable any download source from its table, without opening it.
- Torznab (Jackett, Prowlarr) and Newznab indexers, generic RSS feeds.
- Web sites read with CSS selectors (custom connectors without code): latest releases, search, release pages, Load all; the site's address is one field, so a site that moves is fixed by changing it.
- Digital libraries searched on demand for wanted books, best format first: Project Gutenberg and Internet Archive, each a connector written for its API; the address can point at a mirror.
- YouTube channels and playlists (newest videos every cycle, the whole channel with Load all) and YouTube searches, with yt-dlp.
- Telegram channels, public and private (invite links), read with Telegram user accounts over MTProto: several accounts, each with its own session and application; login from the web (application and phone, then code and two-step password); each channel read and downloaded with the account it names; full history then push updates (also after a restart), split releases grouped even when a poll lands between their parts, nameless videos named after their type, FloodWait honoured.
- Per-source pollers with cursor, deduplication, exponential back-off and `Retry-After`, catch-up on start; read every two hours by default, all at the same moment.
- Local index (`index.db`) with full-text search; active searches by IMDb/TMDB id when the indexer supports them.
- Identification of every indexed release in the metadata providers (kind, title, year, provider ids): local catalogs first, live providers a few a minute, one lookup per title; releases under translated or alternative titles are found by the library item they are; the Available page shows and filters it; library items found without provider ids get them later.
- Requests with a Chrome TLS fingerprint (tls-client); Cloudflare challenges and captchas solved through trawl with the clearance cookies reused per domain.

### Downloads
- qBittorrent: magnets and `.torrent` links (fetched by arrgo), category, save path, seeding limits, remote path mapping, removal after seeding.
- Minimum seeding per torrent source (private trackers' hit-and-run rules, also asked once in the Jackett and Prowlarr imports): qBittorrent seeds that long, and nothing removes the torrent sooner, failed or cancelled downloads included.
- Live queue, wanted list, search all, cancel with optional blocklist.
- Stalled and failed download detection; failures blocklist the release and grab the next candidate.
- SABnzbd and NZBGet for usenet (NZBs fetched by arrgo and uploaded).
- Direct HTTP downloads with resume.
- YouTube videos (and other sites yt-dlp supports) with yt-dlp, best video and audio merged, resumable; a newer yt-dlp in `/config/tools` takes precedence.
- Native Telegram downloads (multi-part, resumable from the last complete block, two at a time); network, disk and Telegram errors are retried with a growing pause and shown in the queue, never blocklisted or deleted.

### Post-processing
- Verify → unpack (rar, multi-volume rar, 7z, zip, iso, tar with xtractr; zip-slip, bomb and executable protection; archive passwords) → import: hardlink on the same filesystem (copy otherwise), rename by the kind's pattern, videos cut in pieces (`.mkv.001`) joined; upgrades move the old file to `/data/.recycle` once the new one is in place; names longer than 110 bytes shortened; an import failing on this machine (disk full, permissions, root folder not mounted) keeps the download and is retried every 30 minutes instead of blocklisting; the item's folder is created before the download starts (a folder that cannot be made stops it); downloads nothing seeds (direct, YouTube, Telegram) are deleted once imported.
- Releases in the library language rank above any quality (multi-language next), unless the profile names its own languages; an upgrade must be in a preferred language.
- Release and file name parser for movies and TV (title, year, `SxxEyy`, `1x02`, `Cap.102`, "Season 1 Episode 2" in several languages, multi-episode, season packs, air dates, "Part 2 of 6", anime absolute numbers, quality, codec, language, group, PROPER/REPACK). Files inside downloaded packs take the season and title from their folders ("Show.S02/E05.mkv").
- Sonarr's and Radarr's parsers ported to Go with all their regular expressions (title, season/episode, absolute and daily numbering, quality, languages, release group), passing their upstream test suites; combined with arrgo's own rules for Spanish trackers and Telegram uploads.
- Parser rules are regular expressions stored in the database (arrgo's, Sonarr's and Radarr's): **Settings → General → Parsing** tests a name, disables builtin rules and adds your own (checked against an example); the index is parsed again after each change.
- ffprobe verification of the real resolution: lying releases are recorded with their real quality and blocklisted.

### Quality
- Quality profiles with min, max, cutoff and the upgrade rule, size limits per quality, delay and tie-break preferences, editable from Settings.
- Root folders per media kind with free space, editable from Settings.
- Default profiles and root folders on first start (or seeded from `config.yaml`).

### Extras
- Tags with library filters; recycle bin with retention.
- Import lists (TMDB lists, TMDB popular, plain id lists) and an exclusion list.
- Calendar page and iCal feed of air and release dates.
- Movie release dates by country (cinemas, digital, DVD / Blu-ray, from TMDB): the country of the library language by default, more countries in Settings → General, each date with its flag when there are several.
- Calendar releases not in the library: popular movies (cinemas, digital, DVD / Blu-ray in your countries) and series episodes from TMDB, dimmed with + Add, "All releases / My library" filter and a type filter (cinemas, digital, DVD / Blu-ray, episodes); movies, series and minimum popularity in Settings → General.
- Update button on the calendar and the home page: asks TMDB again, without cache, for the releases and dates of the month shown; the home page shows the update while it runs.
- Prebuilt MusicBrainz and Open Library catalogs, rebuilt weekly by a workflow and published as release assets: downloaded, checked and installed in minutes instead of hours of indexing.
- Catalogs at start-up: `catalog.autostart` (`ARRGO_CATALOG_AUTOSTART`) enables catalogs without the web and installs their prebuilt database; a first indexing cut by a restart starts again by itself.
- Settings → Metadata providers and Settings → Download sources, each a section of its own. Download sources: a tile with the logo of each kind (Torznab, Newznab, RSS feed, Telegram, YouTube, web site, digital library; green, red when one fails, grey when unused) and every source in one table; each kind has a page with what it is, what it still needs (a download client), its sources and its add button; Telegram's page lists the accounts and the channels in two tables (the channels with their account), and a channel can only be added once an account exists. One tile per metadata provider (green when connected, amber with "Click to connect" when not) opening a panel that connects it in one step. Local catalogs of IMDb, TMDB, MusicBrainz and Open Library downloaded on demand (first indexing in the background, then kept up to date), with disk estimates and free space. The TMDB catalog asks again a title whose request times out or gets a server error (4 retries with backoff) and skips it if it keeps failing, instead of failing the whole run; it stops only when TMDB fails for 50 titles in a row or refuses the key.
- Live metadata providers in the same tab, all keyless and connected from the first start: search providers used when the catalogs and TMDB find nothing, or searched directly with `name: title` (TVmaze, AniList, Deezer, BookBrainz); enrichers that add popularity and missing ids (ListenBrainz, Wikidata, Anime-Lists). TVmaze and AniList can keep a local copy of their whole catalogue (turned on in their panel), then refreshed by itself. Tiles are green when connected, grey when not, red when the last run or call failed.
- Games: a library section for about 50 platforms (PC, consoles old and new, handhelds, arcade, home computers), one game per platform in `Platform/Title (Year)`. Providers: a local Retro games catalog from libretro-database (No-Intro, Redump, FBNeo), Steam and Wikidata, all keyless. Scene, repack, GOG and No-Intro/Redump names parsed; indexers searched in the console and PC categories; qualities Rip, Repack, Scene, Image, DRM-free and Verified (hash matching a known dump). See [games](docs/games.md).
- Available page: a series with several releases is one line that opens its releases (grouped by the identified series); what the library has is green (a file on disk, or the series in the library) and a Library filter keeps or leaves out the titles of the library. Everything the sources have indexed, with **Download** (this release; its title is added to the library when needed) and **Whole series** (every season monitored and searched) for identified releases, with filters in the column headers (title, type, quality, video, audio, language, subtitles, source, library) and episode titles for series in the library.
- Load all: read the whole existing content of a Telegram channel or an indexer, resumable and rate-limit aware.
- Kodi `.nfo` files on import (optional).
- Own Newznab/Torznab API over arrgo's index for other tools.
- Remote path mapping per download client and media server; seeding limits with removal.

### Decisions
- Decider: quality inside the profile, upgrades until the cutoff, size limits, blocked words, blocklist, delay before grabbing below the cutoff, tie-break by language, codec, group and seeders.
- Interactive search showing accepted and rejected releases with the reason, manual grab.
- RSS sync (new items are matched against wanted items at once) and periodic backlog search.

### Integrations
- Media servers: Jellyfin, Emby, Plex and Kodi, partial rescan of the imported folder, path mapping, grouped notifications.
- Notifications per event (grab, import, upgrade, failure, health): Telegram bot, Discord, ntfy, Gotify, email, webhook, script.
- Health checks (folders, clients, sources, media servers, metadata, ffprobe, solver, backups, disk) with notifications.
- Settings pages with a **Test** button for sources, download clients, media servers and notifiers.

### Storage
- Quiet when idle, for NAS use: all background work aligned to one two-hour cycle (sources read every two hours by default), download tracking only while something downloads, no writes when a read brings nothing new, no Docker healthcheck. See [Running on a NAS](docs/nas.md).
- SQLite only (app, index, cache) with embedded migrations, WAL and a single writer.
- Daily hot backup of `app.db` with retention, manual backup and download from Settings → Backups. The page has a card per indexed catalog: its backups on this server and in GitHub, each marked current or older than the catalog, with Import, Back up now and an upload button that says what it does (Upload now / Back up and upload / Upload after this backup); catalogs never indexed get no buttons.
- Local catalogs kept apart from the app: metadata only, in their own folder (`catalog.dir`, can be a volume of its own). Back up each catalog now or weekly after its updates (compressed, with checksums, to a folder that can be on another disk); import a backup or a plain `meta-<provider>.db` from elsewhere without touching any setting, and an enabled catalog updates from the time of the backup instead of downloading it again. A catalog database that does not open is moved aside at start-up and its newest backup restored, instead of keeping arrgo from starting.
- Catalog backups in your own private GitHub repository, as release assets (free, no total quota): uploaded with Upload now (draft first, published once complete, a cut upload goes on from the parts already sent, only the newest kept), with a fine-grained token limited to that repository. A new installation imports them in the setup (optional step; the imported catalogs are turned on and used as they are, with no indexing after the import; the following steps show a live progress bar for each catalog at work) or in Settings → Backups.
- Catalogs from GitHub: while a repository is connected, arrgo never indexes a catalog nor updates it from a provider (not by hand, in the setup, after a failed import or in debug mode); every night (05:00 local by default, set in Settings → Backups) it only downloads: the worker's changes of IMDb and TMDB and the newer backups of the others. A catalog the repository lacks is left as it is (its card says so) until the catalogs workflow adds it; disconnecting the repository goes back to indexing from the providers.
- Catalog worker: a daily GitHub Actions workflow in your private catalogs repository (`deploy/github/arrgo-catalog-worker.yml`, `arrgo catalog worker`) keeps every catalog there. IMDb and TMDB are synced from the newest full backup and their changes since it published (`arrgo-delta-<provider>`), plus a new full backup weekly; MusicBrainz, Open Library, TVmaze, AniList and retro games get a new full backup weekly; a catalog missing from the repository is indexed from scratch and published (all but TMDB, uploaded once from arrgo). arrgo applies only the changes every night (or at once with Save and update now), downloading a full backup only when it is behind. See [catalog worker](docs/catalog-worker.md).

### Sharing
- Metanode mode: one instance mirrors TMDB (daily ID exports, details, `/changes`), MusicBrainz (JSON dumps), Open Library (monthly dumps + recent changes) and/or IMDb (TSV datasets with TMDB ids from Wikidata), and publishes signed full and delta metadata packs (changes and removals only); friends subscribe to one feed URL and resolve movies, series, albums and books locally, without API keys.
- Local metadata answers cross ids (`imdb:tt…` in the TMDB mirror, `tmdb:…` in the IMDb mirror) and `Artist - Album` / `Author - Title` searches.
- Signed index packs (`tar.zst`, ed25519) of Telegram channels: full or delta export, posting to the channel with `#arrgo-index`, import by upload, URL or channel detection; trust on first use per publisher, impersonation refused, MTProto sampling before merging, cursor jump.

### Distribution

- Release images include arrgo's own TMDB key, used with a local movies/TV catalog; your own key always takes precedence.
- Multi-arch Docker image (amd64, arm64) published to `ghcr.io/macklus/arrgo` on every GitHub release (version, minor, major and `latest` tags), after `make check`; each release also carries `arrgo-deploy-<version>.tar.gz` (compose pinned to that version, `.env`, folders) so a server only runs `docker compose up -d`, nothing is compiled there (development builds keep it as a workflow artifact).
- Development images from unstable branches tagged `dev` and `dev-<commit>` (never a version number or `latest`), built by hand from any branch.

### Configuration
- `config.yaml` with `ARRGO_*` environment overrides for every scalar key.

## Roadmap

- Login through a reverse-proxy header (Authelia/Authentik).

Scope in [`docs/dev/DESIGN.md`](docs/dev/DESIGN.md).

## Quick start (local testing)

Requirements: Docker with Compose v2 and make.

```sh
make up      # starts arrgo, trawl, qBittorrent, Jackett and Jellyfin and opens a shell in arrgo
             # arrgo is already running: http://localhost:7890 → the setup (access, library folders)
# inside the shell:
reload.sh    # apply changes: CSS/JS need only a browser refresh, views and code are rebuilt and
             # arrgo restarts if the build succeeds (`make logs` on the host follows its log)
exit         # leaving the shell stops everything
make clean   # removes volumes, local images and build artifacts
```

Ports (localhost only): arrgo 7890, qBittorrent 8080, Jackett 9117, Jellyfin 8096, trawl 8191.

Installation for real use: [`docs/getting-started.md`](docs/getting-started.md). Changes per version: [`CHANGELOG.md`](CHANGELOG.md).

## Developing with Claude Code

Full brief in [`docs/dev/BRIEF.md`](docs/dev/BRIEF.md); rules in [`CLAUDE.md`](CLAUDE.md);
permissions in `.claude/settings.json`. Developer guide: [`docs/development.md`](docs/development.md).

## License

GPL-3.0, see [LICENSE](LICENSE). The release-name parsers in `internal/media/parse/arr` are a port of
[Sonarr](https://github.com/Sonarr/Sonarr) and [Radarr](https://github.com/Radarr/Radarr) (GPL-3.0,
© Team Sonarr / Team Radarr); each file names its upstream source and commit.
