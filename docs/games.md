# Games

**Games** is a library section like Movies or Books: add games, search your sources for them,
download and import them into a root folder, and recognise the games you already have. A game in
arrgo is **one game on one platform**: *Super Mario World* for Super Nintendo, *Elden Ring* for PC.

## Platforms

arrgo knows about 50 platforms: PC, Mac, Linux and DOS; PlayStation 1 to 5, PSP and PS Vita; Xbox,
Xbox 360, Xbox One and Series X|S; Switch, Wii U, Wii, GameCube, Nintendo 64, Super Nintendo, NES,
Game Boy, Game Boy Color, Game Boy Advance, DS and 3DS; Mega Drive, Mega-CD, 32X, Master System, Game
Gear, Saturn and Dreamcast; PC Engine, Neo Geo and Neo Geo Pocket, arcade, Atari 2600, 7800, Lynx and
Jaguar, 3DO, WonderSwan, Amiga, Commodore 64, MSX and ZX Spectrum.

The platform is chosen when you add a game (the provider's platforms are listed first) and decides
the folder: `<root>/<Platform>/<Title> (<Year>)/`, e.g. `games/Super Nintendo/Super Mario World (1990)/`.

## Where games come from

| Provider | Covers | Key |
| --- | --- | --- |
| **Retro games** (local catalog) | Every cartridge and disc game of the retro platforms, from the No-Intro, Redump and FBNeo lists of libretro-database, with years, developers and genres | none |
| **Steam** (live) | PC games on Steam | none |
| **Wikidata (games)** (live) | Games of every platform, including PS4, PS5, Switch and Xbox One, with their platforms, Steam and IGDB ids | none |

A game search asks all three and lists their results together; choose a **Platform** next to the
search box to narrow it. On the **Add** page you can also search one directly: `steam: Hades`,
`libretro: Chrono Trigger`, `wikidata: Breath of the Wild`.

The Retro games catalog downloads its lists (about 100 MB, a few minutes) when you turn it on (in
the setup or in Settings → Metadata providers) and reads them again every week; its tile is in **Settings → Metadata providers**. Steam and
Wikidata are asked live. Steam no longer publishes its full app list without a key, so it has no
local copy.

## Releases and quality

arrgo reads scene names (`Elden.Ring-RUNE`, `Super.Mario.Odyssey.NSW-VENOM`), repacks
(`… [FitGirl Repack]`, DODI, ElAmigos), GOG releases and No-Intro / Redump file names
(`Legend of Zelda, The - A Link to the Past (USA).sfc`, `Final Fantasy VII (USA) (Disc 1).cue`).
The platform comes from the name (`NSW`, `PS4`, `XBOX360`), the file extension (`.sfc`, `.nsp`,
`.gba`) or the indexer category; releases of PC-only groups are PC games. A release for another
platform than the game's is never grabbed.

Indexers are searched in their console (1000) and PC (4000) categories.

Qualities, lowest first:

| Quality | Meaning |
| --- | --- |
| Rip | Content removed (videos, languages) |
| Repack | Compressed but complete installer (FitGirl, DODI…) |
| Scene | Scene release (PC) |
| Image | Full disc or cartridge image (console releases, ROMs, ISOs) |
| DRM-free | Untouched installer without DRM (GOG) |
| Verified | Disc or cartridge image whose hash matches a No-Intro / Redump dump |

The **Games** quality profile (created by itself, also on installs from before games) takes any
complete release (Repack and up) and does not replace it by itself; releases named Update, Patch,
Crackfix, Hotfix, DLC, Trainer, OST or Soundtrack are rejected. Edit it in
**Settings → General → Quality profiles**.

## Import

The whole download is imported with its own folders (installers need them); `.nfo`, `.sfv` and
similar files are left out, and so are empty files. Disc images (`.iso`) and single-file `.zip` / `.7z`
ROM archives are imported as they are; scene `.rar` archives are unpacked first.

When the download's disc or cartridge files (inside a single-file `.zip` too) all match hashes of
the Retro games catalog for that platform, the import is **Verified**. Installers are never verified,
and files over 16 GB are not hashed.

Media servers (Plex, Jellyfin…) are not told about games and no `.nfo` is written for them. Tools such
as RomM, Playnite or Lutris can read the games folder.

## Existing games

Add a root folder of kind **game** (the setup offers one, `/data/media/games`) and arrgo recognises
`Platform/Title (Year)/` folders: the platform from the first folder name (its name as listed above,
or a short form such as `snes`, `ps2`), the title and year from the second.

## Credits

The Retro games catalog is built from [libretro-database](https://github.com/libretro/libretro-database)
(CC BY-SA 4.0), which collects the [No-Intro](https://no-intro.org/) and [Redump](http://redump.org/)
dump lists and the FBNeo arcade list. Game data from Wikidata is CC0. Steam data and artwork belong to
Valve and the publishers.
