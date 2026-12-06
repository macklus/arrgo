# Decisions

One entry per decision: date, context, decision, rejected alternative.

## 2026-12-06 — Web framework: Echo v5
Context: a web app with sessions, CSRF and standard middleware is needed.
Decision: Echo v5 + scs (sessions in app.db) + templ/HTMX.
Rejected: Gin (sessions/CSRF as separate packages), Fiber (fasthttp, not net/http), Chi (router only), Beego (heavy).

## 2026-12-06 — Cloudflare: trawl as a sidecar
Decision: trawl (FlareSolverr-compatible API). Plan B: Byparr, same API.

## 2026-12-06 — Images: references only
Decision: the DB stores only the provider URL/path; the UI loads from the provider CDN.

## 2026-12-06 — No design in this phase
Decision: semantic HTML without CSS; design will be done separately.

## 2026-12-06 — English everywhere
Decision: every text in the project (code, UI, logs, docs, commits) is in English.

## 2026-12-06 — Repository and module path
Context: the prototype lived in `tmp/arrgo` with module `github.com/jpandres/arrgo`; the real repository is `github.com/macklus/arrgo`.
Decision: copy the skeleton onto `feature/base` of the real repository and rename the module to `github.com/macklus/arrgo`.
Rejected: keeping the old module path (imports would not match the repository).

## 2026-12-06 — Go 1.26 toolchain
Context: the latest modernc.org/sqlite, x/text and x/tools require Go 1.26.
Decision: `go 1.26.0` in go.mod and `golang:1.26` in both Dockerfiles.
Rejected: pinning older dependency versions to stay on Go 1.24 (stale SQLite).

## 2026-12-06 — htmx is downloaded, not committed
Context: `htmx.min.js` is gitignored; `go:embed static` fails without it.
Decision: embed with `all:static` (so `.gitkeep` keeps the build working), `make check/build/run` download it when missing, the production Dockerfile downloads it during the build.
Rejected: committing the minified file.

## 2026-12-06 — `make clean` keeps `tmp/`
Context: `make clean` deleted `tmp/`, where the original prototype is kept.
Decision: `make clean` only removes `bin/` and generated files. The dev container's root-owned files are chowned back to the host user at the end of `make up` and `make it`.

## 2026-12-06 — Settings: config.yaml seeds, the database rules
Context: profiles, root folders and media servers appear both in config.yaml and as web settings.
Decision: config.yaml values are seeded into app.db only when the matching table is empty; afterwards the web (app.db) is the source of truth.
Rejected: config.yaml always overriding the database (web edits would be lost on restart).

## 2026-12-06 — Wiring in internal/app
Decision: `internal/app` builds every component from the config; `cmd/arrgo` only parses flags and signals. Integration tests reuse `internal/app`.

## 2026-12-06 — CSRF failures answer 403
Context: Echo's CSRF middleware answers 400 when the token is missing and 403 when it is wrong.
Decision: a custom error handler answers 403 in both cases.

## 2026-12-06 — Extra video qualities
Context: the video scale in the design lacked HDTV, common for TV.
Decision: add `HDTV-720p`, `HDTV-1080p` and `HDTV-2160p` below the WEBRip of the same resolution.

## 2026-12-06 — Users reloaded on every request
Decision: the session only stores the user id; the user row is read on every request so role changes and disabling apply immediately. API tokens resolve to their user the same way.
