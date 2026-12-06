# Progress

Working state for Claude Code. See `docs/dev/BRIEF.md` section 5.
Resume from the first unticked task of the first open iteration.

## Credentials needed from the user

None of these block development (everything is tested with fakes); they are needed for manual tests:

| What | Where it is configured | Needed from |
| --- | --- | --- |
| TMDB API key (v3 key or v4 read token) | `tmdb.api_key` / `ARRGO_TMDB_API_KEY`, or Settings → General | iteration 2 |
| Jellyfin API key | Jellyfin Dashboard → API Keys, then Settings → Media servers | iteration 2 |
| Telegram `api_id` / `api_hash` + a Telegram account | `telegram.api_id`, `telegram.api_hash`, then Settings → Telegram | iteration 5 |
| Plex token | Settings → Media servers | optional |

## Iteration 0 — Skeleton

- [x] Layout, interfaces, state machine, quality, store, pipeline, scan, media servers, fetch, unpack, packs
- [x] Web base: Echo v5, scs sessions, setup, login, CSRF, roles, API tokens
- [x] Test compose and Makefile (`up`, `clean`)
- [x] Translate everything still in Spanish to English (DESIGN, code comments, UI strings, messages, migrations)
- [x] Build with real dependencies (`go mod tidy`, templ, htmx) and match the Echo v5 API
- [x] Tests for `internal/store` and `internal/web`
- [x] README Features/Roadmap and first version of `docs/`
- [ ] `make check` and `make it` green

Done when: `make up` → `make run` inside → `http://localhost:7878/setup` creates the admin and lands on `/`.
