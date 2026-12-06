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

Metadata packs share provider data (titles, years, ids, overviews, runtimes, episodes...) so the
instances of a group of friends resolve movies and series **without calling TMDB** (no key needed,
no rate limits, works when TMDB is down).

### Running a metanode

One friend runs a separate arrgo instance with:

```yaml
mode: metanode
tmdb:
  api_key: "..."          # the metanode needs a key; the friends do not
base_url: https://metanode.example   # shown on the Packs page as the feed URL
metanode:
  provider: tmdb
  interval_min: 1440      # sync and publish once a day
  min_popularity: 5       # mirror titles above this TMDB popularity
  max_items: 0            # cap per kind on the first seed (0 = all above the threshold)
  full_every_days: 7      # a new full pack every week, deltas in between
```

In this mode the instance only syncs the provider and publishes packs (no sources, downloads or
library). It:

1. On the first sync downloads TMDB's daily ID exports (`movie_ids_*.json.gz`,
   `tv_series_ids_*.json.gz` from `files.tmdb.org`), keeps the titles above `min_popularity`
   and fetches their details through the API into `/config/meta/meta-tmdb.db`.
2. Afterwards asks TMDB's `/changes` for what changed since the last sync and refreshes those titles.
3. Publishes a signed **full** pack (everything, "lite" records) the first time and every
   `full_every_days`, and **delta** packs with what changed in between, under
   `/config/packs/outgoing/meta/` with an `index.json`.
4. Serves them publicly, read only, at `<base_url>/packs/meta/` (index.json and the pack files only).

### Subscribing

On every other instance: **Settings → Packs → Metadata pack feeds**, one URL per line
(`https://metanode.example/packs/meta/`), **Save and sync now**. Feeds are checked every
`metadata.feed_sync_minutes` (360). The first sync applies the newest full pack, later ones the
deltas. The feed's publisher is trusted on first use (you typed its URL); a known name with another
key, or a blocked publisher, is refused.

### Resolution order

Lookups and details go to `meta-tmdb.db` first and only fall back to the live TMDB API (with its
`cache.db` cache) when the local metadata has no answer. With packs and no TMDB key, movies and
series can still be searched and added; titles outside the metanode's mirror cannot.

The metanode maintains TMDB (movies and TV). Music (MusicBrainz) and books (Open Library) are
resolved through their live APIs.
