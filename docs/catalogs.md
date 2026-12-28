# Metadata providers and local catalogs

**Settings → Metadata providers** has two tabs: **Metadata providers** (who knows every movie, series, episode,
album and book: arrgo learns from them what exists, recognises your library and the releases of your
sources, and finds what you add) and **Sources** (indexers, RSS, Telegram channels: where releases come
from, see [sources](sources.md)).

**Metadata providers** shows one tile per provider: first the local catalogs (IMDb, TMDB, MusicBrainz and
Open Library), then the [live providers](#live-providers) grouped by kind. A green
border means connected (with its state: titles stored, indexing, updating); a grey tile with
**Click to connect** means it is not; a red border means its last run or call failed. Clicking a tile opens its panel below the tiles.

Connecting a provider downloads its complete catalog to this server. Titles found in your sources are
then recognised locally, without asking the provider every time, and arrgo can use its shared TMDB key.
The setup offers the catalogs before the library folders (IMDb, MusicBrainz and Open Library ticked by default); the library scan of
each kind waits until its catalog's first indexing ends.


While a catalog is at work, the **home page** (section **Working on…**) shows it with what it is
doing — *indexing*, *updating*, *importing*, *backing up* or *uploading to GitHub* — and a
progress bar. One waiting for another catalog's turn is listed under **Next:** with what it will
do, e.g. *MusicBrainz (backing up)*.

**Skip** (administrators, on the home page and in the catalog's panel) stops an indexing or an
update, running or waiting its turn; backups, imports and uploads cannot be skipped. What was
stored so far is kept (an interrupted TMDB indexing continues from there). A skipped first
indexing does not start again by itself, not even when arrgo restarts: **Start first indexing**
runs it. A skipped update waits a full interval (a day for most catalogs) before the schedule
runs it again, or **Update now** runs it at once. The panel says when it was skipped.

The bar shows the share done and
left, the step (IMDb reads three dataset files and then writes the series: "Step 2 of 4"), and an
estimate of the time left from the pace so far. Dumps (IMDb, MusicBrainz, Open Library) count the
bytes read, TMDB the titles fetched, the Retro games catalog its platforms; TVmaze and AniList do
not say how many titles they have: their bar moves without a percentage and counts the titles read
so far, live, with the pace (*about 600 a minute*) once it can tell; before the first page arrives
it says *Starting…*. The catalog's panel in Metadata providers shows the same bar. Once everything is downloaded and read, the catalog still has work: it shows **Downloaded ·
finishing** with a moving bar and what it does now, *saving the last titles* and then *removing
the titles the provider no longer has* (minutes on a big catalog), instead of a frozen 100%. Then
come its automatic backup and upload to GitHub when they are due (*backing up*, *uploading to
GitHub*); **Upload now** in Settings → Backups works as soon as the run ends. The section refreshes every 5 seconds while the tab is visible and disappears at the end. It
also lists the [library scans](library.md#what-a-scan-does) running and says when the work is
paused because the machine is busy.

## Catalogs

The **Retro games** catalog (games of about 40 retro platforms, from libretro-database) is keyless and
indexed once you turn it on; it also verifies imported ROMs. See
[games](games.md).

By default every catalog downloads **everything** the provider has; each one has a filter to make it
smaller.

| Provider | Kinds | Everything is | First indexing downloads | Database (everything) | Updated | Key |
| --- | --- | --- | --- | --- | --- | --- |
| IMDb | movies, series and episodes | ~1.3 M titles, ~9 M episodes, rated or not | about 800 MB (public datasets) | 3.2 GB (measured) | daily | none |
| TMDB | movies and series | ~1.3 M titles | ID lists (30 MB) and one API call per title (~10 h) | 2 to 4 GB | daily | your own TMDB key |
| MusicBrainz | albums, EPs, singles… | ~4 M release groups | about 1.2 GB (JSON dumps) | 2 to 3 GB | twice a week | none |
| Open Library | books and authors | ~40 M works | about 4.7 GB (monthly dumps) | 15 to 25 GB | daily changes | none |

The downloads are read as they arrive and are not kept: only the databases stay, in
`/config/meta-<provider>.db`. With every catalog complete, plan for about 25 to 40 GB, most of it Open
Library. The page shows the free space where `/config` lives. These sizes are estimates: the status of
each catalog shows its real size on disk.

To connect a provider, click its tile:

1. Adjust its filter if you want a smaller catalog:
   - IMDb: **Minimum IMDb votes**, 0 = everything, also unrated titles (`catalog.imdb_min_votes`).
     **Titles in the library language** (on by default; only with a library language other than
     English) adds each title's names in that language from IMDb's `title.akas` (its titles marked
     with the language or given in a country of it, the language's own country first; about 450 MB
     more to download): they are searched and identified, and the first one is shown. Changing the
     library language or this option imports the catalog again at its next update.
     1000 keeps only well-known titles.
   - TMDB: **Minimum TMDB popularity**, 0 = everything (`catalog.tmdb_min_popularity`). Each title is
     one API call: 5 keeps about 5% of the titles and takes minutes instead of hours. arrgo asks 16
     titles at a time and 36 a second, 10% below TMDB's limit ("somewhere in the 40 requests per
     second range", with up to 20 connections); when TMDB still answers *too many requests* every
     request waits the time it asks. A title whose request times out or gets a server error is
     asked again up to 4 times (after 2, 4, 8 and 16 seconds); one still failing is skipped with a
     warning in the log, and the run goes on (it is fetched again the next time it changes at
     TMDB). Only when 50 titles in a row fail (TMDB down), or TMDB refuses the key, does the run
     stop with the error. With a limit per second, the whole catalog (well over a
     million titles) still takes about 10 hours; the minimum popularity is what makes it short.
   - MusicBrainz: **Only albums and EPs** (off = everything, `catalog.musicbrainz_types`).
   - Open Library: **Only books with a cover** (off = everything, `catalog.openlibrary_require_cover`);
     on, the catalog is about 10 times smaller.
   MusicBrainz and Open Library also offer **Download it already indexed** (ticked): see
   [prebuilt catalogs](#prebuilt-catalogs).
2. Press **Connect**. It asks for confirmation, saves the choices and starts the first indexing in the
   background: minutes for IMDb, hours for Open Library or a complete TMDB. The status shows the titles stored so far and
   refreshes every 5 seconds. An interrupted TMDB indexing continues where it stopped; the dump-based
   ones start their pass again.
3. Once indexed, the catalog updates itself on the provider's schedule. **Update now** runs one at once.
   If an update fails, the error is shown and the automatic updates wait until you save or update by hand.
4. **Disconnect** turns the catalog off: it stops updating and is no longer used. Its database stays on
   disk, so connecting again needs no new download.

TMDB is different: its panel asks for your own key, and **Connect** with only the key uses TMDB live
for each search. Tick **Also download the whole TMDB catalog** (or use **Download the TMDB catalog**
once connected) to download every title with your key.

Memory stays small with complete catalogs: dumps are read as streams and written to disk every few
thousand rows; IMDb's series and 9 million episodes go through a temporary file next to the catalog
(`meta-imdb.db.scratch`, deleted at the end). Measured on a laptop: the complete IMDb catalog (911,143
movies and 381,129 series with their episodes) imported in 12 to 16 minutes with a peak of about 185 MB
of memory; the catalog takes 3.2 GB and the temporary file, up to 1.1 GB during the import, is deleted.

### Machine load

Indexing complete catalogs takes hours and works the CPU and the disk hard, so arrgo keeps it from
saturating the machine:

- **One catalog at a time.** Catalogs started together (the setup, `catalog.autostart`, turning the
  debug mode off) index, update or import one after the other. Backups have a turn of their own:
  a catalog is backed up while another one indexes (one at a time among the backups; the automatic
  backup after an update lets the next catalog index meanwhile). On the home page the waiting ones have no bar: they
  are listed in a *Next:* line under the one indexing, in the order they will run; in Settings ›
  Metadata providers they show *Waiting for another catalog to finish*.
- **Pauses while the machine is busy.** Between batches of titles, arrgo looks at how long the
  machine's tasks waited for CPU, disk or memory in the last 10 seconds (Linux pressure information)
  and at the memory free. Over the limits, the indexing pauses (*Paused while the machine is busy
  (disk pressure 63%)*) and goes on once the machine is well under them. The same applies to library
  scans and file probes, the identification of releases, loading a whole source and re-parsing names.
  The limits are `limits.*` in the [configuration](configuration.md); `limits.enabled: false` turns
  the pauses off.
- **Library scans slow down before they pause.** A scan checks the machine before each folder it
  lists (listing a big library stats every file, which loads a NAS) and before each new or changed
  file it reads; so does the quality check of the files. From half a limit on it waits a little
  between files (up to half a second at the limit) instead of running flat out until it stops: the
  pressure is an average of the last 10 seconds, so work that only stopped at the limit would push
  the machine past it first.
- **Low priority helpers.** ffprobe (reading the real quality of library files) and yt-dlp run at low
  CPU priority (nice 10) and in the idle disk class, so they only use what the machine has left.
- **A CPU kept free.** Release names are parsed on every CPU but one (`limits.workers`).

The readings are of the whole machine, also from inside a container, so other programs that load it
(a media server transcoding, a backup) pause arrgo's indexing too. Downloads and the web pages are
never paused.

The IMDb catalog also carries TMDB ids (from Wikidata), so movies and series found there open their TMDB
details directly.

## Prebuilt catalogs

Indexing MusicBrainz takes a while and Open Library hours, so arrgo publishes both **already
indexed**, rebuilt every week from the same dumps:

| Provider | Prebuilt with | Why only these |
| --- | --- | --- |
| MusicBrainz | every release group | MusicBrainz data is CC0 |
| Open Library | books with a cover | Open Library data is open; the complete catalog is too big for the build |

IMDb and TMDB are not published: their terms do not allow redistributing their data (IMDb indexes
in minutes anyway, and the TMDB catalog uses your own key).

To use one, keep **Download it already indexed** ticked when you connect the provider (or **Download it
prebuilt** in the setup; **Download prebuilt catalog** in the panel of a connected catalog not indexed yet). arrgo downloads the compressed database, checks the SHA-256 of every part and of the
database, and installs it in the background; the status shows the progress. While it installs it
needs about **twice the database's size free** where `/config` lives (the download, then SQLite's
write-ahead log). The catalog's filter is set to the one it was built with, and from then on it
updates itself from the provider like an indexed catalog. If nothing is published yet or the download
fails, arrgo indexes the provider's dumps instead.

They are downloaded from `https://github.com/macklus/arrgo/releases/download/catalog-<provider>/`
(`catalog.prebuilt_url` in [configuration](configuration.md); empty turns them off).

## At start-up

Catalogs can be turned on without the web, for example in a Docker deployment:

```yaml
environment:
  ARRGO_CATALOG_AUTOSTART: musicbrainz,openlibrary
```

At start-up arrgo enables the catalogs listed in `catalog.autostart` and starts their first indexing:
the prebuilt catalog when one is published, the provider's dumps otherwise. The library scan of their
kinds waits for it, as after the setup. A catalog an admin has already turned on or off in the web is
left as the admin set it.

A first indexing (or prebuilt download) cut by a restart starts again by itself, the same way it was
started. One that failed waits for an admin: see its panel in **Metadata providers**.

## TMDB key

arrgo's release images include a shared TMDB key, but it is only used when a local movies and TV catalog
(IMDb or TMDB) is enabled: titles are then found locally and TMDB is only asked for the details of what
you add or open. **Without a local catalog, use your own key**: every search goes to TMDB. The TMDB
catalog always needs your own key, because downloading it calls the API once per title.

Your own key is set in the panel of the **TMDB** tile (or `tmdb.api_key` / `ARRGO_TMDB_API_KEY`)
and always takes precedence. How to request one: [getting started](getting-started.md#your-own-tmdb-key-optional).

## Live providers

Below the catalogs, **Live providers** are asked over the internet when needed. None needs a key, so they
are **connected from the first start** (turn that off with `catalog.live_providers: false`); an admin
can **Disconnect** any of them in its panel, and **Connect** it again. No restart is needed.

They play one of two roles:

- **Search**: finds titles and gives their details. Asked after the local catalogs and TMDB, only when
  they find nothing. To search one provider directly, start the search on an **Add** page with its
  name: `tvmaze: Severance`, `anilist: Frieren`, `deezer: Nirvana - Nevermind`,
  `bookbrainz: The Dispossessed`. Items added from it keep its id (`tvmaze:82`), and series added from
  TVmaze or AniList refresh their episodes from it.
- **Enrich**: adds to what other providers found, whenever an item is added or refreshed: popularity
  or missing ids. It never replaces what the main provider gave.

| Provider | Kinds | Role | Local copy | Adds |
| --- | --- | --- | --- | --- |
| TVmaze | series | search | yes | Series with every episode and air date, IMDb and TVDB ids |
| AniList | anime | search | yes | Anime series and films: romaji, English and native titles, cover, MAL id |
| Anime-Lists | anime | enrich | whole file, daily | AniDB ↔ TVDB ↔ TMDB ↔ IMDb ↔ MAL ↔ AniList ids |
| Deezer | music | search | no | Albums with large covers, track count, label, genres |
| ListenBrainz | music | enrich | no | Popularity: total listens and listeners |
| BookBrainz | books | search | no | Open book data from MetaBrainz |
| Steam | games | search | no (no keyless app list) | PC games with dates, genres, developer, platforms |
| Wikidata (games) | games | search | no | Games of every platform with their platforms, Steam and IGDB ids |
| Wikidata | all | enrich | no | Missing cross ids (IMDb, TMDB, TVDB, MusicBrainz, Open Library, anime ids) |

### Rate limits

Every provider with a published limit is asked 10% below it, and several calls run at a time
where waiting for each answer was what made it slow; when a provider still answers "too many
requests", every call to it waits the time it asks for.

| Provider | Published limit | arrgo |
| --- | --- | --- |
| TMDB (local catalog) | about 40 a second, 20 connections | 36 a second, 16 at a time |
| TVmaze | 20 calls every 10 s | 1.8 a second, 3 pages at a time |
| AniList | 90 a minute (30 while degraded) | 90% of the limit each answer announces (`X-RateLimit-Limit`); 3 pages at a time |
| Open Library | 1 a second without a contact e-mail (3 with one) | 0.9 a second; changed works 3 at a time |
| MusicBrainz (live) | 1 a second | 0.9 a second |
| Retro games (GitHub files) | none published | 4 platforms at a time |

Open Library would allow 3 calls a second to clients whose User-Agent carries a contact e-mail.
arrgo's carries none: it is the same for every installation, and your address is not sent to
third parties unless you ask.

### Local copies

**TVmaze** and **AniList** list their whole catalogue page by page, so arrgo keeps a **local copy**:
every show TVmaze knows (about 90,000, a few minutes) and every anime on AniList (about 20,000: about 5
minutes at its usual 90 calls a minute, about 16 while it runs degraded at 30). The copy is made only when you turn it on (**Keep a local copy** in the provider's panel), is read again every day (TVmaze) or
week (AniList), and answers searches without asking the API; episodes and details are still asked live,
and the copy answers if the API fails. Library scans do not wait for these copies. A copy whose
first indexing failed is tried again with **Update now**. arrgo keeps 10% below the
providers' rate limits and, when one still answers "too many requests", every call to that
provider waits the time it asks for, then goes on. Their state, an
**Update now** button and **Turn off the local copy** / **Keep a local copy** are in the provider's
panel. Anime-Lists downloads its whole mapping file (7.5 MB) once a day.

The others offer no practical copy: Wikidata's dumps weigh hundreds of GB, BookBrainz publishes only
PostgreSQL dumps, and Deezer and ListenBrainz have no download for this.

### Tiles

A **green** border means connected, a **grey** tile means not connected, and a **red** border means it
failed: the last indexing of a catalog or copy, or the last call to a live provider (its panel shows the
error and when; the next successful call clears it).

Notes:

- AniList is for non-commercial use only. TVmaze data is CC BY-SA: arrgo names it in its panel and here.
- Answers are cached (searches a day, details a week).
