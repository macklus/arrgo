# Brief for Claude Code (Opus): build arrgo end to end

Paste this as the first message in Claude Code, from the repo root:

> Read `docs/dev/BRIEF.md` and carry it out completely, start to finish, without asking me for confirmation except in the cases listed in section 3.

---

## 1. Mission

Build arrgo completely according to `docs/dev/DESIGN.md` (source of truth), going through **every** iteration in its section 11 in order (0 → 11). You work only on the `feature/base` branch. The user tests on their own machine with `make up` and merges into `main` themselves.

Read before touching anything, in this order: `CLAUDE.md`, `docs/dev/DESIGN.md`, `README.md`, `docs/dev/PROGRESS.md` (this is your state: resume where it left off).

## 2. Environment

- GitHub repo with `main` (initial commit only) and `feature/base` (iteration 0 skeleton). You are on `feature/base`; if not, `git switch feature/base`.
- Host tools: Go 1.24+, Docker with Compose v2, make, git. If Go is missing on the host, everything runs inside the container: `docker compose run --rm arrgo make check`.
- `make up` is interactive (opens a shell and tears everything down on exit): **do not use it**. Use the non-interactive targets: `make check`, `make it`, `make stack`, `make down`, `make clean`.
- Test services in `docker-compose.yml`: `arrgo` (dev container with Go, ffmpeg and sqlite3, repo mounted at `/src`), `trawl`, `qbittorrent`, `jackett` (test Torznab indexers) and `jellyfin`. Dev config: `config.dev.yaml`.
- Claude Code permissions live in `.claude/settings.json`: edits accepted, usual Go/make/docker/git commands allowed, push only to `feature/base`. Do not try to get around the `deny` rules.

## 3. Autonomy

Decide yourself. Do not ask about implementation details, names, equivalent libraries, package layout or UI wording: pick what is reasonable, carry on, and record it in `docs/dev/DECISIONS.md` (one short entry per decision: date, context, decision, rejected alternative).

Only stop and ask if:
1. Something in the scope of `docs/dev/DESIGN.md` has to change (adding or removing a feature, changing a piece of the stack).
2. You need real credentials (TMDB API key, Telegram account, Plex token). Meanwhile, keep going with fakes and note in `docs/dev/PROGRESS.md` what is needed and where it is configured.
3. An action would affect something outside the repo (another repo, `main`, real external services).

If a session is cut off, `docs/dev/PROGRESS.md` must be enough to resume: update it when each task is done, not only at the end.

## 4. Language: English everywhere

Every text in the project is in English: code, identifiers, comments, log and error messages, UI strings, config comments, test names and messages, commit messages, README and every file under `docs/`. The only Spanish allowed is a future translation file if i18n is added.

## 5. How to work each iteration

1. **Plan**: add the iteration to `docs/dev/PROGRESS.md` with its task list as a checklist (`- [ ]`) and its "done when" criterion (DESIGN section 11).
2. **Implement** task by task. After each task: `make check` (gofmt, vet, templ generate, tests) green; small commit.
3. **Tests**:
   - Unit tests for all logic (parser, decider, quality, state machine, scan, packs, migrations against a temporary SQLite).
   - External services always faked with `httptest` (TMDB, Torznab, qBittorrent, Plex, Jellyfin, trawl). No test calls the internet.
   - Telegram: own interface over gotd so it can be tested with a fake; the real client only runs in manual tests.
   - Integration with `make it` (brings the compose up, runs `go test -tags=integration ./...` inside the container, brings it down) whenever the iteration touches qBittorrent, Jackett, Jellyfin or trawl.
4. **Documentation** (part of every iteration, not left for the end):
   - `README.md`: keep a **Features** section listing every feature that exists, grouped by area (library, sources, downloads, post-processing, quality, web/users, integrations, sharing). A feature is listed only when it works; planned ones go in a separate **Roadmap** list.
   - `docs/` (user documentation, how to make it work): keep it in step with the code. At least:
     - `docs/README.md`: index of the documentation.
     - `docs/getting-started.md`: install with Docker, first run, `/setup`, first movie end to end.
     - `docs/configuration.md`: every `config.yaml` key and `ARRGO_*` variable, with defaults and examples.
     - `docs/volumes-and-paths.md`: `/config` and `/data` layout, hardlinks, path mappings for download clients and media servers.
     - `docs/quality-profiles.md`: min, max, cutoff, upgrades, size limits, delay.
     - `docs/sources.md`: Torznab/Newznab, RSS, Cloudflare and trawl.
     - `docs/telegram.md`: account login, public and private channels, FloodWait, index packs.
     - `docs/download-clients.md`: qBittorrent, SABnzbd/NZBGet, Telegram, direct HTTP.
     - `docs/media-servers.md`: Plex, Jellyfin, Emby, Kodi.
     - `docs/users-and-api.md`: roles, sessions, API tokens, REST API reference.
     - `docs/packs.md`: index and metadata packs, metanode mode, trust.
     - `docs/backups.md`: what to back up and how to restore.
     - `docs/troubleshooting.md`: health checks and common problems.
     - `docs/development.md`: `make` targets, test layout, how to add a source, client or media kind.
   - Internal working files stay under `docs/dev/` (DESIGN, BRIEF, PROGRESS, DECISIONS).
5. **Close the iteration**: tick the checklist, write a "How to test" section in `docs/dev/PROGRESS.md` with the exact manual steps for the user after `make up` (URLs, test user, what they should see), update README features and `docs/`, commit, `git push origin feature/base`.
6. Move on to the next iteration without waiting for an answer.

## 6. First task: iteration 0 compiles and is in English

The skeleton was written without access to dependencies and partly in Spanish. Fix that first:
- Translate to English everything still in Spanish: `docs/dev/DESIGN.md`, code comments, identifiers, UI strings in `internal/web/views`, error and log messages, test messages, comments in `config.example.yaml`, `deploy/` and SQL migrations.
- `go mod tidy`, `go get -tool github.com/a-h/templ/cmd/templ@latest`, `make assets` (pinned htmx).
- Adjust `internal/web/web.go` to the real Echo v5 API where it differs (middleware names, `CSRFConfig`, CSRF token context key, `echo.WrapMiddleware`).
- Make sure `internal/web/sessionstore.go` satisfies `scs.Store` and `scs.CtxStore`.
- Missing tests: `internal/store` (migrations of the 3 DBs in a temp file), `internal/web` (setup → login → access to `/`, CSRF rejects a POST without token, viewer cannot open `/settings`, API without token → 401).
- First version of README **Features**/**Roadmap** and the `docs/` files listed above (filled with what exists; sections for later iterations marked as planned).
- `make check` and `make it` green, and `make up` starts and serves `/setup` at `http://localhost:7878`.

## 7. Code rules

- Layout from DESIGN section 3. The core does not import concrete media kinds, sources or clients.
- `context.Context` on everything that does I/O. Errors wrapped with `%w` and useful context. No `panic` outside `main`.
- No mutable globals. Dependencies through constructors.
- `log/slog` with fields (`job_id`, `source`, `entity_id`).
- SQLite: writes through the write connection; never edit an applied migration, always add a new `NNNN_*.sql`.
- Config: YAML + `ARRGO_*` environment overrides. No secrets in the repo; `config.dev.yaml` only holds test values.
- **No design**: semantic HTML, no CSS, no style classes, no UI libraries. Only `htmx.min.js` as JS. The user will do the design separately.
- Sonarr/Radarr code (GPL) can be read to understand the logic, not copied. Replacearr (MIT) can be reused, citing the source in the file.
- New dependencies only when they save real work; record them in `docs/dev/DECISIONS.md`.

## 8. Git

- Only the `feature/base` branch. Never `main`, never `--force`, never merge or rebase.
- Commit messages in English, imperative mood, with an area prefix: `web: add per-IP login limiter`, `quality: add delay before minimum quality`, `docs: document Telegram setup`.
- One commit per finished task with `make check` green. Push when each iteration is closed.

## 9. Definition of done (whole brief)

- All 12 iterations of DESIGN ticked in `docs/dev/PROGRESS.md`, each with its "How to test".
- `make check` and `make it` green on the latest `feature/base`.
- `make clean && make up` starts from scratch: `/setup` → create admin → configure the compose's Jackett, qBittorrent and Jellyfin → add a movie → it shows up in Jellyfin.
- `README.md` lists every feature and links to `docs/`; `docs/` explains how to install, configure, run and troubleshoot every feature.
- No Spanish left in the repo.
- Anything that needs real credentials (TMDB, Telegram, Plex) is implemented, tested with fakes, and its manual steps are documented.
