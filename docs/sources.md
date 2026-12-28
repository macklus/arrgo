# Sources

Sources feed arrgo's local index (`index.db`). Every enabled source is polled on its own interval;
new items are parsed (title, year, season/episode, quality, codec, language, group) and stored,
deduplicated by source and GUID. Searches for wanted items run against this local index first, and
also directly against the sources that support searching (when you add something, press **Search
now**, or during the backlog search).

Manage sources in **Settings → Download sources** (admin). The page has a tile with the logo of each
kind of source: **Torznab** (Jackett, Prowlarr), **Newznab** (usenet indexers), **RSS feed**,
**Telegram**, **YouTube**, **Web site** (custom connector) and **Digital library**. A tile is green
when the kind has enabled sources that read well, red when one of them fails and grey when it has
none; it says how many sources it has. Under the tiles, **All sources** lists every source with its
kind, state, item count and last read, with **Read now** and **Edit**.

A tile opens the page of its kind: what it is, what it still needs (for example a usenet download
client for Newznab indexers, or qBittorrent for Torznab ones), its sources and the button that adds
one (**+ Add indexer**, **+ Add feed**…). Each row shows what the source reads, its state and last
error, the number of indexed items, the last and the next read, and **Read now**, **Load all**,
**Edit** and **Delete**. While a source is read, its item count shows "polling…" and refreshes every 5
seconds. Telegram's page also has the accounts that read the channels: see [Telegram](telegram.md).

**Load all** (Telegram channels, Torznab and Newznab indexers) reads everything the source already had
before you added it: the whole history of a channel from its first message, or every page of an
indexer (`offset`, 100 per page, until a page is empty or repeats). It asks for confirmation because it
can take a long time and the provider may rate-limit arrgo: FloodWait and Retry-After are waited out
and the load goes on by itself, also after a restart (the progress is saved). The Items cell shows
"loading all… N read" meanwhile, and the home page lists the sources being read. RSS feeds only offer their latest entries, so they have no Load all.

## Available

**Available** (main menu, every user) lists what the sources have indexed, newest first, 100 lines
per page. A series with several releases is **one line**: its poster and its name; the arrow
before it opens its releases under it (sorted by season and episode), click again to close them. Everything else (movies, albums, books, games, a series with a
single release) is a line per release. Releases are grouped by the series they were identified as,
so the same series under a translated title or with and without its year is still one line; a
series not identified yet is grouped by its title.

The column headers are the filters: release (title, full-text), type (series, movie, book, music or game), quality,
video codec, audio, language, subtitles, source (with its item count) and library; choosing a value applies it at once and
**None** lists the items where that column is empty. Filters combine, also inside an opened series, and are kept in the address, so a
filtered view can be bookmarked; **Clear filters** resets them.

**Library** shows what you already have, in green:

| Mark | Meaning |
| --- | --- |
| Green line, **In library** | A movie, album, book or game whose file is in the library; an episode (or a season pack) whose episodes are all on disk; a series line whose series is in the library. |
| **Wanted** (amber) | A movie, album, book or game of the library without its file yet. |
| **Missing** (amber) | An episode of a series in the library that is not on disk. |

The **Library** filter keeps only the titles of your library (**In library**) or leaves them out
(**Not in library**, to find what is new). It works on identified releases: a release not identified
yet is never counted as in the library.

Identified releases show what they are, with a small poster (TMDB's smallest size, loaded as it
comes into view) and their **name in the library language** (the library's own name when you have
the title, else TMDB's translation, else the provider's English title; translations are asked
for the titles on screen and cached a week). The name opens the title's page **in arrgo**: its page
in your library, or its add page (the title with its overview and the Add button, as Sonarr and
Radarr show a series before adding it). Releases not identified show what the parser read.
Episodes show only the episode: `S05E01 · Gala 1`, with the episode's title in the library when
the series is there, else the one in the release name (`Gran hermano VIP - S05E01 - Gala 1
[720p h264]`), or just `S05E01`, `Episode 12` or `Season 3`. A series with a single release shows
its name with the episode under it. The raw release name shows when you hover the line; ↗ opens
the release at its source. See [Identification](identification.md).

The icons at the end of each row (every user, viewers too) act on an identified release:

- **Download** (arrow into a tray) sends this very release to the download client. Its title is added to the library
  first when it is not there; a series is added without monitoring its other episodes, so only
  what you download from here is fetched. An episode goes to that episode, a season pack to its
  season.
- **Whole series** (stacked seasons; series only) adds the series with every season monitored (or, already in the
  library, monitors every episode) and searches everything missing: what the sources have is
  downloaded now, the rest as it shows up.

A release not identified yet offers **Search** (magnifier), which opens the search with its title,
limited to its type (a movie is looked up among movies only).

## Minimum seeding (private trackers)

Torrent sources (**Torznab**, **RSS feed** and **Web site**) have a **Minimum seeding (days)**
field, for trackers that ban accounts removing a torrent too soon (hit and run). With e.g. `7`:

- arrgo asks qBittorrent to seed each torrent of that source 7 days (its seeding time limit for that
  torrent, with no ratio limit that could stop it sooner); a longer *Seeding time limit* of the
  client wins;
- **Remove torrents after seeding** never removes it before it has seeded 7 days, even when
  qBittorrent stopped it earlier (paused by hand, for instance);
- a download that failed or was cancelled after it finished downloading stays in qBittorrent too,
  and is removed once it has seeded 7 days (it is no longer in arrgo's queue meanwhile);
- the minimum is saved with each download when it is grabbed: lowering it later does not shorten
  the seeding of what is already downloading; raising it does lengthen it.

The seeding time is what qBittorrent reports (time actually seeding; older versions without it: time
since the download finished). Empty or `0`: no minimum. The Jackett and Prowlarr imports below ask
for it once for every torrent indexer they add. Usenet sources have no such field.

## Torznab (Jackett, Prowlarr) and Newznab

| Field | Meaning |
| --- | --- |
| URL | The Torznab/Newznab endpoint. arrgo appends `api` when the URL does not end in `/api`. Jackett: `http://jackett:9117/api/v2.0/indexers/<id or all>/results/torznab/`. Prowlarr: `http://prowlarr:9696/<id>/api` (or import them all, see below). |
| API key | The indexer's (or Jackett's/Prowlarr's) API key. |
| Categories | Comma separated categories polled: `2000` movies, `5000` TV, `3000` audio, `7000` books (sub-categories like `2040` also work). |
| Media kind | Forces the kind of every item; empty guesses it from the category and the title. |
| Language of its releases | Everything the source has is in this language (a Spanish tracker, a French channel): it applies to the releases whose names do not say theirs (the parser reads those as English); a name that says another language or *multi* keeps it. Used by the language filter of Available and the profiles' preferred languages. Changing it parses again what the source already indexed. |
| Read every | Minutes between reads (minimum 15, default 120). Sources with the same interval are read at the same moment, aligned to the clock, so the disks wake once per cycle. |

**Test** asks the endpoint for its capabilities (`t=caps`) and shows the indexer's error if any
(for example a wrong API key).

Active searches use the best mode the indexer supports: `t=movie` with `imdbid`/`tmdbid` for movies,
`t=tvsearch` with `tvdbid`, season and episode for TV, `t=music` and `t=book`, or a plain text search.

Newznab sources produce NZB releases, which need a usenet download client (planned).

### Every indexer of Jackett at once

The Torznab page (and the RSS page) has **Add every indexer of Jackett**: enter the address of
Jackett (`http://jackett:9117`, or any address copied from Jackett) and its API key (top right of its
dashboard), and choose how each indexer is added:

- **Torznab indexer** (recommended): its new releases are read every cycle and it is **searched** when
  you look for something.
- **RSS feed**: only its new releases are read; it is never searched, so older releases are not found.

arrgo asks Jackett for its configured indexers (the Torznab `t=indexers` query, with the API key)
and adds one source per indexer, named like it in Jackett, with the categories given. Indexers
already added the same way are skipped, so run it again after adding indexers to Jackett; once one
Jackett source exists, its address and key are remembered (leave the key empty).

Jackett's `all` address cannot be added as a Torznab source: it reads every indexer as one source,
which cannot be disabled or deleted indexer by indexer. A source that already reads it is disabled
by the import (Torznab mode), so nothing is read twice; delete it when you no longer need it.

### Every indexer of Prowlarr at once

The Torznab, Newznab and RSS pages have **Add every indexer of Prowlarr**: enter the address of
Prowlarr (`http://prowlarr:9696`, with its URL base if it has one, or the Torznab address of any of
its indexers) and its API key (Settings → General → Security in Prowlarr), and choose:

- **As in Prowlarr** (recommended): each torrent indexer becomes a **Torznab** source and each usenet
  indexer a **Newznab** source, at `http://prowlarr:9696/<id>/api`, read and searched. Indexers
  disabled in Prowlarr are added disabled.
- **RSS feed**: one feed per indexer (an empty search of its newest releases in the categories
  given, with the key in the address); usenet feeds are marked as NZB.

arrgo lists the indexers with Prowlarr's API (`/api/v1/indexer`). Indexers already added the same
way are skipped, so run it again after adding indexers to Prowlarr; a name another source already
has gets "(Prowlarr)" or "(RSS)". Once one Prowlarr source exists, its address and key are
remembered (leave the key empty).

Each source in the table of its kind has **Disable** / **Enable**: a disabled source is no longer
read nor searched, and what it indexed stays. **Delete** removes it with what it indexed.

## Telegram channels

Public and private channels, each read with one of your Telegram user accounts. See [Telegram](telegram.md).

## Web sites (custom connector)

**Web site (custom connector)** reads any site that lists downloads (a tracker, a forum, a blog)
with CSS selectors, without code:

| Field | Example | Meaning |
| --- | --- | --- |
| Site address | `https://site.example` | The only thing to change when the site moves to another domain. |
| Latest releases path | `/torrents?page={page}` | The listing read every cycle; `{page}` enables **Load all**. Empty: only searched. |
| Search path | `/search?q={query}` | Used by active searches. Empty: never searched. |
| Release selector | `table.torrents tr` | One release in a listing. |
| Title selector | `a.name` | Inside the release (empty: the text of the release page link). |
| Release page selector | `a.name` | The link to the release's page; its address identifies the release. |
| Download selector | `a[href^="magnet:"], a[href$=".torrent"]` | Magnet, `.torrent` or file link. |
| The download link is on the release page | | Each new release's page is read to find the download link (at most 50 per read). |
| Size, date selectors | `td.size` | Optional. |

Magnets go to the torrent client, `.torrent` links are fetched by arrgo and sent to it, any other
link is downloaded directly. Pages are fetched with the browser fingerprint and, behind Cloudflare
or a captcha, through the solver (see below). **Test** reads the listing and fails when no release
is found, which usually means a selector is wrong.

## Digital libraries

**Digital library** searches a library on demand for wanted books (libraries are not read in full)
and downloads their files directly, best format first (`epub,mobi,pdf` by default):

| Library | What it offers |
| --- | --- |
| `gutenberg` | Project Gutenberg's public domain books, through the Gutendex API. |
| `internetarchive` | Internet Archive texts that have a free download (lending-only books are left out). |

**Address** points a library at a mirror or a new address. Each library is a connector written for
its API in `internal/source/library`: adding one is a value in that folder plus one line in its
list (see [development](development.md)).

## YouTube

**YouTube channel or playlist** indexes the videos of a channel (`https://www.youtube.com/@name`)
or playlist: the newest ones every cycle (**Videos per read**, 50 by default) and the whole channel
with **Load all**. With the address empty, the source only searches YouTube. Releases are named
"Channel - Video title"; set the source's **Media kind** when the channel publishes series or
movies so they match your library. Videos are downloaded by the built-in YouTube module (see
[download clients](download-clients.md)). Listings and downloads use `yt-dlp`, included in the
image; a newer `yt-dlp` put in `/config/tools/` takes precedence.

## RSS

Any RSS feed whose items link to `.torrent` files, magnets or NZBs. RSS feeds cannot be searched;
they only feed the index on every poll. Tick **Items are NZB files** for usenet feeds.

The RSS page also has **Add every indexer of Jackett** (see above), with **RSS feed** chosen: one
feed per Jackett indexer, the same address as Jackett's **Copy RSS Feed**. **Add every indexer of
Prowlarr** does the same for Prowlarr.

## Polling, errors and back-off

- The cursor of each source (newest publication time seen) is stored, so a poll only processes what
  is new; GUIDs deduplicate anyway.
- After an error the source waits 1 minute, then doubles the wait on each failure up to 6 hours.
  `Retry-After` from the indexer is honoured. The error is shown in **Settings → Download sources**.
- On start-up every source is polled at once (catch-up).
- Items that match nothing in the library are removed after `index.retention_days` (180).
- A source on the internet (an indexer, a feed, a web site) cannot make arrgo fetch addresses of
  your local network: releases whose download or page link points to a local address (a private
  IP, `localhost`, a name without a dot or under `.local`/`.lan`…) are dropped, unless the link is
  on the source's own host. A source that is itself on the local network (your Jackett or
  Prowlarr) is trusted. Only `http`, `https` and magnet links are followed, and a direct download
  stops at 200 GB.

## Cloudflare and trawl

Every request to a source (and every `.torrent` or direct download) goes through arrgo's fetcher:

1. **Tier 1**: an HTTP client with the TLS and HTTP/2 fingerprint of Chrome
   (`bogdanfinn/tls-client`) and a Chrome user agent. Many sites that block Go's default client
   answer it like a browser.
2. **Tier 2**: when the answer is a Cloudflare or DDoS-Guard challenge (403/503/429 with the
   challenge page), arrgo asks a FlareSolverr-compatible solver to open the page in a real browser.
   arrgo uses **trawl** for this (`solver.url: http://trawl:8191/v1`), which also solves captchas;
   it is the only solver arrgo supports.
3. The cookies (`cf_clearance`...) and the user agent of the solved challenge are stored per domain
   in `cache.db` for 30 minutes and reused by tier 1, so the solver only runs when the clearance
   expires. After solving, arrgo retries the original request with the cookies to get the raw
   RSS/XML instead of the browser's rendering.

Without `solver.url`, challenged sources fail with the challenge error in **Settings → Download sources**.
**Settings → Health** warns when the solver is not reachable.
