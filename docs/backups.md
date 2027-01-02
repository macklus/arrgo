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

**Settings → Backups → Local catalogs** has a card per catalog: its titles and the time it was
updated to, its progress while it runs, and two columns. **On this server** lists its backups (and
database files dropped in its folder), each saying whether it is the same as the catalog now or
older, with **Import**, and **Back up now** below. **In GitHub** (once a repository is connected)
shows the backup there, the result of the last upload and the upload button. A catalog never
indexed and with nothing to import gets no card: it is only named in one line at the end, so there
is no button to back up or upload what does not exist. The repository itself is set up in the
**GitHub repository** section at the bottom (once connected, the form folds under *Change the
repository or the token*).

- **Back up now** copies the catalog while it is in use and compresses it (zstd) into
  `<backup.catalog_dir>/<provider>/<time>/`: the parts and a `manifest.json` with their checksums,
  the number of titles and the time it was updated to. No setting of yours goes in it. It runs in
  the background with its progress on the home page (*backing up*). It does not wait for other
  catalogs indexing or updating: one catalog is backed up while another indexes. Backups go one
  at a time among themselves (a second one shows *Next: … (backing up)*), and a catalog is never
  backed up and updated at once. A backup
  takes about a third of the catalog's size; the newest `backup.catalog_keep` (default 1) per
  catalog are kept.
- **Back up each catalog after its updates, at most once a week** does it by itself.
- **Import** replaces only the catalog's titles (searches keep working with the old ones until the
  new ones are installed), after checking every checksum. Your settings do not change: an enabled
  catalog stays enabled and **updates itself from the time of the backup** instead of starting
  over, at its next scheduled update (a full interval after the import, so the import is not
  followed by a long update; **Update now** runs it at once); a catalog that is off stays off (its titles are used, and it updates from there once you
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

## Your catalogs on GitHub

The catalogs' backups can also go to a **private GitHub repository of yours**, as assets of its
releases: up to 2 GB per file, no total quota for releases, and downloading them is free. A new
installation then imports them instead of downloading the catalogs again, and while the
repository is connected arrgo **takes the catalogs from it and never indexes them** (see
[catalogs from GitHub](#catalogs-from-github)). Only the catalogs go there, never `app.db`.

### Prepare it on GitHub (once)

1. **https://github.com/new**: a name (e.g. `arrgo-catalogs`), **Private**, tick **Add a README
   file** (a release needs a commit), **Create repository**.
2. Avatar → **Settings → Developer settings → Personal access tokens → Fine-grained tokens →
   Generate new token**:
   - **Repository access**: **Only select repositories**, that repository.
   - **Repository permissions → Contents**: **Read and write** (Metadata: Read-only is added by
     itself). Nothing else.
   - **Expiration**: the longest offered. arrgo shows when it expires, and warns two weeks before.
3. **Generate token** and copy it (`github_pat_…`): GitHub shows it only once.

### Connect it in arrgo

**Settings → Backups → Your GitHub repository** (or step 3 of the setup): the repository
(`me/arrgo-catalogs` or its address) and the token, **Connect**. arrgo checks that the repository
exists, is **private** (a public one is refused), has a commit, and that the token can write
releases (it creates a draft release and deletes it). **Disconnect** forgets the repository and the
token; what was uploaded stays there.

### What is uploaded, and when

- Only when you ask: arrgo does not upload by itself (the repository is where the catalogs come
  from, see below). The button in the card's **In GitHub** column uploads the newest local backup
  when it is current, a new one otherwise, and its label says what it will do: **Upload now** when the newest backup is the
  same as the catalog, **Back up and upload** when the catalog changed since (an outdated backup is
  never uploaded; you do not need **Back up now** first), **Upload after this backup** while the
  catalog is being backed up (that backup is uploaded when it ends). While it indexes or updates,
  it is available once that finishes. The cards refresh themselves every 5 seconds while a catalog
  runs or uploads, so the buttons come back on their own.
- Each catalog is a release `arrgo-catalog-<provider>-<time>`: its parts (at most 1 GB each) and
  `manifest.json` with their checksums. The release is uploaded as a **draft** and published once
  every file is there, then the older releases of that catalog are deleted: only the newest is
  kept, and the published one is always complete.
- A part that fails is sent again (three times). An upload cut by a restart or a network failure
  goes on from the files already in the draft. The progress is on the home page and in the catalog's card, with
  the result.
- Plan for the time: uploading at 50 Mbit/s takes about 3 minutes per GB (the complete Open
  Library, 5 to 8 GB compressed, about 15 to 25 minutes; at 10 Mbit/s five times that). Uploads do
  not hold up the catalogs' updates.

### Import from GitHub

In the catalog's card, the **In GitHub** column shows the backup there (date, size, titles, the time it is
updated to) with **Import**. As with a local backup, only the catalog's titles are replaced, after
checking every checksum, and your settings do not change.

When there is nothing to import: with no release of a catalog in the repository (a first
installation), the catalog shows *Not uploaded yet* and is downloaded from the provider as usual;
**Upload now** puts it in the repository. Drafts of cut uploads and releases without a valid
`manifest.json` are not offered. If an import fails (a damaged part, a release deleted meanwhile),
the catalog keeps what it had and its card says why; a catalog that is **on and was never indexed**
(as the setup leaves a catalog it imports) is then indexed from the provider instead, so it is not
left empty.

### Catalogs from GitHub

While a repository is connected, the catalogs come from it: **arrgo never indexes a catalog the
repository holds, nor updates it from the provider**, so the server is not loaded for hours.

- **Every night** at the time set in **Settings → Backups → GitHub repository → Catalogs from
  GitHub** (local time, 05:00 when empty), each catalog that is on is updated from the repository:
  - **IMDb and TMDB** with the changes the daily workflow publishes there (a few MB): see the
    [catalog worker](catalog-worker.md). Without that workflow they are updated like the others.
  - **The others** (MusicBrainz, Open Library, retro games…) by importing their backup there when
    it is newer than the local catalog; otherwise nothing is done. They change when a newer backup
    is uploaded to the repository.
  - **Save and update now** does it at once; **Update now** on one catalog does it for that one.
- A catalog the repository **does not hold** (for example TVmaze, or TMDB before its first upload)
  is **left as it is**: neither the nightly update, nor **Save and update now**, nor a restart
  indexes it or updates it from the provider; its card says it is not in the repository. **Upload
  now** (from an instance that has it) puts it in the repository, and from then on it comes from
  there. To refresh it from the provider anyway, use **Update now** on that catalog (or **Start
  first indexing** if it was never indexed): only an admin's click on that one catalog does it.
- **Disconnect** the repository to keep every catalog from the providers again, on their schedules.

## Restore app.db

1. Stop arrgo.
2. Copy the backup over `/config/db/app.db` and delete `/config/db/app.db-wal` and `app.db-shm` if present.
3. Start arrgo. Migrations newer than the backup are applied automatically.
