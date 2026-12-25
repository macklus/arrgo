# Backups

## What to back up

| Path | Why |
| --- | --- |
| `/config/config.yaml` | Your configuration. |
| `/config/db/app.db` | **Critical**: users, library, profiles, history. |
| `/config/telegram/` | Telegram sessions (avoid logging in again). |
| `/config/keys/ed25519` | Pack signing key: your publisher identity. Losing it means friends see a new publisher. |

`index.db` and `cache.db` can be rebuilt and do not need backups. The local catalogs
(`/config/meta/meta-*.db`) can be rebuilt too, but some take hours to download and index again:
back them up as below.

## Automatic backups

Every 24 h arrgo writes a hot copy of `app.db` with `VACUUM INTO` to
`/config/backups/app-YYYYMMDD-HHMMSS.db` and keeps the newest `backup.keep` (default 7).

**Settings → Backups** lists the backups with a download link and **Back up now**; the API offers
`POST /api/v1/system/backup` (admin).

## Local catalogs

The local catalogs of Media providers (IMDb, TMDB, MusicBrainz, Open Library, and the local copies
of TVmaze, AniList and Retro games) are **metadata only**, kept apart from your app:

| Your app | Metadata |
| --- | --- |
| `app.db`: users, library, settings, and per catalog whether it is on and its options | `meta-<provider>.db`, one per provider: its titles and how far it was updated |
| `/config` | `catalog.dir` (default `/config/meta`; can be a volume of its own) |
| Settings → Backups, `app-*.db` | Settings → Backups → Local catalogs, `backup.catalog_dir` |

Losing `app.db` does not lose the catalogs, a damaged catalog does not touch the app, and moving a
catalog between installations carries nothing of the app with it.

**Settings → Backups → Local catalogs** lists every catalog with the time it was updated to, its
folder, and what can be imported into it:

- **Back up now** copies the catalog while it is in use and compresses it (zstd) into
  `<backup.catalog_dir>/<provider>/<time>/`: the parts and a `manifest.json` with their checksums,
  the number of titles and the time it was updated to. No setting of yours goes in it. It runs in
  the background, in turn with the catalogs' updates, with its progress on the home page. A backup
  takes about a third of the catalog's size; the newest `backup.catalog_keep` (default 1) per
  catalog are kept.
- **Back up each catalog after its updates, at most once a week** does it by itself.
- **Import** replaces only the catalog's titles (searches keep working with the old ones until the
  new ones are installed), after checking every checksum. Your settings do not change: an enabled
  catalog stays enabled and **updates itself from the time of the backup** instead of starting
  over; a catalog that is off stays off (its titles are used, and it updates from there once you
  turn it on). TMDB then asks only for the changes since, Open Library follows its daily changes
  from that day, and IMDb, MusicBrainz and Open Library read a dump again only if the provider
  published a newer one since (they only publish complete dumps).

**Importing from elsewhere**: copy a backup folder, or a plain `meta-<provider>.db` file (from
another installation, a friend, a copy taken with arrgo stopped), into that catalog's folder,
`<backup.catalog_dir>/<provider>/`. It appears in the list. A database file says which provider
it belongs to and how far it was updated; one of another provider, one written by a newer arrgo
or one whose first indexing never finished is shown with the reason and cannot be imported.

`backup.catalog_dir` (default `/config/backups/catalogs`) is best on another disk, so a lost
`/config` does not take the backups with it.

**A catalog that does not open** (damaged file) no longer keeps arrgo from starting: at start-up it
is moved aside to `meta-<provider>.db.broken-<time>` and replaced by an empty one, and the newest
backup or file that can be imported is imported by itself. Without one, the catalog shows an error
and waits: it is not downloaded again until you import one or start it in Media providers. Delete
the `.broken` file once you no longer need it.

## Restore app.db

1. Stop arrgo.
2. Copy the backup over `/config/db/app.db` and delete `/config/db/app.db-wal` and `app.db-shm` if present.
3. Start arrgo. Migrations newer than the backup are applied automatically.
