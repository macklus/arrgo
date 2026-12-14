# Metadata providers and local catalogs

**Settings → Providers** has two tabs: **Metadata providers** (who knows every movie, series, episode,
album and book: arrgo learns from them what exists, recognises your library and the releases of your
sources, and finds what you add) and **Sources** (indexers, RSS, Telegram channels: where releases come
from, see [sources](sources.md)).

**Metadata providers** shows one tile per provider: first the local catalogs (IMDb, TMDB, MusicBrainz and
Open Library), then the [live providers](#live-providers) grouped by kind. A green
border means connected (with its state: titles stored, indexing, updating, failed); an amber border and
**Click to connect** mean it is not. Clicking a tile opens its panel below the tiles.

Connecting a provider downloads its complete catalog to this server. Titles found in your sources are
then recognised locally, without asking the provider every time, and arrgo can use its shared TMDB key.
The setup offers the catalogs before the library folders (IMDb ticked by default); the library scan of
each kind waits until its catalog's first indexing ends.

## Catalogs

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
     1000 keeps only well-known titles.
   - TMDB: **Minimum TMDB popularity**, 0 = everything (`catalog.tmdb_min_popularity`). Each title is
     one API call: 5 keeps about 5% of the titles and takes minutes instead of hours.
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

Below the catalogs, **Live providers** are asked over the internet when needed, without downloading a
catalog. They are all free; some need a free key or account from their site. Each tile opens a panel
with what it adds, its conditions, the fields it needs and a link to get the key. **Connect** switches it
on (saving the key); **Save** changes the key (leave a key field empty to keep the saved one);
**Disconnect** switches it off and keeps the key. No restart is needed. Keys are stored in the database
(`provider.<name>.<field>` settings) and never shown again.

They play one of three roles:

- **Search**: finds titles and gives their details. Asked after the local catalogs and TMDB, only when
  they find nothing. To search one provider directly, start the search on an **Add** page with its
  name: `tvmaze: Severance`, `anilist: Frieren`, `discogs: Nirvana - Nevermind`,
  `hardcover: Le Guin - The Dispossessed`. Items added from it keep its id (`tvmaze:82`), and series
  added from TVmaze or an anime provider refresh their episodes from it.
- **Enrich**: adds to what other providers found, whenever an item is added or refreshed: artwork,
  ratings, genres, popularity or missing ids. It never replaces what the main provider gave.
- **Lists**: Trakt feeds import lists (**Settings → Import lists**: Trakt list, watchlist, popular and
  trending). Only public lists and watchlists: no Trakt login.

| Provider | Kinds | Role | Needs | Adds |
| --- | --- | --- | --- | --- |
| TVmaze | series | search | nothing | Series with every episode and air date, IMDb and TVDB ids |
| OMDb | movies, series | enrich | free key (1,000 calls a day) | IMDb, Rotten Tomatoes and Metacritic ratings, rating, awards |
| Trakt | movies, series | lists | free app client id | Import lists from public Trakt lists, watchlists and charts |
| AniList | anime | search | nothing | Anime series and films: romaji, English and native titles, cover, MAL id |
| MyAnimeList | anime | search | free client id | Anime series and films with episode counts |
| AniDB | anime | search | registered client name and version | Anime with every episode (absolute numbers) |
| Anime-Lists | anime | enrich | nothing | AniDB ↔ TVDB ↔ TMDB ↔ IMDb ↔ MAL ↔ AniList ids |
| Discogs | music | search | free personal token | Albums (masters and releases), label, catalogue number |
| Deezer | music | search | nothing | Albums with large covers, track count, label, genres |
| Last.fm | music | enrich | free key | Genres (top tags), listeners and plays, album summary |
| TheAudioDB | music | enrich | key (free test key `123`) | Album covers, disc art, artist fanart, description |
| ListenBrainz | music | enrich | nothing | Popularity: total listens and listeners |
| Google Books | books | search | nothing (key optional) | Books by title, author or ISBN, also in Spanish |
| Hardcover | books | search | free account token | Books with their series and position, editions, genres |
| BookBrainz | books | search | nothing | Open book data from MetaBrainz |
| Fanart.tv | movies, series, music | enrich | free personal key | Logos, clear art, banners, backgrounds, posters, disc art |
| Wikidata | all | enrich | nothing | Missing cross ids (IMDb, TMDB, TVDB, MusicBrainz, Open Library, anime ids, Discogs) |

Notes:

- Several are **non-commercial** only (AniList, MyAnimeList, AniDB, Last.fm, OMDb, Trakt); their panels
  say so. TVmaze data is CC BY-SA and Discogs and Fanart.tv ask to be credited: arrgo names them in
  their panels and here.
- **AniDB** bans clients that ask too often: arrgo waits 2 s between calls and downloads its title
  list at most once a day. Register a client name at anidb.net (HTTP API) before connecting it.
- Hardcover tokens expire every year; paste a new one in its panel.
- Answers are cached (searches a day, details a week), so connecting many providers does not slow
  down normal use.
