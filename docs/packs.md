# Packs

**(planned, iterations 8 and 9)**

- **Index packs** share what a source (typically a Telegram channel) contains: a signed
  `tar.zst` with `manifest.json` and `items.ndjson`. Never the database itself.
- **Metadata packs** share provider data (TMDB, MusicBrainz, Open Library) between friends. One
  instance runs in `mode: metanode` and publishes signed packs; the others import them and resolve
  metadata without calling the provider.
- Trust is per publisher key (trust on first use).
