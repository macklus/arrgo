# Changelog

All notable changes to arrgo are listed here. Versions follow [semantic versioning](https://semver.org/).

## [0.1.0] — 2026-12-27

First public version. arrgo is a single program that replaces Sonarr, Radarr, Lidarr, Readarr
and Prowlarr: it finds movies, series, music, books and games in your indexers, Telegram
channels and other sources, downloads them and puts them in your library, named and ready for
Jellyfin, Emby, Plex or Kodi.

### Installing

- Multi-arch Docker image (`linux/amd64`, `linux/arm64`): `ghcr.io/macklus/arrgo:0.1.0`.
- Deployment bundle `arrgo-deploy-0.1.0.tar.gz` attached to the release: compose file pinned to
  this version, `.env` and folders. Extract it and run `docker compose up -d`; nothing is
  compiled on your machine.
- The image runs as `1000:1000` (or the `PUID:PGID` of the bundle's `.env`); the folders for the
  state and the media must belong to that user.

### First run

- Setup in a few steps: access (a login with one administrator, or no login on a trusted
  network), library language, local catalogs and the folders of your existing library, with a
  folder browser and the folder and file name patterns.
- The setup opens directly from your local network; from outside, or behind a reverse proxy that
  is not trusted, it asks for the setup code written in the log.
- The home page guides the administrator until arrgo can download: library folders, where
  downloads come from, the program that downloads, Jellyfin or Plex, and the first title.

### Library

- Movies, series (seasons and episodes; standard, daily and anime), music albums, books and games
  for about 50 platforms.
- Folder and file names per kind from a pattern with variables and a live preview; defaults
  `Title (Year) {tmdb-ID}/Title (Year) [Quality]` for movies and
  `Title (Year)/Season 01/Title - S01E01 - Episode title` for series.
- Library scan that imports an existing library and detects moved and deleted files without ever
  touching them; it refuses a disk that is not mounted, follows symbolic links and keeps the item
  of a file that changes or comes back.
- Missing, downloaded, upgradable and unmapped views; assign files by hand; manual import from
  any folder; **Organize** renames to the pattern with a preview.
- Calendar with air and release dates (cinemas, digital, DVD / Blu-ray) per country, releases not
  yet in the library, and an iCal feed.
- Tags, import lists (TMDB lists, popular titles, id lists), exclusions and a recycle bin.

### Search and sources

- One search box: for each title it says whether it is in the library, downloading, wanted,
  available in your sources (download it in one click) or not in any source yet (want it, and it
  is downloaded as soon as one has it).
- Torznab and Newznab indexers, with every indexer of Jackett or Prowlarr imported at once.
- Telegram channels, public and private, read with your own Telegram accounts: full history, then
  new messages as they are posted; releases split in parts are kept together.
- RSS feeds, YouTube channels, playlists and searches, web sites read with CSS selectors, and free
  digital libraries (Project Gutenberg, Internet Archive) for books.
- A local index of everything the sources publish, with full-text search, and identification of
  each release against the metadata providers, also under translated or alternative titles.
- Cloudflare challenges and captchas solved through trawl.

### Downloads

- qBittorrent (magnets and `.torrent` files), SABnzbd and NZBGet, direct links, YouTube with
  yt-dlp, and Telegram downloaded natively.
- Minimum seeding time per torrent source, for private trackers' rules.
- Telegram downloads resume after a restart from the last complete block, two at a time; network,
  disk and Telegram errors are retried and shown in the queue, never blocklisted.
- Stalled and failed downloads detected; a bad release is blocklisted and the next one is tried.

### Import

- Verification, unpacking (rar, 7z, zip, iso, tar, multi-volume and password-protected archives)
  and joining of videos cut in pieces, with protection against path escapes, archive bombs and
  executables.
- Hardlinks when downloads and media share a disk, copies otherwise; renaming by the pattern;
  upgrades keep the old file in the recycle bin once the new one is in place, and leave trailers
  and other extras alone.
- An import that fails because of the machine (disk full, permissions, a disk not mounted) keeps
  the download and is tried again every 30 minutes.
- ffprobe checks the real resolution; releases that lie about it are blocklisted.
- Optional Kodi `.nfo` files; media servers told to rescan the imported folder.

### Quality and decisions

- Quality profiles with minimum, maximum, cutoff, upgrades, sizes, delays and preferred languages;
  releases in the library language rank first.
- Release names parsed by Sonarr's and Radarr's parsers ported to Go, plus rules for Spanish
  trackers and Telegram uploads; parsing rules can be tested, disabled and added from the web.
- Interactive search shows every release with the reason it is accepted or rejected.
- New releases are matched against what you want at once; a backlog search runs periodically.

### Metadata

- Local catalogs of IMDb, TMDB, MusicBrainz, Open Library and retro games, downloaded on demand and
  kept up to date; prebuilt MusicBrainz and Open Library catalogs install in minutes.
- Keyless live providers (TVmaze, AniList, Deezer, BookBrainz, ListenBrainz, Wikidata), each
  asked 10% below its published rate limit.
- Catalog backups to a folder or to your own private GitHub repository, imported by a new
  installation.

### Users and integrations

- Roles administrator, user and viewer; requests with approval; per-user API tokens.
- Notifications by Telegram bot, Discord, ntfy, Gotify, email, webhook or script.
- Jellyfin, Emby, Plex and Kodi with path mappings.
- Health checks with a **Fix it** link to the page that solves each problem.
- REST API, Newznab/Torznab API over arrgo's index, and live updates in the browser.
- Signed index and metadata packs to share with other instances.

### Security

- Server-side sessions, CSRF protection, Argon2id passwords, login limits per address and per
  username, a Content-Security-Policy without inline scripts, and HSTS behind HTTPS.
- Without a login, arrgo only answers your local network.
- Sources on the internet cannot make arrgo fetch addresses of your local network.

### Running on a NAS

- Quiet when idle: background work grouped in one two-hour cycle, no writes when nothing changed,
  no Docker healthcheck, and work paused while the machine is busy.
- SQLite only, with daily backups of the application database.

[0.1.0]: https://github.com/macklus/arrgo/releases/tag/v0.1.0
