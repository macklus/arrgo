# Running on a NAS

arrgo is built so that a NAS can spin its disks down when nobody is using it.

## Installing on a NAS (Synology and others)

Use the **deployment bundle** of the release (`arrgo-deploy-<version>.tar.gz`, see
[getting started](getting-started.md#the-deployment-bundle-recommended)): extract it in a shared
folder, set `PUID`/`PGID` in `.env` to the owner of that folder (on a Synology usually
`1026:100`) and point `DOCKERCONFDIR` and `DOCKERSTORAGEDIR` to your folders, then create the
project from its `docker-compose.yml` (Container Manager → Project) or run `docker compose up -d`.
The image already holds the compiled arrgo; nothing is built on the NAS.

Do not use the repository's `docker-compose.yml`: that one is the development environment, which
builds arrgo from the source tree mounted at `/src`. With the arrgo image it finds no source, and
arrgo stops at once explaining it (`unexpected argument "/src/deploy/dev/arrgo-dev.sh"`).

A minimal project for a Synology (adjust the `/volume1/...` folders):

```yaml
services:
  arrgo:
    image: ghcr.io/macklus/arrgo:latest     # or :dev for the development build
    container_name: arrgo
    restart: unless-stopped
    ports: ["7890:7890"]
    volumes:
      - /volume1/docker/arrgo:/config       # databases, keys, tools (yt-dlp), backups
      - /volume1/data:/data                 # downloads and media on the SAME share (hardlinks)
  trawl:                                    # Cloudflare and captchas
    image: ghcr.io/germondai/trawl:1.9.2
    restart: unless-stopped
    shm_size: 1gb
```

No `command:`, no `/src` volume and no `ARRGO_CONFIG` pointing into `/src`: the image runs arrgo
by itself with `/config/config.yaml` (optional; without it the defaults and `ARRGO_*` variables
apply). Then open `http://<nas>:7890` from your local network for the setup.

## What runs in the background

All periodic work is aligned to the wall clock, so jobs with related intervals wake up at the
same moment instead of at scattered times:

| Work | When |
| --- | --- |
| Reading the sources (indexers, RSS, Telegram channels) | every 2 hours by default (per source, **Read every**), at 00:00, 02:00, 04:00… |
| Health checks, catalog updates, import lists, seeding cleanup | every 2 hours, at the same moment |
| Backlog search (wanted items searched actively on the sources) | every 12 hours (`engine.backlog_interval_min`) |
| Series refresh, index retention, cache and recycle bin cleanup, session cleanup, backup | once a day, at 00:00 UTC; the backup is skipped when nothing changed |
| Download tracking | every 15 s, **only while something downloads or is processed** |
| Identification of new releases | right after new releases are indexed, otherwise once a day |
| Library scan | only when asked: the setup's folders step (with **Scan the library now** ticked) and **Scan all root folders** in Settings → Library tools (`scan.interval_min: 0`); imports update the library themselves; never at start-up |
| Local catalogs and local copies | only those you turn on; nothing is downloaded or indexed by itself |

Between those moments, with no browser tab open on arrgo and nothing downloading, arrgo
neither reads nor writes its databases or the media folders.

Things that avoid needless writes:

- A source read that brings nothing new writes nothing (unchanged releases and cursors are
  not rewritten).
- Download progress is saved only when it changes.
- Health checks test folder permissions without writing test files.
- Web pages poll for live data only while their tab is visible, and opening a page does not
  rewrite the session.
- Files ffprobe cannot read are remembered and not read again after every scan.

## Recommendations

- The image has no Docker `HEALTHCHECK`: a periodic probe makes Docker write the container
  state each time. Use `/api/v1/health` from an external monitor if you need one.
- Docker's default `json-file` log driver writes every log line to disk. arrgo only logs at
  `info` what matters (grabs, imports, failures); for a quieter disk use
  `logging: { driver: local }` or a lower `log_level`.
- Keep `telegram.live_updates` off (the default): channels are then read with the other
  sources every cycle.
- `scan.watch` (fsnotify) costs nothing while idle, but do not enable it on NFS/SMB.
