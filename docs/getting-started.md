# Getting started

## Requirements

- Docker with Compose v2.
- One host folder for `/config` (state) and one for `/data` (downloads and media on the **same** filesystem, so imports can hardlink). See [volumes and paths](volumes-and-paths.md).

## Install with Docker

`deploy/docker-compose.prod.yml` is a ready example with arrgo, trawl and qBittorrent:

```sh
git clone https://github.com/macklus/arrgo && cd arrgo/deploy
mkdir -p config && cp ../config.example.yaml config/config.yaml   # optional: defaults work
docker compose -f docker-compose.prod.yml up -d --build
```

arrgo listens on port 7878. Every setting can also be given as an `ARRGO_*` variable
(see [configuration](configuration.md)).

## First run: `/setup`

1. Open `http://<host>:7878`. With no users yet you are sent to `/setup`.
2. Choose the administrator's username and a password of at least 10 characters.
3. You land on the home page, logged in as `admin`. `/setup` is closed from now on.

On the first start arrgo also creates default quality profiles and one root folder per kind under
`/data/media` (unless `config.yaml` lists its own). Check them in **Settings → Quality profiles** and
**Settings → Root folders**.

More users are created in **Settings → Users**; API tokens in **Account** (see
[users and API](users-and-api.md)).

## First movie end to end (planned)

Adding a movie and having it appear in your media server arrives with iteration 2
(TMDB, Torznab, qBittorrent, import and Jellyfin/Plex notification).
