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
- [x] `make check` and `make it` green

Done when: `make up` → `make run` inside → `http://localhost:7878/setup` creates the admin and lands on `/`.

### How to test (iteration 0)

1. `make up`, then inside the shell `make run`.
2. Open `http://localhost:7878` → you are redirected to `/setup`.
3. Create `admin` with a password of 10+ characters → you land on `/` ("Signed in as admin (admin)").
4. Log out and log in again; `http://localhost:7878/api/v1/health` answers `{"status":"ok",...}`.

## Iteration 1 — Web base

- [x] Settings table (migration 0003) and seeding of profiles/root folders from config or defaults
- [x] Users management for admins (create, role, disable, reset password, delete, last admin protected)
- [x] Account page: own password and API tokens
- [x] Quality profile and root folder settings (web + API)
- [x] SSE hub and `/events`
- [x] Per-IP login limiter
- [x] Tests: roles visibility, user management, profiles/roots, tokens, limiter, SSE, seeding
- [x] Docs and README

Done when: two users with different roles only see what they are allowed to.

### How to test (iteration 1)

1. `make up` → `make run`; log in as the admin created in iteration 0 (or create it at `/setup`).
2. **Settings → Users**: create `alice` (role `user`, password `alice password`) and `vera` (role `viewer`).
3. In a private window log in as `alice`: there is no **Settings** link and `http://localhost:7878/settings` answers 403.
4. As admin, change `alice` to `viewer` in **Settings → Users**: her next page shows `(viewer)`; tick **Disabled** and her next page sends her to `/login`.
5. **Account → API tokens**: create a token and run `curl -H "X-Api-Key: <token>" http://localhost:7878/api/v1/me`. With alice's token, `/api/v1/users` answers 403.
6. **Settings → Quality profiles** shows the four default profiles; edit one, set min above max → the form refuses it.
7. **Settings → Root folders** lists `/data/media/{movies,tv,music,books}` with free space.
8. Fail the login 10 times from the same browser → "Too many failed attempts".
