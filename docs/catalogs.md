# Media providers and local catalogs

**Settings → Connectors** has two tabs: **Sources** (indexers, RSS, Telegram channels: where releases
come from, see [sources](sources.md)) and **Media providers** (who knows every movie, series, album and
book).

The setup offers the catalogs before the library folders (IMDb ticked by default); the library scan
of each kind waits until its catalog's first indexing ends. On **Media providers** you can download a provider's complete catalog to this server. Titles found in
your sources are then recognised locally, without asking the provider every time, and arrgo can use its
shared TMDB key.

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

For each provider:

1. Tick **Download this catalog**, adjust its filter if you want a smaller catalog, then **Save**:
   - IMDb: **Minimum IMDb votes**, 0 = everything, also unrated titles (`catalog.imdb_min_votes`).
     1000 keeps only well-known titles.
   - TMDB: **Minimum TMDB popularity**, 0 = everything (`catalog.tmdb_min_popularity`). Each title is
     one API call: 5 keeps about 5% of the titles and takes minutes instead of hours.
   - MusicBrainz: **Only albums and EPs** (off = everything, `catalog.musicbrainz_types`).
   - Open Library: **Only books with a cover** (off = everything, `catalog.openlibrary_require_cover`);
     on, the catalog is about 10 times smaller.
2. Press **Start first indexing**. It asks for confirmation, then runs in the background: minutes for
   IMDb, hours for Open Library or a complete TMDB. The status shows the titles stored so far and
   refreshes every 5 seconds. An interrupted TMDB indexing continues where it stopped; the dump-based
   ones start their pass again.
3. Once indexed, the catalog updates itself on the provider's schedule. **Update now** runs one at once.
   If an update fails, the error is shown and the automatic updates wait until you save or update by hand.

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

To use one, press **Download prebuilt catalog** on its card (or keep **Download it prebuilt** ticked
in the setup). arrgo downloads the compressed database, checks the SHA-256 of every part and of the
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
started. One that failed waits for an admin: see its card in **Media providers**.

## TMDB key

arrgo's release images include a shared TMDB key, but it is only used when a local movies and TV catalog
(IMDb or TMDB) is enabled: titles are then found locally and TMDB is only asked for the details of what
you add or open. **Without a local catalog, use your own key**: every search goes to TMDB. The TMDB
catalog always needs your own key, because downloading it calls the API once per title.

Your own key is set in the **TMDB key** box of the same tab (or `tmdb.api_key` / `ARRGO_TMDB_API_KEY`)
and always takes precedence. How to request one: [getting started](getting-started.md#your-own-tmdb-key-optional).
