# arrgo — rules for Claude Code

- Source of truth: `docs/dev/DESIGN.md`. Full brief: `docs/dev/BRIEF.md`. State and next step: `docs/dev/PROGRESS.md`. Decisions: `docs/dev/DECISIONS.md`.
- English everywhere: code, comments, logs, errors, UI, config, tests, commits, README and `docs/`.
- Branch: `feature/base`. Never `main`, never `--force`, never merge/rebase.
- Before each commit: `make check` green (gofmt, vet, templ generate, tests).
- Tests never hit the internet: external services faked with `httptest`. Integration via `make it`.
- `make up` is interactive and is for the user; you use `make check`, `make it`, `make stack`, `make down`.
- UI: semantic HTML + HTMX; the design lives in `internal/web/views/static/arrgo.css` (from the designer, do not edit) plus `app.css` additions and `arrgo.js` (see `docs/dev/design/README.md`).
- Every working feature is listed under **Features** in `README.md`; user docs live in `docs/`, internal ones in `docs/dev/`. Update both in the same iteration as the code.
- Decide and record in `docs/dev/DECISIONS.md`; ask only if scope changes, real credentials are missing, or something outside the repo is affected.
- Go 1.24, `CGO_ENABLED=0`, `modernc.org/sqlite`, Echo v5 (`func(c *echo.Context) error`), templ + HTMX, scs.
- Migrations: never edit an applied one; add `internal/store/migrations/<db>/NNNN_*.sql`.
- Commit messages in English with an area prefix: `web: …`, `quality: …`, `telegram: …`, `docs: …`.
