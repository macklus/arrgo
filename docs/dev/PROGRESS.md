# Progress

Working state for Claude Code. See `docs/dev/BRIEF.md` section 5.

## Iteration 0 — Skeleton

- [x] Layout, interfaces, state machine, quality, store, pipeline, scan, media servers, fetch, unpack, packs
- [x] Web base: Echo v5, scs sessions, setup, login, CSRF, roles, API tokens
- [x] Test compose and Makefile (`up`, `clean`)
- [ ] Translate everything still in Spanish to English (DESIGN, code comments, UI strings, messages, migrations)
- [ ] Build with real dependencies (`go mod tidy`, templ, htmx) and match the Echo v5 API
- [ ] Tests for `internal/store` and `internal/web`
- [ ] README Features/Roadmap and first version of `docs/`
- [ ] `make check` and `make it` green

Done when: `make up` → `make run` inside → `http://localhost:7878/setup` creates the admin and lands on `/`.
