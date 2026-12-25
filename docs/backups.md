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
of TVmaze, AniList and Retro games) are databases of their own in `/config/meta/`, apart from
`app.db`: losing `app.db` does not lose them, and a damaged catalog does not touch the rest.

**Settings → Backups → Local catalogs** lists each indexed catalog with the time it was updated to
and its backups:

- **Back up now** copies the catalog while it is in use and compresses it (zstd) into
  `<backup.catalog_dir>/<provider>/<time>/`: the parts and a `manifest.json` with their checksums,
  the titles, the catalog's options and the time it was updated to. It runs in the background, in
  turn with the catalogs' updates, with its progress on the home page. A backup takes about a third
  of the catalog's size; the newest `backup.catalog_keep` (default 1) per catalog are kept.
- **Back up each catalog after its updates, at most once a week** does it by itself.
- **Restore** checks every checksum, replaces the catalog with the backup (searches keep working
  with the old content until it is installed), restores its options and enables it. Then the
  catalog **updates itself from the time of the backup** instead of starting over: TMDB asks only
  for the changes since then, Open Library follows its daily changes from that day, and IMDb,
  MusicBrainz and Open Library read a dump again only if the provider published a newer one since
  (these providers only publish complete dumps).

`backup.catalog_dir` (default `/config/backups/catalogs`) is best on another disk, so a lost
`/config` does not take the backups with it. To move catalogs to another machine, copy the
backup folders there into its `backup.catalog_dir`: they appear in the list, ready to restore,
also on a new installation.

**A catalog that does not open** (damaged file) no longer keeps arrgo from starting: at start-up it
is moved aside to `meta-<provider>.db.broken-<time>` and replaced by an empty one, and its newest
backup is restored by itself. Without a backup the catalog shows an error and waits: it is not
downloaded again until you restore a backup or start it in Media providers. Delete the `.broken`
file once you no longer need it.

## Restore app.db

1. Stop arrgo.
2. Copy the backup over `/config/db/app.db` and delete `/config/db/app.db-wal` and `app.db-shm` if present.
3. Start arrgo. Migrations newer than the backup are applied automatically.
