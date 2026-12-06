# Development

## Requirements

Docker with Compose v2 and make. Go 1.26 on the host is optional: everything runs in the dev container.

## make targets

| Target | Where | What |
| --- | --- | --- |
| `make up` | host | Start the test stack, open a shell in `arrgo`, stop everything on exit (interactive). |
| `make stack` / `make down` | host | Start / stop the stack in the background. |
| `make shell` | host | Shell in the running `arrgo` container. |
| `make it` | host | Start the stack, run `make check` and the integration tests inside `arrgo`, stop the stack. |
| `make clean` | host | Remove containers, volumes, local images and build artifacts. |
| `make check` | container/host | gofmt + vet + templ generate + unit tests. |
| `make test` | container/host | Unit tests only. |
| `make run` | container/host | Run arrgo with `config.dev.yaml` on :7878. |
| `make build` | container/host | Static binary in `bin/arrgo`. |
| `make assets` | container/host | Download the pinned `htmx.min.js`. |

Test stack services (ports bound to localhost): arrgo 7878, qBittorrent 8080, Jackett 9117,
Jellyfin 8096, trawl 8191.

## Layout

```
cmd/arrgo           main
internal/app        wiring of every component
internal/core       shared types and interfaces (no concrete media kinds, sources or clients)
internal/config     YAML + ARRGO_* overrides
internal/store      SQLite (app, index, cache) + migrations + repositories
internal/auth       passwords, roles, API tokens
internal/quality    quality profiles
internal/web        Echo v5 server, sessions, CSRF; views in internal/web/views (templ)
internal/...        fetch, library, mediaserver, pack, pipeline, unpack, sources, download
```

## Tests

- Unit tests next to the code (`*_test.go`), run by `make check`. External services are always
  faked with `httptest`; no test reaches the internet.
- Integration tests carry the `integration` build tag and run with `make it` against the compose
  services.
- Migrations are tested against a temporary SQLite file.

## Rules

- `context.Context` on everything that does I/O; errors wrapped with `%w`.
- Never edit an applied migration: add `internal/store/migrations/<db>/NNNN_*.sql`.
- No CSS or design: semantic HTML and HTMX only.
