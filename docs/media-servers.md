# Media servers

After each import arrgo asks the media servers to rescan **only the imported folder**. Paths queued
within `engine.notify_window_seconds` (30) are grouped, once per folder.

Manage them in **Settings → Media servers** (admin); **Test** checks URL and credentials.

| Server | Call | Credentials |
| --- | --- | --- |
| Jellyfin | `POST /Library/Media/Updated` with `{"Updates":[{"Path":"<folder>","UpdateType":"scan"}]}` | API key (Dashboard → API Keys), sent as `Authorization: MediaBrowser Token="<key>"` (recent Jellyfin versions refuse the legacy `X-MediaBrowser-Token`) |
| Emby | same call as Jellyfin | API key, sent as `X-Emby-Token` |
| Plex | `GET /library/sections` to find the section that contains the folder, then `GET /library/sections/{id}/refresh?path=<folder>` | `X-Plex-Token` ([how to find it](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/)) |
| Kodi | JSON-RPC `VideoLibrary.Scan` (or `AudioLibrary.Scan`) with the folder | optional web server user and password |

Jellyfin applies these notices after its library monitor delay (about a minute), and only for
libraries it has scanned at least once.

## Path mapping

The server must see the media. When it mounts it at another path, add one mapping per line in the
form `arrgo path=server path`, e.g. `/data/media=/media`. Without a mapping the arrgo path is sent.

## Seeding from config.yaml

`media_servers` in `config.yaml` is copied into the database on the very first start. Entries
without a token are created disabled: open them, paste the token and tick **Enabled**.
