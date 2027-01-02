# Catalog worker: your catalogs built and updated on GitHub

Keeping IMDb and TMDB current means reading IMDb's full datasets every day (IMDb publishes no
changes, only whole files) and asking TMDB for its changes. On a NAS that takes an hour or more of
CPU and disk. The **catalog worker** moves that work to GitHub Actions, in the private repository
that already holds your catalogs' backups (see [backups](backups.md#your-catalogs-on-github)):

1. Every day (01:30 UTC) a workflow there downloads the newest full backup of each catalog, adds the
   changes it published the day before, syncs the provider and publishes **the changes since the
   full backup** as the release `arrgo-delta-<provider>` (a `delta.json` and one compressed file,
   usually a few MB). Once a week it also publishes a new full backup, so the changes stay small.
2. The other catalogs (MusicBrainz, Open Library, TVmaze, AniList, retro games) get no daily
   changes: once their full backup is a week old the workflow syncs it and publishes a new one;
   otherwise their job ends in seconds.
3. **A catalog missing from the repository is indexed from scratch** by the workflow and published
   as its first full backup, so you do not need to upload it from arrgo. The exception is TMDB: its
   first indexing takes about 10 hours, longer than a GitHub runner lasts, so upload it once from
   arrgo (**Settings → Backups → Upload now**).
4. Every night arrgo downloads those changes and stores only the titles newer than its catalog: no
   indexing, no review of the whole catalog. It downloads the full backup only when its catalog is
   older than the changes (a new installation, or one that was off for more than a week), and the
   other catalogs' backup when it is newer than its own.

With the repository connected arrgo **never indexes** any catalog on the NAS: see [catalogs from
GitHub](backups.md#catalogs-from-github).

IMDb's and TMDB's data may not be redistributed: the repository must stay private.

## Requirements

- The private repository connected in **Settings → Backups → GitHub repository**. Only TMDB (if you
  use it) needs a full backup uploaded first (**Upload now** in **Settings → Backups**); the workflow
  builds the other missing catalogs itself.
- An arrgo image that has the worker for every catalog (built from 2027-01-02 on), in a registry
  the workflow can pull.
- For TMDB: your own TMDB key (the shared key is not for bulk downloads).
- GitHub Actions minutes: a private repository on the free plan has 2,000 a month. IMDb takes
  roughly 20–60 minutes a day and TMDB a few; the others a few minutes a week, and their first
  build once (Open Library, the longest, one to three hours). Check the runs' times in the Actions tab.

## Set it up (once)

1. **Copy the workflow.** Take [`deploy/github/arrgo-catalog-worker.yml`](../deploy/github/arrgo-catalog-worker.yml)
   from arrgo and add it to the private repository as `.github/workflows/arrgo-catalog-worker.yml`
   (on GitHub: **Add file → Create new file**, paste it, **Commit**). Scheduled workflows run from the
   default branch.
2. **Allow it to write releases.** In the repository: **Settings → Actions → General → Workflow
   permissions → Read and write permissions → Save**.
3. **Secrets and variables** (**Settings → Secrets and variables → Actions**):

   | Kind | Name | Value |
   | --- | --- | --- |
   | Secret | `ARRGO_TMDB_API_KEY` | Your TMDB key. Without it, only IMDb runs. |
   | Variable | `ARRGO_LANGUAGE` | Your library language, e.g. `es-ES` (the titles in that language are added). Empty: the one the full backup was made with. |
   | Variable | `ARRGO_IMAGE` | The arrgo image, e.g. `ghcr.io/<you>/arrgo:dev` for a development build. Default `ghcr.io/macklus/arrgo:latest`. |
   | Secret | `GHCR_TOKEN` | Only if that image is private: a classic token with `read:packages`. |

4. **Run it once by hand**: **Actions → arrgo catalog worker → Run workflow → all → Run workflow**.
   When it ends, the repository's **Releases** list `arrgo-delta-imdb` (and `arrgo-delta-tmdb`) and
   an `arrgo-catalog-<provider>-…` release for every catalog.
5. **In arrgo** nothing needs turning on: with the repository connected, the catalogs are updated
   from it every night at 05:00 local time. To change the time, **Settings → Backups → GitHub
   repository → Catalogs from GitHub**; **Save and update now** applies the changes at once. The
   page lists the changes published (up to when, how many titles, size); the home page shows the
   update.

From then on the workflow runs every day and arrgo applies the changes every night at that time.

## Run it by hand

- **The worker**: **Actions → arrgo catalog worker → Run workflow**, choosing `all` or one
  catalog (`imdb`, `tmdb`, `musicbrainz`, `openlibrary`, `tvmaze`, `anilist`, `libretro`). Its log shows each step (download, published changes applied, sync progress by tenths,
  upload).
- **arrgo**: **Settings → Backups → Catalogs from GitHub → Save and update now** (every catalog),
  or **Update now** on one catalog. Each catalog shows
  *importing* on the home page while it downloads and stores the changes; the result appears under
  the catalog in **Settings → Backups** (*Updated from GitHub …: N changes, up to …*).
- **From a shell** (any machine with Docker, for a test):

  ```sh
  docker run --rm -e GITHUB_REPOSITORY=<you>/<repo> -e GITHUB_TOKEN=<token with Contents: read and write> \
    -e ARRGO_TMDB_API_KEY=<key> -e ARRGO_LANGUAGE=es-ES -e HOME=/work -v "$PWD/work:/work" \
    ghcr.io/<you>/arrgo:dev catalog worker -provider imdb -work /work
  ```

  Options: `-min-votes N` (IMDb) and `-min-popularity X` (TMDB) override the full backup's;
  `-full-every-days N` (default 7) sets how often a new full backup is published. MusicBrainz and
  Open Library keep the options of their full backup (a first build uses those of the prebuilt
  catalogs: every release group, books with a cover).

## Turn it off

Disable the workflow in the repository's **Actions** tab (**…→ Disable workflow**) so it stops
spending minutes: arrgo then updates a catalog only when a newer full backup is uploaded to the
repository. To keep them from the providers again, **Disconnect** the repository in arrgo.

## Problems

- *No full backup of tmdb in …* (a yellow warning on the run, not a failure): upload it once from
  arrgo (**Settings → Backups → Upload now**); until then that catalog is skipped.
- *The worker keeps imdb and tmdb, not "musicbrainz"*: `ARRGO_IMAGE` is older than the worker for
  every catalog; point it to a newer build.
- *GitHub: HTTP 5xx (…)*: GitHub failed on its side; the call in brackets says which. Reads and
  deletions are sent again three times by themselves; if it persists, run the workflow again later.
  An older file that could not be deleted is only a warning: the changes were published.
- *The TMDB catalog needs your TMDB key*: add the `ARRGO_TMDB_API_KEY` secret.
- *The worker runs a newer arrgo*: update arrgo on the NAS to the version of `ARRGO_IMAGE` (or pin
  `ARRGO_IMAGE` to the NAS's version).
- `denied` pulling the image: the image is private; add `GHCR_TOKEN`.
- A run that fails leaves the published files as they were: arrgo keeps applying the last good
  changes and the next run starts again from them.
