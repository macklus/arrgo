# Media servers

**(planned, iteration 2)** — after each import arrgo asks the media server to rescan only the
imported folder.

| Server | Call |
| --- | --- |
| Plex | `GET /library/sections` to find the section, then `GET /library/sections/{id}/refresh?path=<path>` with `X-Plex-Token` |
| Jellyfin / Emby | `POST /Library/Media/Updated` with `X-MediaBrowser-Token` |
| Kodi | JSON-RPC `VideoLibrary.Scan` with the directory |

Each server has its own path mapping (`from` arrgo path → `to` server path).
