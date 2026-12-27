# Configuration

arrgo reads one YAML file, `/config/config.yaml` by default (`-config <path>` or `ARRGO_CONFIG`
change it). A missing file is fine: defaults and environment variables are used.

## Environment overrides

Every scalar key can be overridden with an environment variable named `ARRGO_` plus the YAML
path in upper case joined by `_`:

| YAML | Variable |
| --- | --- |
| `listen` | `ARRGO_LISTEN` |
| `solver.url` | `ARRGO_SOLVER_URL` |
| `scan.interval_min` | `ARRGO_SCAN_INTERVAL_MIN` |

Lists (`profiles`, `root_folders`, `media_servers`) cannot be overridden from the environment.
Booleans accept `true/false/1/0`.

`ARRGO_CONFIG` is the path of the configuration file itself (default `/config/config.yaml`).

## Keys

| Key | Default | Description |
| --- | --- | --- |
| `mode` | `serve` | `serve` runs the full application; `metanode` only maintains a metadata provider and publishes packs (see [packs](packs.md)). |
| `listen` | `:7890` | HTTP listen address. |
| `secure_cookie` | `false` | Mark the session and CSRF cookies `Secure`. Set to `true` behind an HTTPS reverse proxy. |
| `base_url` | empty | Public URL of the instance, used in links sent outside (feeds, iCal, notifications). Its host name is also accepted without login (see `allowed_hosts`). |
| `allowed_hosts` | empty | Comma separated host names arrgo is reached under. Only checked with **no login**: IP addresses, `localhost`, single-label names and `.local`, `.lan`, `.home.arpa`, `.internal` names are always accepted; any other name must be listed here or in `base_url`. This stops a web page on another domain from driving arrgo through your browser (DNS rebinding). |
| `trusted_proxies` | empty | Comma separated IPs or CIDRs of your reverse proxies. Only requests from them may set the client address with `X-Forwarded-For` (used by the login limiter, the setup and open access). Empty: the connection's address is used, and requests carrying proxy headers are not taken as local (the setup asks for its code, open access refuses them). |
| `log_level` | `info` | `debug`, `info`, `warn` or `error`. |
| `config_dir` | `/config` | State folder: databases, Telegram sessions, keys, packs, backups, logs. |
| `data_dir` | `/data` | Downloads and media. Must be a single mount (hardlinks). |
| `solver.url` | empty | trawl, the solver of Cloudflare challenges and captchas: `http://trawl:8191/v1` (the service in the compose files). The only solver arrgo supports. |
| `tmdb.api_key` | empty | TMDB v3 API key or v4 read access token. A key saved in **Settings → Metadata providers** takes precedence; without either, release builds use arrgo's shared key when a local movies/TV catalog is enabled. |
| `catalog.imdb_min_votes` | `0` | Default minimum of IMDb votes of the local IMDb catalog (0 = everything, also unrated). Editable in Metadata providers. See [metadata providers](catalogs.md). |
| `catalog.tmdb_min_popularity` | `0` | Default minimum TMDB popularity of the local TMDB catalog (0 = everything; one API call per title). |
| `catalog.musicbrainz_types` | empty | Release group types of the MusicBrainz catalog, comma separated (empty = all). |
| `catalog.openlibrary_require_cover` | `false` | Only Open Library works with a cover (about 10 times smaller). |
| `catalog.dir` | `""` | Folder of the local catalogs (`meta-<provider>.db`), apart from the app's own state (`""` = `/config/meta`). Point it at a volume of its own, e.g. `ARRGO_CATALOG_DIR=/catalogs`, to keep the metadata databases fully apart from `/config`; move the `meta-*.db` files there with arrgo stopped. |
| `catalog.prebuilt_url` | `https://github.com/macklus/arrgo/releases/download` | Where the prebuilt catalogs are published: `<url>/catalog-<provider>/manifest.json`. Empty turns the prebuilt downloads off. See [media providers](catalogs.md#prebuilt-catalogs). |
| `catalog.autostart` | empty | Catalogs enabled at start-up, comma separated (`imdb`, `tmdb`, `musicbrainz`, `openlibrary`), e.g. `ARRGO_CATALOG_AUTOSTART=musicbrainz,openlibrary`. Their first indexing starts with arrgo, from the prebuilt catalog when one is published. A catalog an admin already turned on or off in the web is left as it is. See [media providers](catalogs.md#at-start-up). |
| `catalog.live_providers` | `true` | The live providers that need no key (TVmaze, AniList, Anime-Lists, Deezer, ListenBrainz, BookBrainz, Steam, Wikidata) are connected from the first start (searched live; nothing is downloaded or indexed until you turn on a catalog or a local copy). `false` (`ARRGO_CATALOG_LIVE_PROVIDERS=false`): they start disconnected; connect them in **Settings → Metadata providers**. An admin's choice in the web always wins. See [live providers](catalogs.md#live-providers). |
| `tmdb.url` | `https://api.themoviedb.org/3` | TMDB API base URL. |
| `musicbrainz.url` | `https://musicbrainz.org/ws/2` | MusicBrainz web service (mirrors, tests). |
| `openlibrary.url` | `https://openlibrary.org` | Open Library base URL. |
| `telegram.api_id`, `telegram.api_hash` | empty | Telegram application credentials from my.telegram.org. Can also be entered in **Settings → Download sources → Telegram** (step 1); the file wins. See [Telegram](telegram.md). |
| `telegram.live_updates` | `false` | Read a channel as soon as Telegram pushes a new message. Off: channels are read with the other sources every cycle, and the connection is not kept busy. |
| `profiles` | none | Quality profiles seeded on first start. See [quality profiles](quality-profiles.md). |
| `root_folders` | none | Root folders seeded on first start: `kind`, `path`, `profile`. |
| `media_servers` | none | Media servers seeded on first start. See [media servers](media-servers.md). |
| `scan.interval_min` | `0` | Library rescan interval in minutes (0 = only when asked: the setup's folders step (with **Scan the library now** ticked) and **Scan all root folders** in Settings → Library tools; imports keep the library up to date). arrgo never scans the library by itself at start-up. Aligned to the clock with the other background work. |
| `scan.watch` | `false` | Watch root folders with fsnotify and rescan changed folders. Do not enable on NFS/SMB. |
| `images.mode` | `ref` | Only `ref`: images are stored as provider references, never as bytes. |
| `engine.tick_seconds` | `15` | Download tracking interval, only while something downloads or is processed. Idle, nothing is checked. |
| `engine.backlog_interval_min` | `720` | Interval of the backlog search: every monitored item that is missing or below the cutoff is searched actively on the sources. |
| `engine.notify_window_seconds` | `30` | Media server notifications for one folder are grouped in this window. |
| `engine.stalled_minutes` | `360` | A download without progress for this long fails. |
| `index.retention_days` | `180` | Indexed items that match nothing (by title or by [identification](identification.md)) are dropped after this many days. |
| `limits.enabled` | `true` | Pause the background work (catalog indexing, library scans and file probes, identification, loading a whole source, re-parsing names) while the machine is busy, so it cannot saturate or hang it. See [machine load](catalogs.md#machine-load). |
| `limits.cpu_pressure` | `60` | Pause while tasks of the machine waited for CPU more than this % of the last 10 seconds (Linux pressure, `/proc/pressure/cpu`). Without `/proc/pressure`: while the load average is above the CPUs × this / 25 (2.4 per CPU at 60). `0` = not checked. |
| `limits.io_pressure` | `50` | Pause while tasks waited for the disk more than this % of the last 10 seconds. `0` = not checked. |
| `limits.memory_pressure` | `20` | Pause while tasks waited for memory more than this % of the last 10 seconds. `0` = not checked. |
| `limits.min_free_mb` | `256` | Pause while the memory available (`MemAvailable`) is below this many MB. `0` = not checked. |
| `limits.workers` | `0` | CPUs used to parse release names at once (`0` = every CPU but one). |
| `index.identify.live_per_minute` | `20` | Live provider lookups a minute to [identify](identification.md) titles the local catalogs do not know (`0` = catalogs only). |
| `index.identify.retry_days` | `7` | Titles nobody identified are tried again after this many days. |
| `recycle.days` | `7` | Recycle bin folders older than this are deleted daily (0 = keep). |
| `backup.keep` | `7` | Daily `app.db` backups kept in `/config/backups`. |
| `backup.catalog_dir` | `""` | Folder of the local catalog backups (`""` = `/config/backups/catalogs`). Another disk is safer. |
| `backup.catalog_keep` | `1` | Backups kept per local catalog. |
| `login.max_attempts` | `10` | Failed logins allowed per IP in the window. |
| `login.window_minutes` | `15` | Window of the login limiter. |
| `metanode.providers` | `tmdb` | Providers maintained in metanode mode, comma separated: `tmdb`, `musicbrainz`, `openlibrary`, `imdb`. See [packs](packs.md#running-a-metanode). |
| `metanode.interval_min` | `1440` | Sync and delta pack interval in metanode mode. |
| `metanode.full_every_days` | `7` | A new full metadata pack every this many days; deltas in between. |
| `metanode.tmdb.export_url` | `https://files.tmdb.org/p/exports` | Base of TMDB's daily ID exports. |
| `metanode.tmdb.min_popularity` | `5` | Titles below this TMDB popularity are not mirrored. |
| `metanode.tmdb.max_items` | `0` | Cap per kind on the first seed (0 = no cap). |
| `metanode.musicbrainz.dump_url` | `https://data.metabrainz.org/pub/musicbrainz/data/json-dumps` | MusicBrainz JSON dumps. |
| `metanode.musicbrainz.types` | `Album,EP` | Release group primary types mirrored (empty = all). |
| `metanode.musicbrainz.max_items` | `0` | Most voted release groups kept (0 = all). |
| `metanode.openlibrary.dump_url` | `https://openlibrary.org/data` | Open Library dumps. Recent changes and works use `openlibrary.url`. |
| `metanode.openlibrary.require_cover` | `true` | Skip works without a cover. |
| `metanode.openlibrary.max_items` | `0` | Works kept from a dump (0 = all). |
| `metanode.openlibrary.max_changes` | `2000` | Works refreshed per sync from the recent changes. |
| `metanode.imdb.dataset_url` | `https://datasets.imdbws.com` | IMDb TSV datasets. |
| `metanode.imdb.wikidata_url` | `https://query.wikidata.org/sparql` | SPARQL endpoint for IMDb → TMDB ids (`off` = none). |
| `metanode.imdb.min_votes` | `1000` | Titles with fewer IMDb votes are not mirrored. |
| `metanode.imdb.max_items` | `0` | Cap per kind (0 = no cap). |
| `metadata.feed_sync_minutes` | `360` | How often metadata pack feeds (Settings → Packs) are checked. |

## Example

See [`config.example.yaml`](../config.example.yaml).
