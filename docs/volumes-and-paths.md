# Volumes and paths

arrgo uses two volumes.

The image runs arrgo as user and group `1000:1000`, not root: both folders must belong to that user
(`sudo chown -R 1000:1000 config data`), or give compose another one with `user: "PUID:PGID"` (the
production compose and the deployment bundle do, from `.env`). Named Docker volumes created by
the image already belong to `1000:1000`.

## `/config` — state

```
/config
├── config.yaml
├── db/{app,index,cache}.db      SQLite databases (WAL)
├── meta/meta-<provider>.db      local catalogs, metadata only (catalog.dir: can be a volume of its own)
├── telegram/*.session           Telegram sessions, one per account
├── keys/ed25519                 signing key for packs (your publisher identity)
├── packs/{incoming,outgoing}    index and metadata packs (outgoing/meta on a metanode)
├── backups/                     daily app.db copies
│   └── catalogs/<provider>/     local catalog backups (backup.catalog_dir)
└── logs/
```

| Database | Contents | Backup |
| --- | --- | --- |
| `app.db` | users, sessions, settings, library, profiles, jobs, history, blocklist, requests | critical |
| `index.db` | items from every source + full-text index | regenerable |
| `cache.db` | API responses, fetch sessions | disposable |
| `meta/meta-<provider>.db` | local catalogs (IMDb, TMDB, MusicBrainz, Open Library…), each with its own sync state | regenerable, but hours to download: **Settings → Backups → Local catalogs** |

## `/data` — downloads and media

```
/data
├── downloads/{torrent,usenet,telegram,http}
├── media/{movies,tv,music,books}
├── .tmp/unpack
└── .recycle
```

`/data` must be **one mount**: downloads and media on the same filesystem let arrgo import with
hardlinks (instant, no extra space). Across filesystems it falls back to copying.

## Path mappings

Download clients and media servers should see the same `/data` path as arrgo. When they do not
(for example Jellyfin mounts the media at `/media`), configure a path mapping on that service:
`from: /data/media` → `to: /media`. Details per service in [download clients](download-clients.md)
and [media servers](media-servers.md).
