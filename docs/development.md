# Development

## Requirements

Docker with Compose v2 and make. Go 1.26 on the host is optional: everything runs in the dev container.

## make targets

| Target | Where | What |
| --- | --- | --- |
| `make up` | host | Start the test stack, open a shell in `arrgo`, stop everything on exit (interactive). The `arrgo` container builds and runs arrgo on :7878 by itself; while it compiles (a minute or two after `make clean`) :7878 shows an "arrgo is starting" page and the shell says so. |
| `make logs` | host | Follow the log of the arrgo run by the dev container (also in `/config/logs/arrgo-dev.log`). |
| `reload.sh` / `make reload` | container | Apply what changed since the running build, restarting only when needed: CSS/JS/images are served from `/src` (`ARRGO_DEV_STATIC_DIR`), so a browser refresh is enough; templ views or Go/SQL/config changes are built first and arrgo restarts only if the build succeeds (a failed build leaves it running). `reload.sh --force` always rebuilds. |
| `make restart` | container | Rebuild and restart that arrgo unconditionally. |
| `make stack` / `make down` | host | Start / stop the stack in the background. |
| `make shell` | host | Shell in the running `arrgo` container. |
| `make it` | host | Start the stack, run `make check` and the integration tests inside `arrgo`, stop the stack. |
| `make clean` | host | Remove containers, volumes, local images and build artifacts. |
| `make check` | container/host | gofmt + vet + templ generate + unit tests. |
| `make test` | container/host | Unit tests only. |
| `make run` | host | Run arrgo with `config.dev.yaml` on :7878 (in the container use `reload.sh`: :7878 is taken). |
| `make build` | container/host | Static binary in `bin/arrgo`. |
| `make assets` | container/host | Download the pinned `htmx.min.js`. |

Test stack services (ports bound to localhost): arrgo 7878, qBittorrent 8080, Jackett 9117,
Jellyfin 8096, trawl 8191.

## Layout

```
cmd/arrgo           main
internal/app        wiring of every component
internal/core       shared types and interfaces (no concrete media kinds, sources or clients)
internal/kit/config     YAML + ARRGO_* overrides
internal/store      SQLite (app, index, cache) + migrations + repositories
internal/kit/auth       passwords, roles, API tokens
internal/search/quality    quality profiles
internal/web        Echo v5 server, sessions, CSRF; views in internal/web/views (templ)
internal/kit/events      in-process pub/sub (SSE)
internal/kit/textnorm   title normalisation
internal/media/parse      release title parser (movies, TV, music, books)
internal/media      media kind plugins (internal/media/movie, ...) behind core.MediaHandler
internal/search/decide     decider: rejections, ranking, delay profile
internal/catalog   provider chain; internal/catalog/providers/tmdb
internal/source     torznab (also Newznab), rss, telegram
internal/indexer    pollers, back-off, active search, re-parse, retention
internal/download   router, path mapping; internal/download/qbit
internal/notify/mediaserver Plex, Jellyfin/Emby, Kodi, notification batching
internal/registry   builds sources/clients/media servers from app.db; settings specs for the web
internal/engine     workflow: search → grab → track → verify/unpack/import → notify; failures
internal/engine/pipeline   step runner over the job state machine
internal/integration integration tests (build tag integration)
```

## Tests

- Unit tests next to the code (`*_test.go`), run by `make check`. External services are always
  faked with `httptest`; no test reaches the internet.
- Integration tests carry the `integration` build tag and run with `make it` against the compose
  services.
- Migrations are tested against a temporary SQLite file.

## Adding a source, a client or a media kind

- **Source**: implement `core.Source` (`Poll` with a cursor, `Search` or `core.ErrUnsupported`),
  add a builder in `internal/registry/registry.go` (`SourceFactories`) and its settings `Spec` in
  `internal/registry/specs.go`. The web form and the test button come for free.
- **Download client**: implement `core.Downloader` (`Handles` by reference scheme), add it to
  `Registry.Client` and a `Spec`. Implement `Test(ctx)` for the test button.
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
