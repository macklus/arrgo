# Sources

Sources feed arrgo's local index (`index.db`). Every enabled source is polled on its own interval;
new items are parsed (title, year, season/episode, quality, codec, language, group) and stored,
deduplicated by source and GUID. Searches for wanted items run against this local index first, and
also directly against the sources that support searching (when you add something, press **Search
now**, or during the backlog search).

Manage sources in **Settings → Providers → Sources** (admin). Each row shows the number of indexed items, the
last successful poll, the last error and the next poll; **Poll now** polls at once. While a source
polls, its item count shows "polling…" and refreshes every 5 seconds.

**Load all** (Telegram channels, Torznab and Newznab indexers) reads everything the source already had
before you added it: the whole history of a channel from its first message, or every page of an
indexer (`offset`, 100 per page, until a page is empty or repeats). It asks for confirmation because it
can take a long time and the provider may rate-limit arrgo: FloodWait and Retry-After are waited out
and the load goes on by itself, also after a restart (the progress is saved). The Items cell shows
"loading all… N read" meanwhile. RSS feeds only offer their latest entries, so they have no Load all.

## Available

**Available** (main menu, every user) lists what the sources have indexed, newest first, 100 per
page. The column headers are the filters: release (title, full-text), type, identified as, quality,
video codec, audio, language, subtitles and source (with its item count); choosing a value applies it at once and
**None** lists the items where that column is empty. Filters combine and are kept in the address, so a
filtered view can be bookmarked; **Clear filters** resets them.

Movies show their title and year. Episodes show the episode, not the series: `S01E02 · Episode title`
when the series is in your library (the title comes from its metadata), otherwise `S01E02`,
`Episode 12` (absolute numbering) or `Season 3` for packs. The raw release name is under each row.

**Identified as** shows what the release is in the metadata providers (title, year, a link to the
provider's page and its key, such as `tmdb:550`), *Waiting* while it is not checked yet and *Not
found* when no provider knows it; see [Identification](identification.md).

## Torznab (Jackett, Prowlarr) and Newznab

| Field | Meaning |
| --- | --- |
| URL | The Torznab/Newznab endpoint. arrgo appends `api` when the URL does not end in `/api`. Jackett: `http://jackett:9117/api/v2.0/indexers/<id or all>/results/torznab/`. Prowlarr: `http://prowlarr:9696/<id>/api`. |
| API key | The indexer's (or Jackett's/Prowlarr's) API key. |
| Categories | Comma separated categories polled: `2000` movies, `5000` TV, `3000` audio, `7000` books (sub-categories like `2040` also work). |
| Media kind | Forces the kind of every item; empty guesses it from the category and the title. |
| Read every | Minutes between reads (minimum 15, default 120). Sources with the same interval are read at the same moment, aligned to the clock, so the disks wake once per cycle. |

**Test** asks the endpoint for its capabilities (`t=caps`) and shows the indexer's error if any
(for example a wrong API key).

Active searches use the best mode the indexer supports: `t=movie` with `imdbid`/`tmdbid` for movies,
`t=tvsearch` with `tvdbid`, season and episode for TV, `t=music` and `t=book`, or a plain text search.

Newznab sources produce NZB releases, which need a usenet download client (planned).

## Telegram channels

Public and private channels read with a Telegram user account. See [Telegram](telegram.md).

## RSS

Any RSS feed whose items link to `.torrent` files, magnets or NZBs. RSS feeds cannot be searched;
they only feed the index on every poll. Tick **Items are NZB files** for usenet feeds.

## Polling, errors and back-off

- The cursor of each source (newest publication time seen) is stored, so a poll only processes what
  is new; GUIDs deduplicate anyway.
- After an error the source waits 1 minute, then doubles the wait on each failure up to 6 hours.
  `Retry-After` from the indexer is honoured. The error is shown in **Settings → Providers → Sources**.
- On start-up every source is polled at once (catch-up).
- Items that match nothing in the library are removed after `index.retention_days` (180).

## Cloudflare and trawl

Every request to a source (and every `.torrent` or direct download) goes through arrgo's fetcher:

1. **Tier 1**: an HTTP client with the TLS and HTTP/2 fingerprint of Chrome
   (`bogdanfinn/tls-client`) and a Chrome user agent. Many sites that block Go's default client
   answer it like a browser.
2. **Tier 2**: when the answer is a Cloudflare or DDoS-Guard challenge (403/503/429 with the
   challenge page), arrgo asks a FlareSolverr-compatible solver to open the page in a real browser.
   trawl is the default (`solver.url: http://trawl:8191/v1`); Byparr and FlareSolverr work too.
3. The cookies (`cf_clearance`...) and the user agent of the solved challenge are stored per domain
   in `cache.db` for 30 minutes and reused by tier 1, so the solver only runs when the clearance
   expires. After solving, arrgo retries the original request with the cookies to get the raw
   RSS/XML instead of the browser's rendering.

Without `solver.url`, challenged sources fail with the challenge error in **Settings → Providers → Sources**.
**Settings → Health** warns when the solver is not reachable.
