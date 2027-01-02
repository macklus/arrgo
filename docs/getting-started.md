# Getting started

## Requirements

- Docker with Compose v2.
- One host folder for `/config` (state) and one for `/data` (downloads and media on the **same** filesystem, so imports can hardlink). See [volumes and paths](volumes-and-paths.md).

## Install with Docker

Every release publishes a multi-arch image (`linux/amd64`, `linux/arm64`) to GitHub Container
Registry: `ghcr.io/macklus/arrgo`, tagged with the version (`1.2.3`, `1.2`, `1`) and `latest`
(pre-releases only get their own tag).

### The deployment bundle (recommended)

Every release also carries **`arrgo-deploy-<version>.tar.gz`** (under *Assets* on the GitHub
release): the compose file with the image pinned to that version, its `.env` and the folders.
arrgo is already compiled in the image, so the server builds nothing:

```sh
tar xzf arrgo-deploy-1.2.3.tar.gz
cd arrgo
docker compose up -d
```

With the defaults the state goes to `config/` and downloads and media to `data/`, next to the
compose file, and arrgo runs as `1000:1000`. To change that, edit `.env` before starting (all its
lines are optional):

| Variable | Default | What |
| --- | --- | --- |
| `ARRGO_IMAGE` | the bundle's version | `ghcr.io/macklus/arrgo:<tag>`: `latest`, a version, `dev` |
| `PUID`, `PGID` | `1000` | user and group arrgo runs as: the owner of the folders (`id` prints yours) |
| `ARRGO_PORT` | `7890` | port of the web interface |
| `TZ` | `UTC` | time zone |
| `DOCKERCONFDIR` | `./config` | arrgo's state goes to `<DOCKERCONFDIR>/arrgo` |
| `DOCKERSTORAGEDIR` | `./data` | downloads and media, one disk |
| `DOCKERLOGGING_MAXFILE`, `DOCKERLOGGING_MAXSIZE` | `3`, `10m` | Docker's log files |

The same files are in the repository: `deploy/docker-compose.prod.yml` and `deploy/env.example`
(that compose starts with the defaults too, with the `latest` image). It runs arrgo and trawl;
add your qBittorrent to the project (or to the same Docker network) and enter it in the setup.
Development builds keep the same bundle, pinned to `dev-<sha7>`, as an artifact of their
**Dev image** run. `make bundle IMAGE=… VERSION=…` builds one locally in `bin/`.

### Docker alone

```sh
docker run -d --name arrgo -p 7890:7890 -v ./config:/config -v /mnt/nas/data:/data ghcr.io/macklus/arrgo:latest
```

arrgo listens on port 7890. Every setting can also be given as an `ARRGO_*` variable
(see [configuration](configuration.md)).

## First run: the setup

On the first start every page leads to the setup, five steps (the third is optional). The
**debug mode** (each catalog and each source indexes only 20 items, to try arrgo in minutes) is in
Settings → General, not in the setup; turned off, every catalog it cut is indexed again in full, in
the background, and until then its tile reads "(debug mode)". The setup opens at once for a browser
on the local network (loopback or private addresses) that reaches arrgo directly. Any other browser,
from outside or through a reverse proxy that is not in `trusted_proxies` (where every visitor seems
to come from the proxy's local address), is asked for the **setup code** arrgo writes in its log
when it starts (`docker logs arrgo`, the line with `setup_code`; it changes on every start until the
setup is done). So an instance reachable from the internet cannot be claimed by whoever finds it
first:

1. **Access.** Tick **Require a login** to protect arrgo: enter the administrator's username and a
   password of at least 10 characters (twice). This is the only administrator; users you add later
   are users or viewers. Leave it unticked to open arrgo without any login: whoever reaches it has
   full access, so do that only on a trusted network. Either choice can be changed later in
   **Settings → General → Users → Access**.
2. **Library language.** The language of titles and overviews of movies and series (from TMDB's
   translations), and **Force my library to be in this language**: in the setup only *only for
   what is new* can be chosen (new items are named in that language and what you have is left
   untouched); *for what I have and what is new*, which also renames your existing folders and
   files, is shown as coming soon here and can be turned on later in **Settings → General**. With
   that option, turn off the automatic scanning of Plex or Jellyfin (or stop them) and refresh the
   library from them once the rename ends: otherwise they rescan every renamed folder several
   times. See [library language](library.md#library-language). The country of the language
   (Spain for *Español (España)*, the United States without a language) is also the country whose
   movie release dates the calendar shows; more countries can be ticked later in **Settings → General**.
3. **Your catalogs on GitHub** (optional). If you keep the backups of your catalogs in a private
   GitHub repository (see [backups](backups.md#your-catalogs-on-github)), enter the repository and
   its token and **Connect**: the catalogs found are listed with their date, titles and size, all
   ticked. **Import and continue** turns the ticked catalogs on and downloads and checks them in the
   background instead of downloading them from the provider. Once imported, each one is used as it
   is, with no indexing or review afterwards, and from then on it is **updated only from GitHub**,
   every night (see [catalogs from GitHub](backups.md#catalogs-from-github)): arrgo never indexes
   a catalog the repository holds. While they download, the next steps show a **Working in the background** panel with a bar for each catalog
   (the share done, what it is doing and the time left), refreshed every 3 seconds; you can go on
   with the setup meanwhile. Nothing of
   your settings comes with them. With the repository connected nothing is indexed on this
   server: a catalog ticked in the next step is downloaded from the repository, and one the
   repository does not hold yet waits until the [catalogs workflow](catalog-worker.md) adds it. If an import fails, a catalog you tick in the next step is indexed from the
   provider instead.
4. **Local catalogs.** Which providers' complete catalogs to download to this server (IMDb, MusicBrainz
   and Open Library are ticked by default: no key needed, movies and series, music and books from
   the start; IMDb also lets arrgo use its shared TMDB key). Each shows what it
   downloads, its database size and its filter; the free space where `/config` lives is shown below.
   TMDB asks for your own key. **Continue** starts the first indexing of the ticked catalogs in the
   background; **Skip for now** leaves them off (Settings → Metadata providers later). See
   [local catalogs](catalogs.md). The catalogs imported in the step before are ticked and shown as
   already indexed: ticking them only turns them on.
5. **Your current library.** The folders of your existing movies, series, music, books and games, as
   arrgo sees them inside the container (prefilled with `/data/media/...`). Each must exist and be
   writable; leave one empty to skip that kind. **Browse** opens a list of the folders inside the
   typed path (`/data` when empty): click a folder to open it and use it, `..` to go up, **Done** to
   close the list. Under each folder, **Folders and file names of new …** sets the kind's naming
   pattern (empty: the default), with its variables and the path where a sample item would go,
   updated as you type; see [Naming](library.md#naming). **Monitor everything found** makes the items found on
   disk monitored (searched for missing parts and upgrades). **Scan the library now** (off by
   default) scans them in the background when the setup ends; off, nothing is scanned until you
   use **Scan all root folders** in Settings → Library tools (a scan reads every folder and checks
   each video, which loads a NAS for a while). **Finish** saves the folders; **Skip for now**
   finishes without touching folders. With the scan on, the folders of a
   kind whose catalog is still in its first indexing are scanned when it finishes (movies and TV wait
   for IMDb or TMDB, music for MusicBrainz, books for Open Library, games for the Retro games catalog), so they are identified against
   the catalog instead of being left without a match; the page says which catalogs are indexing.

You land on the home page. The setup is closed from then on. Until arrgo can download by itself,
the home page shows **Getting started** to the administrator: the library folders, where downloads
come from (Prowlarr or Jackett, a Telegram channel, YouTube…), the program that downloads
(qBittorrent; Telegram and YouTube need none), Jellyfin or Plex (optional) and the first title, each
with a button to the page that does it. Health problems on the home page have a **Fix it** button
too. While no download source is enabled (none added yet, or all of them disabled), a highlighted
warning at the top of the home page says nothing can be downloaded, with a button to
**Settings → Download sources** for the administrator (other users are told to ask them).

On the first start arrgo also creates default quality profiles and one root folder per kind under
`/data/media` (unless `config.yaml` lists its own). Check them in **Settings → General → Quality profiles** and
**Settings → Root folders**.

More users are created in **Settings → General → Users**; API tokens in **Account** (see
[users and API](users-and-api.md)).

## Your own TMDB key (optional)

Your own key avoids depending on the shared one (which TMDB could rate-limit or revoke). It is free:

1. Create an account at <https://www.themoviedb.org/signup> and confirm the e-mail.
2. Open <https://www.themoviedb.org/settings/api> → **Create** → **Developer**, accept the terms.
3. The form asks for an application: **Type of use** "Personal", **Application name** "arrgo",
   **Application URL** `http://localhost:7890` (or the address of your arrgo), **Application summary**
   "Personal media library manager", and your contact details. Personal keys are approved at once.
4. Copy the **API Key** (v3) or the **API Read Access Token** (v4) into **Settings → Metadata providers → Metadata
   providers → TMDB** (or `tmdb.api_key` / `ARRGO_TMDB_API_KEY`). To go back to the shared key, tick
   **Remove my key**.

Order of precedence: the key in **Settings → Metadata providers**, then `tmdb.api_key` in config.yaml or
`ARRGO_TMDB_API_KEY`, then the key built into the release.

## First movie end to end

You need three things configured once (all in **Settings**, admin only):

1. **Providers → Metadata providers.** Either connect **IMDb** (click its tile, then **Connect**)
   (no key needed; the published images then use arrgo's shared TMDB key for details), or enter your own
   TMDB key there (see below), which always takes precedence. Without a local catalog the shared key is
   not used. Without any key you can still add movies by hand (title + year), but you get no posters,
   alternative titles or runtimes. See [media providers](catalogs.md).
2. **Download sources → Torznab.** Open **Add every indexer of Jackett**, enter `http://jackett:9117`
   and Jackett's API key: each indexer of Jackett becomes a source of its own, that you can disable or
   delete. With Prowlarr, use **Add every indexer of Prowlarr** (`http://prowlarr:9696` and its API
   key) the same way. See [sources](sources.md).
3. **Download clients → qBittorrent.** URL, username and password of the WebUI, and the save path
   *as qBittorrent sees it* (`/data/downloads/torrent` when it mounts `/data` like arrgo). See
   [download clients](download-clients.md).
4. Optional but recommended: **Media servers → Jellyfin/Plex**, so new files appear at once. See
   [media servers](media-servers.md).

Then:

1. **Movies → Add**, search the title (or `tmdb:<id>`), pick the root folder and profile, keep
   **Monitored** and **Search now** ticked and press **Add**.
2. arrgo looks for the movie in its local index and asks the indexers directly, picks the best
   release allowed by the profile and sends it to qBittorrent. Watch it in **Queue**.
3. When the download finishes arrgo hardlinks the file to
   `/data/media/movies/<Title> (<Year>) {tmdb-<id>}/<Title> (<Year>) [<Quality>].<ext>`, records
   it, and asks the media server to rescan that folder (notifications for one folder are grouped for
   `engine.notify_window_seconds`, 30 s by default).
4. The movie page shows the file, the download and the history. If nothing acceptable is found the
   movie stays in **Wanted** and is grabbed as soon as a matching release shows up in a source
   (every poll) or in the periodic backlog search.
