# Library and scanning

arrgo keeps a record of every media file in the root folders (`library_files` in `app.db`).
Scanning only reads (`stat`, plus the first and last MB of new files); it never moves, renames or
deletes anything. Renaming only happens through **Organize**, with a preview.


## Searching and adding

The search box in the header is the quickest way to get something:

1. The words are looked up in the content databases (local catalogs and live providers) of every
   kind, so a title is found with its year, artist or author and provider ids. Movies and series
   are searched and shown in the **library language** (Settings → General): TMDB is asked in that
   language and in English at once, so *El padrino* finds *The Godfather* and the result shows
   *El padrino*; a title with no translation shows its English (TMDB's default) title. A year at
   the end (`alien 1979`) is taken as the year, and the last word may be half typed (`godfa`).
   The best matches come first: the exact title (in any of its languages, original and alternative
   titles), then titles starting with your words, then those containing them; the providers'
   relevance and popularity break the ties. Posters are TMDB's smallest size, loaded by your
   browser straight from TMDB as they come into view.
2. Each title is then checked in arrgo's own databases and shown with its state:

   | State | Meaning | Action |
   | --- | --- | --- |
   | In library | You have it (with its quality). | **Open** its page. |
   | Downloading, Searching… | A download or its processing is running. | **Open**. |
   | Wanted | In the library, waiting for a release. | **Open**. |
   | Available · N releases · best Q | Not in the library, but the sources have it. | **Download**: added to the library and the best release is grabbed at once. |
   | Not in any source yet | No source has it. | **Want it**: added to the library, monitored; downloaded as soon as a source has it. |

   Users get **Request** instead (see [users](users-and-api.md)); games without a known platform
   open their add page to choose it. Library items are recognised by their provider ids, so a
   title found under another name is still shown as yours.
3. While you type, the dropdown under the box shows one group per kind (Movies, TV, Music, Books,
   Games), up to five titles each. Every group fills in as soon as its providers answer, so a slow
   provider of one kind does not hold back the others. Kinds that are not set up are left out
   unless your library has matching items. A tab shows only one kind, with up to ten titles;
   **See all results** opens the full results page.

On an **Add** page, **Destination** is where the item goes, root folder and folder in one path:
by default the folder arrgo names after the title, as **Settings → Root folders → Folder and file
names** says (`{year}/{title} ({year})/{title} ({year}) [{quality}]` puts every movie of a year in a
folder of its own, for instance). **Browse** opens the root folders of the kind (straight inside
when there is one): open any folder, **Use** one, or **arrgo names it here** to keep the named
folder in that root folder. A folder that exists is read: how many files of the kind it holds, the
largest ones, what their names and the folder say (title, year, quality) and the ids of its
`{tmdb-…}`/`{imdb-…}` tag or `.nfo` files; on **Add by hand** the title, year and ids left empty
are filled from it. Added with a folder of its own, the item's folder is scanned at once so what
it holds is imported, and only then, with **Search now**, what is still missing is searched.

## When arrgo scans

arrgo never scans by itself at start-up: reading a whole library (and checking its videos) loads a
NAS for a while. A scan runs only:

- At the end of the setup, when **Scan the library now** is ticked (off by default).
- On demand: **Scan** next to a folder in **Settings → Root folders**, or **Scan** / **Scan all root
  folders** in **Settings → Library tools**.
- Every `scan.interval_min` minutes, when set (default 0: never).
- With `scan.watch: true`, 30 s after changes seen by fsnotify, only the changed folder. Do not
  enable it on NFS/SMB mounts: they do not deliver change events reliably.
- Imports record their files directly; they do not need a scan.

A scan of a big library takes long. **Only the first N items** next to **Scan** and **Scan all
root folders** in **Settings → Library tools** explores that many new or changed titles (a
movie's, a series' or an album's folder, in folder order) and leaves the others for the next
scan, which goes on with them; removed and moved files are always handled. The number is kept
for the next time; empty explores everything. The report says how many items were left.

## What a scan does

1. Walks the root folder and compares size and modification time with what is stored: new,
   changed, removed or unchanged. Hidden folders and files (`.recycle`, `.DS_Store`) are skipped;
   symbolic links to folders and files are followed, the root folder itself too, so a library
   spread over several disks with links is read whole. Each kind counts its own files: videos for
   movies and TV (samples under 200 MB are not), audio for music, books for books, every file of a
   game's folder for games.
2. New files whose size and partial hash match a removed file, or one already reported gone from
   disk, are a **move**: the file keeps its item (also when the file watcher scans the old and the
   new folder separately).
3. A file that was matched keeps its item when it changes (tags edited) or comes back after being
   gone, including files you assigned by hand: it is not matched again.
4. New files are matched to an item:
   - exactly, when the folder carries a provider id: `Dune (2021) {tmdb-438631}`;
   - by normalised title and year (`Dune (2021)`, `Dune.2021.1080p.BluRay.mkv` in the root);
   - unknown titles are looked up in the metadata provider (TMDB for movies and TV) and **added to the
     library** as monitored items; without a provider they are created from the folder name, and
     are [identified](identification.md) later, when a catalog or provider knows them.
   - TV files are matched to their episodes by `SxxEyy`, air date or absolute number inside the
     series folder (`Show (2019)/Season 01/Show - S01E02.mkv`); episodes unknown to the provider
     are created.
5. The quality is read from the file name (or the folder); ffprobe later checks the real resolution.
6. Files that cannot be recognised are **unmapped**; files that disappeared are **gone from disk**
   and their item becomes missing again (and wanted, if monitored). A file still on disk that no
   longer counts (a sample) is simply dropped from the list.

What a scan never does:

- It never changes, moves or deletes a file.
- It does not scan a root folder that is not reachable, or that is empty while files are recorded
  in it: that is a disk not mounted, not a library deleted, and scanning it would mark everything
  gone and search it all again. The scan fails with that message, shown as the root folder's last scan on the **Library** page.
- Files under a folder that cannot be read (permissions, a network share that hiccups, a link to a
  disk that is not there) are left as they were, not reported gone; the scan report counts those
  folders.
- It does not stop for one file it cannot record (a database busy with a catalog): that file is
  tried again by the next scan and counted in the report; only 20 failures in a row stop it.
- It does not keep what it found until the end: every 100 items the new and changed ones are
  handed on (wanted episodes, searches), so a long scan cut by a restart loses none of them.

While a scan runs, the **home page** shows each root folder being scanned with a progress bar
(*30 of 120 new or changed files*; *Listing the files* while it walks the folder), and then the
ffprobe pass that reads the real quality of the files (*5 of 10 files probed*). A large first scan
pauses while the machine is busy (see [machine load](catalogs.md#machine-load)); the home page then
says *Paused while the machine is busy* and why.

## Views

- **Library**: counts of items you have (cutoff met), missing, upgradable (below the profile's
  cutoff), unmapped files and files gone from disk, plus the last scan report of each root folder.
- **Movies → Show**: `missing`, `downloaded`, `unmonitored`, `upgradable`.
- **Library → Unmapped files**: assign each file to an item (and optionally its quality).
- **Wanted**: monitored items waiting for a release.

## From the download to the library

What happens after **Search** (or an automatic search) finds something:

1. **The release.** The candidates are filtered (quality outside the profile, blocked words,
   blocklist, size) and ranked. Releases in the library language (Settings → General) come first,
   then multi-language ones, then the rest: a Spanish 720p beats an English Bluray. Among releases
   in the same language, quality decides, then PROPER, codec, group and seeders. A profile can name
   its own languages (Settings → General → Quality profiles → Languages); then those are used instead of the
   library language. When no release is in the language, the best of the others is taken. An
   upgrade of a file you already have must be in a preferred language: a better copy in another
   language never replaces it.
2. **The folder.** Before the download starts, arrgo creates the item's folder by the kind's
   pattern (a new item's folder was set when it was added). If the folder cannot be made (no
   permission, a file in the way), nothing is downloaded: the item stays wanted with the reason,
   and the release is not blocklisted.
3. **The download** goes to the client that handles the release (qBittorrent, SABnzbd/NZBGet,
   direct link, YouTube, Telegram). Activity shows its progress.
4. **Import.** The download is checked (no suspicious files), archives are unpacked, videos cut in
   pieces (`.mkv.001`, `.mkv.002`…) are joined, and the media files are placed by the pattern: a
   hardlink on the same filesystem, a copy otherwise. A file being replaced (an upgrade) goes to the
   recycle bin only once the new one is in place, so a failed copy never leaves the item without
   its file. Media servers are told about the new files. Folder and file names longer than 110
   bytes are shortened (the episode title first) so they fit every file system.
   - A release that turns out to be wrong (no media files, a broken or incomplete archive,
     suspicious files) is blocklisted and the next one is searched.
   - An import that fails because of **this machine** (disk full, no permission, the root folder
     not mounted or empty while files are recorded in it) is not the release's fault: the download
     is kept, nothing is blocklisted, a notification is sent once and the queue shows "import
     failed, trying again at 18:30: …". The import is tried again every 30 minutes until it works.
5. **Clean-up.** Downloads nothing seeds (direct links, YouTube, Telegram) are deleted once imported,
   so the file ends up moved into the library. Torrents keep seeding and are removed when their
   goals are met if **Remove after seeding** is on, never before the source's minimum seeding
   (private trackers, see [sources](sources.md#minimum-seeding-private-trackers)); usenet downloads
   follow the same option.

## Manual import

**Library → Manual import** lists the media files of any folder (for example
`/data/downloads/manual`), guesses the item of each one from its name and imports the chosen file
like an automatic import: hardlink (or copy), rename, record, notify the media servers.

## Organize

On an item page, **Organize** shows the files whose name differs from the current naming pattern
(for example after the title or the pattern changed) and renames them inside the root folder on
confirmation.
Empty folders left behind are removed.

## TV

A series is added from TMDB (**TV → Add**) with all its seasons and episodes. Options when adding:

| Option | Meaning |
| --- | --- |
| Monitor | `all` (every regular episode), `future` (only episodes not aired yet), `missing` (same as all; existing files are kept), `first_season`, `last_season`, `none`. Specials (season 0) start unmonitored. |
| Series type | `standard` (`S01E02`), `daily` (releases named by air date: `Show.2024.01.15`), `anime` (absolute numbers: `[Group] Show - 05`). |

On the series page each episode and each season can be monitored or unmonitored, a season can be
searched at once, and **Refresh episodes** pulls new episodes from TMDB (done daily for every
series; new episodes follow the series' monitor option). Episodes that have not aired yet are not
searched.

Season packs: when two or more episodes of a season are missing, a full-season release is preferred
and grabbed once for the whole season; its files are imported per episode. Other episodes of a pack
only replace existing files the profile would upgrade. Multi-episode files (`S01E02E03`) count for
every episode they contain.

## Music and books

- **Music → Add** searches MusicBrainz release groups (`Artist - Album` narrows the search, `mbid:<id>`
  looks up by id). An album is one item with its artist; every audio file of a release is imported
  into the album folder, keeping the track file names (`CD1`/`Disc 2` folders become a
  `Disc N - ` prefix). Qualities: `MP3-192 < MP3-320 < FLAC < FLAC-24bit`. MusicBrainz is called at
  most once per second, with an arrgo User-Agent.
- **Books → Add** searches Open Library works (`Author - Title`, or `olid:<id>`). The best format of
  a download is imported (`epub > azw3 > mobi > pdf`).
- Without results (or offline) both can be added by hand with artist/author, title and year.
- Releases match on title, year (±1) and artist/author.

## Naming

Each kind has a pattern that says where new items go inside their root folder. You set it in
**Settings → Root folders → Folder and file names** and in the last step of the setup; under the
pattern, arrgo shows where a sample item would go (the root folder included) as you type, and
lists the variables of that kind. Click a variable to add it where the cursor is. Leaving the field
empty uses the default.

A pattern is literal text and `{variables}`, with `/` between folders. For movies, series and books
the last part is the file name (the extension is added); albums and games keep their files' own
names, so their pattern names the folder only.

| Kind | Default | Variables |
| --- | --- | --- |
| Movie | `{title} ({year}) {id_tag}/{title} ({year}) [{quality}]` | `title`, `original_title`, `year`, `collection` (TMDB collection, e.g. *Dune Collection*), `tmdb_id`, `imdb_id`, `id_tag` (`{tmdb-693134}`), `quality` |
| TV | `{title} ({year})/Season {season}/{title} - S{season}E{episode} - {episode_title}` | `title`, `original_title`, `year`, `tvdb_id`, `tmdb_id`, `imdb_id`, `id_tag`, `season` (`02`), `season_folder` (`Season 02`, `Specials`), `episode` (`05`, `05-E06` for a file holding several), `episode_code` (`S02E05`, `S02E05-E06`, the date of daily shows, plus the absolute number for anime), `episode_title`, `air_date`, `absolute`, `quality` |
| Book | `{author}/{title} ({year})/{title}` | `author`, `series` (BookBrainz), `title`, `year`, `publisher`, `format` |
| Music | `{artist}/{album} ({year})` | `artist`, `album`, `year`, `type` |
| Game | `{platform}/{title} ({year})` | `platform`, `title`, `year` |

Examples: `{year}/{title}` puts every movie of a year in one folder (`2024/Dune - Part Two.mkv`);
`{title}/Season {season}/{episode:00} - {episode_title}` gives `The Office/Season 02/05 - Halloween.mkv`;
the TV default gives `The Office (2005)/Season 02/The Office - S02E05 - Halloween.mkv`;
`{author}/{series}/{title}` gives `Brandon Sanderson/Mistborn/The Final Empire.epub`.

- Season and episode numbers have two digits at least (`{season}` is `02`); other numbers take
  zeros on request: `{episode:000}` is `005`, `{absolute:000}` is `011`, and `{season:0}` is `2`.
- The TV default names daily shows and anime by season and episode like any series; for the air
  date of daily shows and the absolute number of anime use `{episode_code}` (or `{air_date}`,
  `{absolute:000}`) in your pattern.
- An empty value disappears together with the ` - ` before it; brackets left empty and folders left
  empty go too. A book without a series goes to `Author/Title.epub`. Characters that are not valid
  in file names are removed (`: ` becomes ` - `). Without an author, artist or platform, arrgo uses
  *Unknown Author*, *Unknown Artist* or *Other platforms*.
- A pattern must tell items apart: movies and books use `{title}`, series one of `{episode_code}`,
  `{episode}`, `{absolute}` or `{air_date}` (an episode title alone can be empty or repeated),
  albums `{album}`. Movies, series and books need at least one folder. Season and episode variables
  go after the series' folders.
- An item's folder is fixed when it is added: changing the pattern changes where new items go and
  the names of the files arrgo imports from then on, never existing folders. **Organize** on an
  item's page moves it to the current pattern, with a preview.
- Scanning a library laid out by your pattern reads the title, year, author... from its folders, so
  `2024/` holding several movies gives one item per file.

## Tags

On an item page (**Edit**) give it comma separated tags; library lists filter by tag
(`/movies?tag=4k`). Tags are also in the API (`extra.tags`).

## Recycle bin

Files replaced by upgrades, and files deleted with **Delete → Also delete the files**, are moved to
`/data/.recycle/<date>/` instead of being removed. An upgrade of a movie or an episode replaces the
movie or episode file only: extras next to it (`Trailers/`, `Featurettes/`, `Behind The Scenes/`…
folders, or names ending in `-trailer`, `-featurette`…, as Plex and Jellyfin name them) stay. Folders older than `recycle.days` (7) are deleted
by the daily maintenance (0 keeps them forever).

## Import lists and the exclusion list

**Settings → General → Import lists** adds items automatically (checked every hour, each list on its own
interval, **Sync every list now** at once):

| Type | Content |
| --- | --- |
| TMDB list | A public list (`https://www.themoviedb.org/list/<id>`), movies and series. |
| TMDB popular | The top N popular movies or series. |
| List of ids | A plain text URL with one id per line: `tmdb:603`, `mbid:<release group>`, `olid:<work>`. |

Each list chooses the media kind, the monitoring of new series, whether to search at once and
whether items are added unmonitored. Items already in the library are skipped, and so are the items
in **Settings → General → Exclusion list** (add one by ticking **Exclude from import lists** when deleting it).

## Calendar

**Calendar** shows the last 7 and next 30 days: episode air dates and movie release dates
(`?days=` and `?past=` change the range). Calendar apps subscribe to
`/api/v1/calendar.ics?apikey=<API token>` (iCalendar, all-day events).

The calendar also shows **releases that are not in your library**: popular movies reaching cinemas,
digital or DVD / Blu-ray in your countries, and episodes airing of popular series from your
countries, from TMDB. Only the chosen countries are asked and kept: unticking one removes its
releases. They
are dimmed and in italics, marked *Not in library*; the administrator adds one with **+ Add** in
the agenda (it is then searched and downloaded like any added title), and anyone can click it to
find it in the search. **All releases / My library** at the top switches them off. The iCal feed
includes them too; add `&show=library` to its address for the library only.

**All / Cinemas / Digital / DVD / Blu-ray / Episodes** at the top shows one kind of release only;
it is kept when you change month or view. The provider's own release date of a movie (before
the dates per country are known) counts as cinemas. The API and the iCal feed take the same filter:
`&type=theatrical`, `digital`, `physical` or `tv`.

The **home page** has the same calendar, with the same buttons: previous and next month,
**Month / Agenda**, **All releases / My library**, the type of release, **Update** and the iCal
feed. Changing them reloads only the calendar there (**Open calendar** opens the Calendar page
with the same view), and the choice stays while the rest of the home page refreshes itself; the
calendar reloads itself every 5 minutes.

**Update <month>** (on the Calendar page and above the calendar of the home page; users and the
administrator) asks TMDB again, without the cache, for the period the calendar shows (the month
with the days around it, or the agenda's days): the releases of the period and, for your library,
the release dates of the movies with a date then or without dates yet and the episodes of the
series airing then or still running. It runs in the background and each title shows on the calendar
as soon as it is asked; the home page shows **Updating the calendar** with how many titles have
been asked, and the line goes away when it ends. What the providers no longer list for the period
is removed once it ends. One update
runs at a time. Every day arrgo also keeps this month's and next month's releases (from TMDB's
cache when it can) and forgets those older than a year.

**Settings → General → Calendar** chooses what is asked: **Movies**, **Episodes of series** and the
**Minimum popularity** (TMDB popularity; 10 by default, a few dozen titles a month; 0 is
everything TMDB lists). Raising it also hides what was fetched before. A release needs TMDB (your
key or IMDb's shared key).

### Release dates by country

Movies show when they reach **cinemas**, **digital** (streaming, VOD rental or purchase) and
**DVD / Blu-ray** in a country, from TMDB's release dates. By default that is the country of the
library language chosen in the setup (Spain for *Español (España)*; the United States when no
language is set). **Settings → General → Release dates** ticks more countries: with more than one,
every date carries the flag of its country (in the month grid, the agenda and the iCal title).

A movie gets its dates when it is added through TMDB, and once a day arrgo fetches them for the
movies that can still have a release ahead: those without dates and those released in the last
year or not yet (older movies are not asked again; TMDB answers are kept for a week). A movie with
no date in any ticked country shows TMDB's general release date. Series keep their original air
dates: no free provider has the date an episode reaches each country.

## Kodi .nfo files

**Settings → General → Kodi** writes `movie.nfo`, `tvshow.nfo` and one `.nfo` per episode on import,
with the TMDB/IMDb/TVDB ids. Off by default.

## Library language

**Settings → General → Library language** (also asked by the setup) chooses the language of the
library and whether names are forced to it. Stored in the database (`metadata.language`,
`library.force_language`).

- Titles: arrgo keeps each movie's and series' provider title (releases are named like that, so
  searches use it) and stores the TMDB translation apart. The translated title is shown everywhere
  in the web (library, details, calendar, search, Available, queue…; the provider's English
  title when there is no translation),
  used to name folders and files when forced, and also matches releases named in that language.
  Overviews come in that language when TMDB has them.
- **Force … for what I have and what is new**: after the first scan (and whenever the language or
  this option changes, and when later scans find new folders) existing movies and series are
  renamed to the translated title, like **Organize** does. These bulk renames do not notify media
  servers: pause the automatic scanning of Plex or Jellyfin while it runs and refresh their library
  once at the end. The log says `library language applied` with the number of files renamed.
  The setup does not offer this option yet (it shows it as coming soon and stores *only for what
  is new*); turn it on in Settings → General.
- **Force … only for what is new**: items added from then on (search, requests, import lists) get
  folders and files in that language; what is already there keeps its names.
- Without a translation the original title is kept. Music and books are not translated.
