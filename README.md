# arrgo

A single Go binary web app that replaces Sonarr, Radarr, Lidarr, Readarr, Prowlarr and Unpackerr,
with Telegram as a native source.

> Work in progress on `feature/base`. Design: [`docs/dev/DESIGN.md`](docs/dev/DESIGN.md).
> User documentation: [`docs/`](docs/README.md).

## Features

Only features that work today are listed here.

### Web and users
- First-run `/setup` that creates the administrator.
- Login/logout with server-side sessions stored in SQLite, CSRF protection on every form.
- Roles `admin`, `user` and `viewer`.
- Per-user API tokens (`X-Api-Key`), stored hashed, managed from the Account page.
- User management for admins (create, role, disable, reset password, delete; the last admin is protected).
- Per-IP login limiter with `Retry-After`.
- Live updates over Server-Sent Events (`/events`).
- REST API for profiles, root folders and users.

### Quality
- Quality profiles with min, max, cutoff and the upgrade rule, size limits per quality, delay and tie-break preferences, editable from Settings.
- Root folders per media kind with free space, editable from Settings.
- Default profiles and root folders on first start (or seeded from `config.yaml`).

### Storage
- SQLite only (app, index, cache) with embedded migrations, WAL and a single writer.
- Daily hot backup of `app.db` with retention.

### Configuration
- `config.yaml` with `ARRGO_*` environment overrides for every scalar key.

## Roadmap

- Library: movies, TV, music and books; incremental scan; manual import.
- Sources: Torznab/Newznab and RSS pollers; Telegram channels over MTProto; Cloudflare through trawl.
- Downloads: qBittorrent, SABnzbd/NZBGet, native Telegram, direct HTTP.
- Post-processing: unpacking, renaming, hardlink import, ffprobe verification.
- Integrations: Plex, Jellyfin, Emby and Kodi notifications; Telegram, Discord, ntfy, Gotify, email, webhook and script notifications.
- Sharing: signed index and metadata packs, metanode mode.
- User requests with approval, calendar and iCal, import lists.

Order and scope in [`docs/dev/DESIGN.md`](docs/dev/DESIGN.md) section 11.

## Quick start (local testing)

Requirements: Docker with Compose v2 and make.

```sh
make up      # starts arrgo, trawl, qBittorrent, Jackett and Jellyfin and opens a shell in arrgo
# inside the shell:
make run     # http://localhost:7878 → /setup creates the admin
exit         # leaving the shell stops everything
make clean   # removes volumes, local images and build artifacts
```

Ports (localhost only): arrgo 7878, qBittorrent 8080, Jackett 9117, Jellyfin 8096, trawl 8191.

Installation for real use: [`docs/getting-started.md`](docs/getting-started.md).

## Developing with Claude Code

Full brief in [`docs/dev/BRIEF.md`](docs/dev/BRIEF.md); rules in [`CLAUDE.md`](CLAUDE.md);
permissions in `.claude/settings.json`. Developer guide: [`docs/development.md`](docs/development.md).

## License

GPL-3.0, see [LICENSE](LICENSE).
