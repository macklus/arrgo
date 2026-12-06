# Packs

Packs let a group of friends share work: what a Telegram channel contains (**index packs**) and
provider metadata (**metadata packs**, see the second part). A pack is a `tar.zst` file with a
`manifest.json` and an `items.ndjson`, and the manifest is signed with the publisher's ed25519 key.
The database itself is never shared.

## Your publisher identity

On first start arrgo creates a signing key in `/config/keys/ed25519` (back it up: it is your
identity as a publisher). **Settings → Packs** shows your publisher name (editable; default
`arrgo@<hostname>`) and the key **fingerprint**. Friends compare the fingerprint over a channel they
trust before trusting your packs.

## Index packs

An index pack holds the items of one Telegram channel: release names, sizes, dates and message
references `tg://<channel_id>/<message>`. Channel ids are global; **access hashes are not included**
(they belong to each account), so every friend must be able to read the channel with their own
account.

### Export

**Settings → Packs → Export an index pack**: choose a Telegram source and either *Full* (everything
indexed) or a *delta* (only what was indexed after your previous export). The file lands in
`/config/packs/outgoing/index-<channel>-<from>-<to>.tar.zst` and can be downloaded from the list.

Distribution:

- tick **Post it to the channel** (or press **Post to the channel** later): the pack is uploaded to the
  channel itself with the `#arrgo-index` tag; the account needs permission to post there;
- or give the file to your friends, or put it on any web server and share the URL.

### Import

- **Settings → Packs → Import an index pack**: upload the file or give its URL.
- Packs posted to a channel with `#arrgo-index` are detected by the channel's poller automatically.

Before anything is merged, arrgo checks:

1. **Signature and integrity**: the manifest signature and the hash of `items.ndjson`.
2. **Publisher (trust on first use)**: the first pack of a publisher records its name and key. A pack
   claiming a known name with a different key is refused (impersonation). Packs you upload or fetch by
   URL trust their publisher at once; packs found in a channel from an unknown publisher wait in
   **Received packs** until you press **Trust and import** (or **Reject**). In **Publishers** each
   publisher's trust is `auto` (import their packs), `ask` (wait for you) or `blocked`.
3. **Channel**: you must have the channel as a Telegram source; references to other channels are refused.
4. **Sampling**: 5 random items are fetched over MTProto with your account, and their file name and
   size must match the pack.

Then the items are parsed with your own parser and merged into `index.db` (duplicates are ignored)
and the source's cursor jumps to the pack's last message, so your poller only reads what came after.

## Metadata packs and metanode mode

Metadata packs share provider data (titles, years, ids, overviews, runtimes, episodes, artists,
authors...) so the instances of a group of friends resolve movies, series, albums and books
**without calling the providers** (no TMDB key needed, no rate limits, works when an API is down).

### Running a metanode

One friend runs a separate arrgo instance with:

```yaml
mode: metanode
tmdb:
  api_key: "..."          # only for the tmdb provider; the friends need no key
base_url: https://metanode.example   # shown on the Packs page as the feed URL
metanode:
  providers: tmdb, musicbrainz, openlibrary, imdb   # any of them
  interval_min: 1440      # sync and publish once a day
  full_every_days: 7      # a new full pack every week, deltas in between
  tmdb:
    min_popularity: 5     # mirror titles above this TMDB popularity
    max_items: 0          # cap per kind on the first seed (0 = all above the threshold)
  musicbrainz:
    types: Album,EP       # release group primary types kept ("" = all)
    max_items: 0          # most voted release groups kept (0 = all)
  openlibrary:
    require_cover: true   # skip works without a cover (mostly stubs)
    max_items: 0
    max_changes: 2000     # works refreshed per sync from the recent changes
  imdb:
    min_votes: 1000       # titles with fewer IMDb votes are not mirrored
    max_items: 0
    wikidata_url: ""      # "" = query.wikidata.org; "off" = no TMDB cross ids
```

In this mode the instance only syncs the providers and publishes packs (no sources, downloads or
library). Each provider has its own database in `/config/meta/meta-<provider>.db`:

| Provider | Kinds | Source of the data | Updates |
| --- | --- | --- | --- |
| `tmdb` | movies, series | TMDB's daily ID exports (`files.tmdb.org`, titles above `min_popularity`), details through the API (needs a key) | `/changes` since the last sync |
| `musicbrainz` | albums | MetaBrainz JSON dumps (`release-group.tar.xz`, twice a week), filtered by type | each new dump: changes and removals are found by comparison |
| `openlibrary` | books | Open Library monthly dumps (works + authors; about 3 GB compressed) | monthly dump, and daily the works it carries that appear in `recentchanges` |
| `imdb` | movies, series with episodes | IMDb TSV datasets (`datasets.imdbws.com`: basics, episodes, ratings), titles above `min_votes`; TMDB ids from Wikidata | daily datasets, compared |

Then the node:

1. Publishes for each provider a signed **full** pack ("lite" records) the first time and every
   `full_every_days`, and **delta** packs with only what really changed in between, removals
   included, under `/config/packs/outgoing/meta/<provider>/`.
2. Serves them publicly, read only, at `<base_url>/packs/meta/`: `index.json` lists the providers
   and each one has its feed at `/packs/meta/<provider>/` (its own `index.json` and pack files).

Disk and time: the TMDB and IMDb mirrors stay in the hundreds of MB with the default thresholds.
A full MusicBrainz import (albums and EPs, about 2 million) and Open Library (works with covers,
several million) take GBs and the first import takes a while; `max_items` caps them.

### Subscribing

On every other instance: **Settings → Packs → Metadata pack feeds**, one URL per line
(`https://metanode.example/packs/meta/` for every provider of that node, or
`…/packs/meta/<provider>/` for one), **Save and sync now**. Feeds are checked every
`metadata.feed_sync_minutes` (360). The first sync applies the newest full pack, later ones the
deltas. The feed's publisher is trusted on first use (you typed its URL); a known name with another
key, or a blocked publisher, is refused. Several friends can run nodes for different providers.

### Resolution order

| Kind | Order |
| --- | --- |
| Movies, series | `meta-tmdb.db` → TMDB API → `meta-imdb.db` |
| Albums | `meta-musicbrainz.db` → MusicBrainz API |
| Books | `meta-openlibrary.db` → Open Library API |

Live APIs cache their answers in `cache.db`. Every meta database also resolves the other ids its
records carry: `imdb:tt0133093` (or a bare `tt…` id) finds the TMDB movie in `meta-tmdb.db`, and
`tmdb:603` finds the IMDb record in `meta-imdb.db`. Searches like `Artist - Album` and
`Author - Title` match local albums and books.

With `meta-imdb.db` and no TMDB key, movies and series are still found and added with their IMDb
id (and their TMDB id when Wikidata knows it); IMDb series have episode numbers and titles but no
air dates.
