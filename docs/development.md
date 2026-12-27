# Development

## Requirements

Docker with Compose v2 and make. Go 1.26 on the host is optional: everything runs in the dev container.

## make targets

| Target | Where | What |
| --- | --- | --- |
| `make up` | host | Start the test stack, open a shell in `arrgo`, stop everything on exit (interactive). The `arrgo` container builds and runs arrgo on :7890 by itself; while it compiles (a minute or two after `make clean`) :7890 shows an "arrgo is starting" page and the shell says so. |
| `make logs` | host | Follow the log of the arrgo run by the dev container (also in `/config/logs/arrgo-dev.log`). |
| `reload.sh` / `make reload` | container | Apply what changed since the running build, restarting only when needed: CSS/JS/images are served from `/src` (`ARRGO_DEV_STATIC_DIR`), so a browser refresh is enough; templ views or Go/SQL/config changes are built first and arrgo restarts only if the build succeeds (a failed build leaves it running). `reload.sh --force` always rebuilds. |
| `make restart` | container | Rebuild and restart that arrgo unconditionally. |
| `make stack` / `make down` | host | Start / stop the stack in the background. |
| `make shell` | host | Shell in the running `arrgo` container. |
| `make it` | host | Start the stack, run `make check` and the integration tests inside `arrgo`, stop the stack. |
| `make clean` | host | Remove containers, volumes, local images and build artifacts. |
| `make check` | container/host | gofmt + vet + templ generate + unit tests, and a test build of the deployment bundle. |
| `make test` | container/host | Unit tests only. |
| `make run` | host | Run arrgo with `config.dev.yaml` on :7890 (in the container use `reload.sh`: :7890 is taken). |
| `make build` | container/host | Static binary in `bin/arrgo`. |
| `make bundle` | container/host | Deployment bundle of a published image in `bin/` (`IMAGE=ghcr.io/macklus/arrgo:1.2.3 VERSION=1.2.3`), as the image workflows make it. |
| `make assets` | container/host | Download the pinned `htmx.min.js`. |

Test stack services (ports bound to localhost): arrgo 7890, qBittorrent 8080, Jackett 9117,
Jellyfin 8096, trawl 8191.

## Layout

One folder per concept (see `docs/dev/DESIGN.md` section 3):

```
cmd/arrgo           main
internal/core       shared types and interfaces (no concrete media kinds, sources or clients)
internal/app        wiring: builds every component and starts the background work
internal/store      SQLite (app, index, cache) + migrations + repositories
internal/catalog    content databases: provider chain, providers/<name>, metadb (local copies),
                    metanode (sync and metadata packs), prebuilt, identify
internal/indexer    provider database: pollers, back-off, active search, re-parse, retention;
                    indexpack/ (signed index packs)
internal/source     content providers, one folder each: torznab (also Newznab), rss, telegram
internal/download   download modules, one folder each: qbit, usenet, direct, telegram; router
internal/registry   plugins.go (the list of sources and download modules), builds them from app.db
internal/search     decide/ (rejections, ranking, delay), quality/ (profiles and scales)
internal/engine     search → grab → track → verify/unpack/import → notify; pipeline/, unpack/,
                    probe/, nfo/
internal/library    scanner, organize; importlist/
internal/media      media kinds (movie, tv, music, book, game) behind core.MediaHandler;
                    parse/ (release names, Sonarr/Radarr port in parse/arr), platform/ (games)
internal/notify     notifiers; mediaserver/ (Plex, Jellyfin/Emby, Kodi, batching)
internal/telegram   MTProto connection shared by the Telegram source and download module
internal/web        Echo v5 server, sessions, CSRF; views in internal/web/views (templ)
internal/kit        support: config, events, textnorm, auth, pack, fetch, health, schedule
internal/integration integration tests (build tag integration)
```

## Tests

- Unit tests next to the code (`*_test.go`), run by `make check`. External services are always
  faked with `httptest`; no test reaches the internet.
- Integration tests carry the `integration` build tag and run with `make it` against the compose
  services.
- Migrations are tested against a temporary SQLite file.

## Adding a source, a download module or a media kind

- **Source**: a folder under `internal/source/<name>` implementing `core.Source` (`Poll` with a
  cursor, `Search` or `core.ErrUnsupported`; optionally `core.Backfiller` for *Load all* and
  `Test(ctx)` for the test button) and declaring a `source.Type` (name, label, settings fields,
  constructor). Add it to `Sources` in `internal/registry/plugins.go`. The settings form, the
  *Media kind* field, the test button and the poller come for free.
- **Download module**: a folder under `internal/download/<name>` implementing `core.Downloader`
  (`Handles` by reference scheme) and declaring a `download.Type` (`Builtin: true` when it needs
  no settings). Add it to `Downloads` in `internal/registry/plugins.go`.
- **Media server**: implement `core.MediaServer` (+ `Test`), add it to `registry.MediaServer`.
- **Media kind**: implement `core.MediaHandler` in `internal/media/<kind>` (parser, matching,
  folder naming, file placement) and register it in `internal/app` (`a.Kinds`).

## Test stack details

- qBittorrent: `deploy/dev/qbittorrent-init.sh` (mounted in `/custom-cont-init.d`) whitelists the
  private networks so the API works without the random first-run password. Test stack only.
- Jellyfin: the integration tests complete the first-run wizard through the API (user `arrgo`,
  password `arrgo-it-password`) and create a *Movies* library on `/data/media/movies`.
- Jackett: the integration tests read its API key from `/api/v2.0/server/config`.

## Rules

- `context.Context` on everything that does I/O; errors wrapped with `%w`.
- Never edit an applied migration: add `internal/store/migrations/<db>/NNNN_*.sql`.
- UI: semantic HTML + HTMX styled by the design stylesheet `arrgo.css` (kept as delivered), `app.css` (additions) and `arrgo.js`. See [dev/design](dev/design/README.md). A `logo.svg` in `internal/web/views/static/` replaces the text logo.

## Releases and the Docker image

`.github/workflows/release-image.yml` runs when a GitHub release is **published**:

1. `make check` on the release tag.
2. `deploy/Dockerfile` built for `linux/amd64` and `linux/arm64` (Go cross-compiles; QEMU only runs
   the `apk add` of the final stage) with `VERSION` set to the tag (`arrgo -version` prints it).
3. Pushed to `ghcr.io/<owner>/<repo>` with the tags `X.Y.Z`, `X.Y`, `X` and `latest`; a
   pre-release (`vX.Y.Z-rc.1`, or marked as pre-release) only gets `X.Y.Z-rc.1`.
4. `deploy/bundle.sh` packs `arrgo-deploy-X.Y.Z.tar.gz` (`deploy/docker-compose.prod.yml` with the
   image pinned to `X.Y.Z`, `deploy/env.example` as `.env`, empty `config/` and `data/` folders and
   a README) and attaches it to the release (permission `contents: write`). A server deploys it
   with `docker compose up -d`: nothing is compiled there. Only the development environment
   (`docker-compose.yml`, `deploy/Dockerfile.dev`) builds arrgo from the source.

To release: create a tag `vX.Y.Z` (semver, `v` optional) and publish a release for it on GitHub
(**Releases → Draft a new release**, or `gh release create vX.Y.Z --generate-notes`). To rebuild an
existing release, run the workflow by hand from **Actions → Release image → Run workflow** with its
tag. The workflow uses the repository's `GITHUB_TOKEN` (permission `packages: write`) to push.

**Development images.** `.github/workflows/dev-image.yml` builds the same multi-arch image from an
unstable branch, after `make check`, only when run by hand: **Actions → Dev image → Run workflow**
with the branch picked in "Use workflow from" (or `gh workflow run dev-image.yml --ref <branch>`).
GitHub lists manual workflows only once the file is on the default branch. It is tagged `dev` (moving: the last development build) and `dev-<sha7>` (that
commit), and `arrgo -version` prints `dev-<sha7>`; it never gets a version number or `latest`. Use
`ghcr.io/<owner>/<repo>:dev` on a test machine and pull it again to update, or pin `:dev-<sha7>`.
The run keeps the deployment bundle pinned to `dev-<sha7>` as the artifact `arrgo-deploy-dev-<sha7>`
(30 days; the artifact is a zip around the `.tar.gz`).

**Prebuilt catalogs.** `.github/workflows/prebuilt-catalogs.yml` runs every Sunday and by hand
(**Actions → Prebuilt catalogs → Run workflow**, one provider or all). For MusicBrainz and Open
Library it runs `arrgo catalog build -provider <p> -out out` (indexes the dumps with the prebuilt
options of `catalogDefs`, VACUUMs, compresses with zstd into parts of 1.9 GB and writes
`manifest.json` with the SHA-256 of every part and of the database, and the last meta migration),
then uploads them to the pre-release `catalog-<provider>`: the new parts, then the manifest, then it
deletes the parts of older builds (parts carry the build time in their name, so a download in
progress is never broken). `release-image.yml` ignores `catalog-*` releases. Scheduled runs use the
default branch, and instances download anonymously, so the repository must be public. Locally:
`go run ./cmd/arrgo catalog build -provider musicbrainz -out /tmp/mb` (downloads about 1.2 GB).

**SHA-256 repository.** The repository uses Git's SHA-256 object format, which `actions/checkout`
cannot fetch, so both workflows check out with a plain shallow `git clone` of the branch or tag.

**arrgo's shared TMDB key.** Add the repository secret `TMDB_API_KEY` (**Settings → Secrets and
variables → Actions → New repository secret**) with the project's TMDB key. The workflow passes it
as a BuildKit secret and the Dockerfile links it into the binary
(`-X github.com/macklus/arrgo/internal/app.DefaultTMDBKey=…`): it is not stored in the image history,
but it can be read from the binary, like any key shipped in an app. Without the secret the image is
built without a shared key. Locally: `TMDB_API_KEY=… make build`, or
`docker build --secret id=tmdb_api_key,env=TMDB_API_KEY -f deploy/Dockerfile .`. If the key is ever
abused, revoke it on TMDB, update the secret and publish a new release. The first push creates the package as private: make it public in **Packages → arrgo → Package
settings → Change visibility** if others should pull it without logging in.
