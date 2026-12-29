# arrgo documentation

User documentation: how to install, configure, run and troubleshoot arrgo.
Internal working files (design, brief, progress, decisions) live in [`dev/`](dev/).

| Document | What it covers |
| --- | --- |
| [Getting started](getting-started.md) | Install with Docker, first run, `/setup`, first movie end to end |
| [Configuration](configuration.md) | Every `config.yaml` key and `ARRGO_*` variable |
| [Volumes and paths](volumes-and-paths.md) | `/config` and `/data` layout, hardlinks, path mappings |
| [Running on a NAS](nas.md) | What runs in the background and when, so the disks can sleep |
| [Library and scanning](library.md) | Scans, existing libraries, missing/upgradable/unmapped, manual import, organize |
| [Quality profiles](quality-profiles.md) | Min, max, cutoff, upgrades, size limits, delay |
| [Name parsing](parsing.md) | How release and file names are read, builtin rules, adding your own regular expressions |
| [Sources](sources.md) | Torznab/Newznab, RSS, Cloudflare and trawl |
| [Identification](identification.md) | How releases and library items are identified in the metadata providers (kind, title, provider ids) |
| [Metadata providers](catalogs.md) | Local catalogs of IMDb, TMDB, MusicBrainz and Open Library; TMDB key; live providers (TVmaze, AniList, Anime-Lists, Deezer, ListenBrainz, BookBrainz, Wikidata) and their local copies |
| [Games](games.md) | Platforms, providers (Retro games catalog, Steam, Wikidata), releases and qualities, verified dumps |
| [Telegram](telegram.md) | Account login, public and private channels, FloodWait, index packs |
| [Download clients](download-clients.md) | qBittorrent, SABnzbd/NZBGet, Telegram, direct HTTP |
| [Media servers](media-servers.md) | Plex, Jellyfin, Emby, Kodi |
| [Notifications](notifications.md) | Telegram bot, Discord, ntfy, Gotify, email, webhook, script |
| [Users and API](users-and-api.md) | Roles, sessions, API tokens, REST API reference |
| [Packs](packs.md) | Index and metadata packs, metanode mode, trust |
| [Backups](backups.md) | What to back up and how to restore |
| [Catalog worker](catalog-worker.md) | IMDb and TMDB kept up to date by a daily GitHub workflow; arrgo applies only the changes every night |
| [Troubleshooting](troubleshooting.md) | Health checks and common problems |
| [Development](development.md) | `make` targets, test layout, extending arrgo |

Sections marked **(planned)** describe features that are designed but not implemented yet;
the [README](../README.md) lists what works today.
