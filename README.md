# arrgo

A single Go binary web app that replaces Sonarr, Radarr, Lidarr, Readarr, Prowlarr and Unpackerr, with Telegram as a native source.

> Work in progress on `feature/base`. Design: `docs/dev/DESIGN.md`. User documentation: `docs/`.

## Features

Only features that work today are listed here.

- Web app skeleton: first-run `/setup`, login/logout with server-side sessions, CSRF protection, roles (`admin`, `user`, `viewer`), per-user API tokens.
- Quality profiles with min, max and cutoff, and the upgrade rule.
- SQLite storage (app, index, cache) with embedded migrations and daily backup.

## Roadmap

Movies, TV, music and books; Torznab/RSS and Telegram sources; qBittorrent, SABnzbd/NZBGet, Telegram and HTTP downloads; unpacking; library scan; Plex/Jellyfin/Emby notifications; index and metadata packs. Order and scope in `docs/dev/DESIGN.md` section 11.

## Quick start (local testing)

Requirements: Docker with Compose v2 and make.

```sh
make up      # starts arrgo, trawl, qBittorrent, Jackett and Jellyfin and opens a shell in arrgo
# inside the shell:
go mod tidy && go get -tool github.com/a-h/templ/cmd/templ@latest && make assets
make check   # gofmt + vet + tests
make run     # http://localhost:7878 → /setup creates the admin
exit         # leaving the shell stops everything
make clean   # removes volumes, local images and build artifacts
```

Ports (localhost only): arrgo 7878, qBittorrent 8080, Jackett 9117, Jellyfin 8096, trawl 8191.

## Developing with Claude Code

Full brief in `docs/dev/BRIEF.md`; rules in `CLAUDE.md`; permissions in `.claude/settings.json`.
Start Claude Code at the repo root on `feature/base` and paste:

> Read `docs/dev/BRIEF.md` and carry it out completely, start to finish, without asking me for confirmation except in the cases listed in section 3.
