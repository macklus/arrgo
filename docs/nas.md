# Running on a NAS

arrgo is built so that a NAS can spin its disks down when nobody is using it.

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
| Library scan | at start-up and on demand (`scan.interval_min: 0`); imports update the library themselves |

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
