# Name parsing

arrgo reads the title, year, season, episodes, quality and group from two kinds of names:

- **release titles** from indexers, RSS and Telegram, to decide what to grab;
- **file names** of downloads and of your existing library, to know which episode each file is.

Both use the same rules: regular expressions stored in the database (`parse_rules` in
`app.db`) and editable in **Settings → General → Parsing**.

## Two parsers: Sonarr/Radarr and arrgo

Every name is read by two parsers:

1. **The Sonarr and Radarr parsers**, ported to Go with their complete lists of regular
   expressions copied verbatim (109 title rules from Sonarr for episodes, 11 from Radarr for movies),
   plus their quality, language and release group parsers. They run with a .NET-compatible regex
   engine, so the patterns behave exactly as upstream; the port passes their own test suites (about
   2,700 upstream test cases).
2. **arrgo's own rules** (below): Spanish trackers (`[Cap.102]`, `Temporada 1 Capitulo 3`), Telegram
   uploads (`34x12 Title @channel`), files inside season folders.

For episodes, Sonarr's reading wins, except when arrgo's names the season explicitly and Sonarr only
found an absolute number or a season pack (Sonarr reads `Show S2 - 07` as absolute episode 7 and fixes
it later with scene mappings arrgo does not have). A Sonarr result without a series title
(`S01E05.mkv`) is left to arrgo, which reads the folders. For movies, Radarr's reading wins; arrgo's
rules read what Radarr does not. Absolute numbers on a series without absolute numbering are matched
as season 1.

Quality, languages and release group come from the Sonarr/Radarr parsers, with arrgo's detection where
they find nothing (a quality guessed only from the `.mkv` extension is ignored). arrgo's language words
win when they find something, because they know Spanish tracker words and ignore subtitle words.

The Sonarr and Radarr rules are listed in **Settings → General → Parsing** under *Sonarr and Radarr rules*:
they can be disabled one by one, and you can add your own rules in their syntax (engine *Sonarr* or
*Radarr*, .NET regex syntax and their group names: `title`, `season`, `episode`, `absoluteepisode`,
`airyear`/`airmonth`/`airday` for Sonarr; `title`, `year`, `edition` for Radarr).

Sonarr and Radarr are GPL-3.0, like arrgo; the port lives in `internal/media/parse/arr` and names the
upstream files and commits it comes from.

## Names from channels and Spanish trackers

Before the parsers read a name, arrgo puts the names that trip them into the shape they read, and
tidies the title after:

| Name | Read as |
| --- | --- |
| `ElCastillo1x64KUHD` (no separators) | `El Castillo`, 1x6, 4K UHD |
| `En directo Web-dl 4K DV HDR (2026)` (the year after the tags) | `En directo` (2026), WEBDL-2160p |
| `Pioneras.by xusman`, `Title [by Someone]` (an uploader's signature) | `Pioneras` |
| `Animales (Animals) (2026)`, `El arca / The Ark` (two titles) | `Animales`, also known as `Animals` |
| `El Arca`, `Amsterdamned II` (only a title) | that title, a movie guess also looked up as a series |
| `[1080P][Dual-Audio latino` | `Dual-Audio` is not a release group; the language is *multi* |

`4K` alone counts as 2160p, as `UHD` and `[4K]` did. The alternative titles go with the release and
are tried by the identification too.

## How a name is read (arrgo's rules)

1. The extension is dropped (`.mkv`, `.mp4`, `.avi`, ...).
2. **clean** rules remove noise: site tags (`[ www.site.com ] - `), tracker tags (`[eztv]`),
   edition words (`Director's Cut`, `Extended`, `Remastered`...), Telegram handles (`@La_Comunidad`).
3. Dots and underscores become spaces: `Show.Name.S01E02` → `Show Name S01E02`.
4. **tv** rules are tried in priority order (lowest first); the first that gives a valid
   episode, season, air date or absolute number wins. For movies, **movie** rules are tried the
   same way, with brackets opened (`Dune (2021) [1080p]` → `Dune 2021 1080p`).
5. Quality, video codec, audio, language, subtitles, group and PROPER/REPACK are read from the
   whole name:
   - audio: `TrueHD`, `DTS-HD MA`, `DTS:X`, `DTS`, `DD+` (DDP, E-AC3), `AC3` (DD), `AAC`, `FLAC`,
     `Opus`, `MP3`, `PCM`, with channels (`5.1`, `7.1`) and Atmos: `DD+ 5.1 Atmos`;
   - subtitles: `multi` (MultiSub, MSubs), `es` (VOSE, Sub Esp, Subtitulado), `fr` (VOSTFR), `en`
     (ESub, Subs Eng), `yes` when the language is not said (Subs, Subbed, Hardsub);
   - the language ignores subtitle words: `VOSE` or `Sub Esp` do not make the audio Spanish.

The title is the text before the match unless the rule captures a `title` group. A year
next to a series title (`Show (2019) S01E01`) is kept apart from the title.

### Files inside folders

A file inside a download or library folder is read with its folders: when the file name
lacks the season or the title, the nearest folders (up to three) supply them.

| Path | Result |
| --- | --- |
| `Show.Name.S02.1080p.WEB/E05.mkv` | Show Name, S02E05 |
| `Show Name (2019)/Season 3/05 - The Title.mkv` | Show Name (2019), S03E05 |
| `Serie Temporada 2/Capitulo 7.avi` | Serie, S02E07 |
| `Mini Series/Episode 3.mkv` | Mini Series, S01E03 (no season: season 1) |

## Builtin rules

| Name | Kind | Reads |
| --- | --- | --- |
| site-prefix, site-anywhere, torrent-site-tag, telegram-handle, edition | clean | removed before parsing |
| anime-season | tv | `[SubsPlease] Oshi no Ko S2 - 05 (1080p)` |
| anime-absolute | tv | `[SubsPlease] One Piece - 1093 (1080p)` |
| sxxeyy | tv | `S01E02`, `s1e2`, `S01.E02`, `S01E01E02`, `S01E01-E03` |
| sxx-episode-word | tv | `S01 Ep 02` |
| season-episode-words | tv | `Season 1 Episode 2`, `Temporada 1 Capitulo 3`, `T02E05`, `Staffel 3 Folge 4`, `Saison 1 Episode 7`, `Capitulos 1 al 3` |
| nxnn | tv | `1x02`, `1x02-1x03`, `1x02x03` |
| nxnn-leading | tv | `34x12 Los Simpson` (the episode code first, the title after it) |
| cap-code | tv | Spanish trackers: `[Cap.101]` (S01E01), `[Cap.1012]` (S10E12), `[Cap.101_103]` |
| daily-ymd, daily-dmy | tv | `2024.01.15`, `15-01-2024` |
| part-of | tv | `2of11`, `Part 3 of 6` (season 1) |
| season-range | tv | `S01-S03` (pack, starting season) |
| season-words | tv | `Season 2`, `Temporada 3 Completa` (pack) |
| season-pack | tv | `S02` (pack) |
| episode-word | tv | `Episode 5`, `Ep 12`, `Capitulo 3` (season 1 or the folder's) |
| anime-bare | tv | `Show Name - 05 (1080p)`, `Bola de Dan - 01` |
| title-number | tv | `Magi Sinbad no Bouken 12`, `Show 05 [1080p]` (a title without digits and a 2–3 digit episode at the end, as absolute number) |
| code-before-tags | tv | `Show.Name.102.HDTV` (S01E02, only before a quality tag) |
| file-number | tv | `01 - Pilot.mkv` (only as a file inside a folder) |
| title-year | movie | `Dune.Part.Two.2024.1080p...`, `2001 A Space Odyssey 1968` (the last year wins) |
| title-tags | movie | `Dune Parte Dos [BluRay 1080p][Castellano]` (no year: cut at the first quality tag) |

Builtin rules are updated with arrgo. You can disable them but not edit or delete them;
disabling one is remembered across upgrades.

## Adding a rule

**Settings → General → Parsing → Add a rule**: kind, name, pattern, priority and an example name the
rule must parse. Patterns are Go regular expressions (RE2: no look-ahead or back-references),
always case-insensitive, and run on the cleaned name, so write a space where the file has a
dot. Named groups:

| Group | Meaning |
| --- | --- |
| `title` | series or movie title (default: the text before the match) |
| `year` | year |
| `group` | release group |
| `season`, `season_end` | season; alone it means a full-season pack |
| `episode`, `episode_end` | episode, last episode of a range |
| `more` | further episodes: `E02E03`, `-03`, `x03` |
| `code`, `code_end` | season and episode in one number: `102` = S01E02, `1012` = S10E12 |
| `absolute` | anime absolute episode number |
| `air_year`, `air_month`, `air_day` | air date of a daily show |

A tv rule needs at least one of `season`, `episode`, `code`, `absolute` or `air_year`.

Example: a channel names its files `My Show Chap.2.14.mkv`.

- Kind `tv`, priority `5` (before the builtin rules)
- Pattern `\bChap (?P<season>\d+) (?P<episode>\d+)\b`
- Example `My Show Chap.2.14.mkv`

Saving checks the pattern and the example. Use the **Test a name** box to see what each
parser makes of a name and which rule matched. After any change the release index is parsed
again in the background, so existing results benefit at once.
