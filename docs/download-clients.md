# Download clients

The client is chosen from the release reference:

| Reference | Client | Status |
| --- | --- | --- |
| `magnet:` / `.torrent` link | qBittorrent | available |
| NZB | SABnzbd or NZBGet | available |
| `tg://<channel>/<message>` | native Telegram (built in, uses the logged-in account) | available |
| `http(s)://` file | direct download with resume | available (built in, nothing to configure) |

Torrent and NZB links found in Torznab/Newznab feeds are stored as `torrent+https://...` and
`nzb+https://...` so they are not mistaken for direct downloads.

Manage clients in **Settings → Download clients** (admin). With several clients of the same kind the
one with the lowest **Priority** wins. **Test** checks the connection and the credentials.

## qBittorrent

| Field | Meaning |
| --- | --- |
| URL | WebUI address, e.g. `http://qbittorrent:8080`. |
| Username / Password | WebUI credentials (qBittorrent 4.6+ prints a temporary password in its log on first start; set your own in its WebUI). qBittorrent 4.x and 5.x are supported. After too many failed logins qBittorrent bans the address for a while: arrgo then says so (HTTP 403). |
| Category | Category given to arrgo's torrents (created if missing), default `arrgo`. |
| Save path | Where qBittorrent saves, **as qBittorrent sees it**. Use `/data/downloads/torrent` when it mounts the same `/data` as arrgo. |
| Seed ratio limit / Seeding time limit | Passed to qBittorrent per torrent; 0 keeps qBittorrent's defaults. A torrent from a source with a minimum seeding seeds that long instead (or this limit, if longer), with no ratio limit. |
| Remove torrents after seeding | When qBittorrent stops a torrent because its limits were reached, arrgo removes it (and its data in the downloads folder; the library copy is a hardlink or a copy and stays), never before the [minimum seeding](sources.md#minimum-seeding-private-trackers) of its source. |
| Remote path mapping | Only when qBittorrent sees another path: one `remote=local` per line, e.g. `/downloads=/data/downloads/torrent`. |

arrgo fetches `.torrent` links itself (through the Cloudflare-aware fetcher) and uploads the file, so
qBittorrent does not need access to your indexers. Links that redirect to a magnet are followed.

## Tracking and failures

- Every `engine.tick_seconds` (15) arrgo asks the client for the progress of each download.
- A download that reports an error, disappears from the client, or makes no progress for
  `engine.stalled_minutes` (360) fails: the release goes to the **Blocklist**, the download is
  removed and arrgo searches again for the next candidate.
- **Queue → Remove** cancels a download (tick **blocklist** to never grab that release again).

## SABnzbd and NZBGet

For Newznab sources (usenet). arrgo downloads the NZB itself from the indexer and uploads it, so the
usenet client does not need the indexer's key.

| Client | Fields |
| --- | --- |
| SABnzbd | URL, API key (Config → General), category, remote path mapping |
| NZBGet | URL, username and password (Settings → Security), category, remote path mapping |

A job is complete when it reaches SABnzbd's/NZBGet's history as completed (after their own repair and
unpack); a failed job fails the release in arrgo (blocklist and next candidate). After the import the
job is removed from the client with its files (the library keeps its hardlink or copy).

## Direct HTTP downloads

Releases that are plain `http(s)://` links are downloaded by arrgo itself into
`/data/downloads/http/<id>/`, through the same Cloudflare-aware fetcher as the sources. Interrupted
downloads resume with `Range` requests, also after a restart (each folder keeps a `.url` file).
Files of any size are streamed to disk; a connection that ends before the announced size is
resumed, never taken as the whole file, and a download that receives nothing for two minutes is
retried. File names from the server or the link that would leave the download folder are
replaced by the last part of the link (or `download.bin`).

## YouTube (yt-dlp)

Releases from YouTube sources (`ytdl+https://…` references) are downloaded by arrgo with `yt-dlp`
into `/data/downloads/youtube/<id>/`: best video and audio, merged into `.mkv` with ffmpeg.
Interrupted downloads resume.

YouTube changes often and old `yt-dlp` versions stop working; the image's comes from Alpine and
lags behind. Keep a current one in `/config/tools/`, which arrgo uses before the image's (no
restart needed, no new arrgo version):

```sh
docker exec arrgo sh -c 'wget -qO /config/tools/yt-dlp https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp && chmod +x /config/tools/yt-dlp && /config/tools/yt-dlp --version'
```

Run the same command again to update it (or `docker exec arrgo /config/tools/yt-dlp -U`).

## After the download: verify and unpack

- **Verify**: the download must exist where the client says, contain media files of the item's kind
  (or archives), no empty files and nothing suspicious (`.exe`, `.scr`, `.bat`, `.lnk`, `.js`...):
  suspicious releases fail and are blocklisted.
- **Unpack**: when a download only contains archives (`.rar`, `.partN.rar`, `.r00`, `.7z`,
  `.7z.001`, `.zip`, `.iso`, `.tar`...), arrgo extracts the first volume of each into
  `/data/.tmp/unpack/<job>/` with golift.io/xtractr (pure Go). Paths escaping the folder, symlinks,
  archive bombs (more than 100× the archive size or 500 GB) and suspicious files are refused.
  Passwords to try for encrypted archives are set in **Settings → General → Unpacking**. The
  extracted files are removed after the import.
