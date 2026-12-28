# Identification

arrgo works out what each release from your sources is, and what each item in your library is,
in terms of the metadata providers: its kind (movie, series, album, book, game), its title and
year, and its provider ids (TMDB, IMDb, MusicBrainz, Open Library, TVmaze, AniList, Retro games…).
This runs in the background, by itself; there is nothing to set up.

## What it is used for

- **Releases under other titles are found.** A release named after a translated or alternative
  title (`El.Club.De.La.Lucha.1999.1080p…`) is identified as *Fight Club* (`tmdb:550`), and the
  library item with that id finds it in searches, even though its title is different. When a
  release is identified as a monitored item of your library, that item is searched at once.
- **The Available page** shows what each release is: its **Type** (series, movie, book, music or
  game, from the identification when there is one) and what it was identified as, by name (in
  the library language) linked to its page in arrgo, with its poster. Identified releases can be
  downloaded from there; the others only searched. The line above the table shows how far
  the identification has got: how many releases are identified, as how many titles, and how many
  titles are still waiting.
- **Only titles of the same type.** A release is looked up among titles of its own type: a movie
  is never identified as a book or an album with the same name, even when a provider answers
  with one. The only exception is the movie → series fallback below.
- **The type is corrected.** A release without a category or episode markers is guessed as a
  movie; if no provider knows it as a movie but one knows it as a series, it is shown as a series.
- **Retention keeps them.** Releases identified as an item of your library are not dropped by
  `index.retention_days`, whatever their title.
- **Library items get their ids.** Items found on disk when no provider knew them (the catalog was
  still indexing, the provider was down) have no provider id. They are identified later and get
  their ids, overview, artwork and, for series, their episodes (the ones on disk get their titles
  and air dates; the others are added, not monitored, as a scan adds them). The item keeps its
  title, folder and monitoring. The item's history says `identified`.

## How it works

1. Every release is grouped by title: kind, title, year, artist or author, platform. The thousands
   of releases of one series, every episode and quality, are one title and cost one lookup.
2. Each title is looked up in the **local catalogs** first ([Metadata providers](catalogs.md):
   TMDB, IMDb, MusicBrainz, Open Library, the TVmaze and AniList copies, Retro games). Every
   catalog of the kind is asked in turn, and a result counts only when its title (or its original,
   local or alternative title) is the release's title, its year is within one of the release's
   year when both are known, and the artist or author is the same when both are known. This makes
   no API calls and handles thousands of titles a minute.
   When the title alone finds nothing, the release's alternative titles are tried (`Animales
   (Animals)`), and the title with its sequel number written the other way (`Amsterdamned II` and
   `Amsterdamned 2`). With a library language other than English, a name of two to four words
   that may hold two titles side by side (`Animales Animals`) is tried by its parts, accepted only
   when both parts are titles of the same result. Titles in the library language come from the
   IMDb catalog's **Titles in the library language** (IMDb's title.akas) and from TMDB.
3. Titles the catalogs do not know are asked to the **live providers** (TMDB with a key,
   MusicBrainz, Open Library and the live providers connected in Settings → Metadata providers), at most
   `index.identify.live_per_minute` a minute (20 by default). Their answers are cached. TMDB is
   asked in the library language too, so a release named `El Arca` finds *The Ark*.
4. Titles nobody knows are tried again after `index.identify.retry_days` (7 days): the catalogs
   grow.

New releases are identified seconds after they are indexed; after a large **Load all** or the
first poll of a big Telegram channel, the backlog takes a while (the progress line of the
Available page shows it). Library items without ids are looked at every half hour and after each
scan, each one at most once per `retry_days`.

A title can be identified wrongly when it is ambiguous (a title without a year shared by several
films: the most popular one wins) or when the release name is parsed wrongly; see
[Name parsing](parsing.md) to fix the parsing.

## Settings

| Key | Default | Meaning |
| --- | --- | --- |
| `index.identify.live_per_minute` | `20` | Live provider lookups a minute for titles the catalogs do not know. `0` = local catalogs only. |
| `index.identify.retry_days` | `7` | Titles not found are tried again after this many days. |

Both can be set with `ARRGO_INDEX_IDENTIFY_LIVE_PER_MINUTE` and `ARRGO_INDEX_IDENTIFY_RETRY_DAYS`.
