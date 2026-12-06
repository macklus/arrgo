# Library and scanning

arrgo keeps a record of every media file in the root folders (`library_files` in `app.db`).
Scanning only reads (`stat`, plus the first and last MB of new files); it never moves, renames or
deletes anything. Renaming only happens through **Organize**, with a preview.

## When arrgo scans

- At start-up, every root folder.
- Every `scan.interval_min` minutes (default 360).
- With `scan.watch: true`, 30 s after changes seen by fsnotify, only the changed folder. Do not
  enable it on NFS/SMB mounts: they do not deliver change events reliably.
- On demand: **Library → Scan** (one root folder or all).
- Imports record their files directly; they do not need a scan.

## What a scan does

1. Walks the root folder (hidden folders such as `.recycle` are skipped) and compares size and
   modification time with what is stored: new, changed, removed or unchanged.
2. New files whose size and partial hash match a removed file are a **move**: the file keeps its item.
3. New files are matched to an item:
   - exactly, when the folder carries a provider id: `Dune (2021) {tmdb-438631}`;
   - by normalised title and year (`Dune (2021)`, `Dune.2021.1080p.BluRay.mkv` in the root);
   - unknown titles are looked up in the metadata provider (TMDB for movies) and **added to the
     library** as monitored items; without a provider they are created from the folder name.
4. The quality is read from the file name (or the folder); ffprobe later checks the real resolution.
5. Files that cannot be recognised are **unmapped**; files that disappeared are **gone from disk**
   and their item becomes missing again (and wanted, if monitored).

## Views

- **Library**: counts of items you have (cutoff met), missing, upgradable (below the profile's
  cutoff), unmapped files and files gone from disk, plus the last scan report of each root folder.
- **Movies → Show**: `missing`, `downloaded`, `unmonitored`, `upgradable`.
- **Library → Unmapped files**: assign each file to an item (and optionally its quality).
- **Wanted**: monitored items waiting for a release.

## Manual import

**Library → Manual import** lists the media files of any folder (for example
`/data/downloads/manual`), guesses the item of each one from its name and imports the chosen file
like an automatic import: hardlink (or copy), rename, record, notify the media servers.

## Organize

On an item page, **Organize** shows the files whose name differs from the current naming scheme
(for example after the title changed) and renames them inside the root folder on confirmation.
Empty folders left behind are removed.

## Naming

| Kind | Folder | File |
| --- | --- | --- |
| Movie | `Title (Year) {tmdb-ID}` | `Title (Year) [Quality].ext` |
