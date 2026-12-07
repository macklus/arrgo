# Media providers and local catalogs

**Settings → Connectors** has two tabs: **Sources** (indexers, RSS, Telegram channels: where releases
come from, see [sources](sources.md)) and **Media providers** (who knows every movie, series, album and
book).

On **Media providers** you can download a provider's complete catalog to this server. Titles found in
your sources are then recognised locally, without asking the provider every time, and arrgo can use its
shared TMDB key.

## Catalogs

| Provider | Kinds | First indexing downloads | Database | Updated | Key |
| --- | --- | --- | --- | --- | --- |
| IMDb | movies, series and episodes | about 800 MB (public datasets) | 1 to 2 GB | daily | none |
| TMDB | movies and series | ID lists (30 MB) and one API call per title | 0.5 to 1 GB | daily | your own TMDB key |
| MusicBrainz | albums and EPs | about 1.2 GB (JSON dumps) | about 1 GB | twice a week | none |
| Open Library | books and authors | about 4.7 GB (monthly dumps) | 1 to 3 GB | daily changes | none |

The downloads are read as they arrive and are not kept: only the databases stay, in
`/config/meta-<provider>.db`. With every catalog, plan for about 4 to 6 GB. The page shows the free space
where `/config` lives.

For each provider:

1. Tick **Download this catalog** and adjust its filter, then **Save**:
   - IMDb: **Minimum IMDb votes** (default 1: everything with a rating; `catalog.imdb_min_votes` in
     config.yaml). Higher values keep only well-known titles and a smaller database.
   - TMDB: **Minimum TMDB popularity** (default 5). Each title is one API call, so a lower value takes
     much longer.
   - Open Library: **Only books with a cover** (default on). Open Library has about 40 million works and
     most without a cover are stubs.
2. Press **Start first indexing**. It asks for confirmation, then runs in the background: minutes for
   IMDb, up to hours for Open Library or TMDB. The status shows the titles stored so far and refreshes
   every 5 seconds.
3. Once indexed, the catalog updates itself on the provider's schedule. **Update now** runs one at once.
   If an update fails, the error is shown and the automatic updates wait until you save or update by hand.

The IMDb catalog also carries TMDB ids (from Wikidata), so movies and series found there open their TMDB
details directly.

## TMDB key

arrgo's release images include a shared TMDB key, but it is only used when a local movies and TV catalog
(IMDb or TMDB) is enabled: titles are then found locally and TMDB is only asked for the details of what
you add or open. **Without a local catalog, use your own key**: every search goes to TMDB. The TMDB
catalog always needs your own key, because downloading it calls the API once per title.

Your own key is set in the **TMDB key** box of the same tab (or `tmdb.api_key` / `ARRGO_TMDB_API_KEY`)
and always takes precedence. How to request one: [getting started](getting-started.md#your-own-tmdb-key-optional).
