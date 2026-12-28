# Users and API

## Roles

| Role | Can |
| --- | --- |
| `admin` | Everything: settings, adding and deleting library items, grabbing releases, removing downloads. |
| `user` | What a viewer can, plus searching (search now, interactive search, search all wanted) and requesting. Downloads from the Available page need no approval. |
| `viewer` | Read only (library, queue, wanted, history, blocklist), except **Download** and **Whole series** on the Available page, which every user has. |

## Access: login or open

The setup asks whether arrgo requires a login (see [getting started](getting-started.md)).

- **Login on.** There is a single administrator, created at the setup. Other users are `user` or
  `viewer`: arrgo never creates a second admin nor promotes a user to admin. The administrator
  manages the others in **Settings → General → Users**: create, change role, disable, reset password, delete.
  The administrator cannot be demoted, disabled or deleted.
- **Login off (open access).** Nobody logs in: every visitor, and every API call without a token,
  acts as the administrator. There are no accounts (no Account page, no logout). Use it only on a
  trusted network. arrgo then answers only the local network reached directly: a visitor from
  outside, or through a reverse proxy not listed in `trusted_proxies`, is refused with a message
  saying to turn the login on. API calls that change something without a token are refused when a browser
  sends them from another web site (so a page you visit cannot drive arrgo); scripts such as
  `curl` are not affected, and a token always works.

**Settings → General → Users → Access** switches between them. Turning the login on asks for the administrator
(or creates it when there is none); turning it off asks for confirmation.

Every user changes their own password and manages their API tokens in **Account** (`/account`).
Changing a password, or an admin resetting it, logs that user out everywhere else (live update
streams too); the browser where it was changed stays logged in. Tick **Also revoke my API tokens**
when the password may have leaked: the tokens stop working at once. Wrong current passwords are
throttled like failed logins.

Failed logins are limited per address (10 in 15 minutes) and per username (20 in 15 minutes, as
behind a proxy every visitor may share one address).

Every page is served with a Content-Security-Policy that allows scripts only from arrgo's own
files, and with HSTS when `secure_cookie` is on (HTTPS). Health results, which carry the errors of
sources and clients, reach administrators only.

## Requests

Users (role `user`) ask for movies, series, albums and books in **Requests → New request**: they
search the metadata provider (or type a title) and press **Request**. Requests for items already in
the library or already requested are refused.

Admins see every request in **Requests** and **Approve** (optionally choosing the root folder and
profile) or **Decline** (with a reason). Approving adds the item to the library, monitored, and
searches it at once. The request becomes **available** when the files are imported. Users see only
their own requests and can withdraw them while pending.

Admin requests are approved at once. **Settings → General → Users → Auto-approve requests** does the same for
trusted users. New, approved, declined and available requests send `request` notifications.

## Login limiter

Failed logins are counted per client IP in a sliding window (`login.max_attempts`, default 10, in
`login.window_minutes`, default 15). Once the limit is reached `/login` answers 429 with a
`Retry-After` header until the window passes; a successful login clears the counter.
Behind a reverse proxy on a private network or loopback, the client IP is taken from
`X-Forwarded-For`; from public addresses that header is ignored.

## Sessions

- Login form at `/login`; the session lives in `app.db` (server side) and the browser only keeps an
  opaque cookie `arrgo_session` (HttpOnly, SameSite=Lax, `Secure` when `secure_cookie: true`).
- The session token is renewed on login (no session fixation). Sessions last 30 days, or 7 days idle.
- Every form and HTMX request carries a CSRF token (`_csrf` field or `X-CSRF-Token` header);
  requests without it are rejected with 403.
- The user is reloaded on every request: disabling a user or changing their role applies at once.

## API tokens

Every user can create personal API tokens in **Account → API tokens**. The token is shown **once**; arrgo stores only its
sha256. Send it in the `X-Api-Key` header (or the `apikey` query parameter for clients that
cannot set headers). A token has the role of its user.

## REST API

Base path `/api/v1`. JSON in and out. Errors: `{"error": "<message>"}` with the HTTP status.

| Method | Path | Role | Description |
| --- | --- | --- | --- |
| GET | `/health` | public | Liveness: `{"status":"ok","version":"..."}` |
| GET | `/me` | viewer | The token's user |
| GET | `/profiles` | viewer | Quality profiles |
| POST | `/profiles` | admin | Create a profile (body: profile fields, see [quality profiles](quality-profiles.md)) |
| PUT | `/profiles/{id}` | admin | Replace a profile |
| DELETE | `/profiles/{id}` | admin | Delete an unused profile (409 if in use) |
| GET | `/rootfolders?kind=` | viewer | Root folders with free space |
| POST | `/rootfolders` | admin | Add a root folder: `{"kind":"movie","path":"/data/media/movies","profile_id":1}` |
| DELETE | `/rootfolders/{id}` | admin | Delete an unused root folder |
| GET | `/users` | admin | Users and roles |
| GET | `/movies`, `/tv`, `/music`, `/books` | viewer | Library items of a kind (`?q=` filters by title) |
| GET | `/movies/{id}` (and the other kinds) | viewer | One item; TV includes its episodes as `children` |
| POST | `/movies` (and the other kinds) | admin | Add: `{"key":"tmdb:329865","search":true}` or by hand `{"title":"Arrival","year":2016}`; optional `root_id`, `profile_id`, `monitored`, `min_availability`, `monitor`, `series_type` |
| DELETE | `/movies/{id}` (and the other kinds) | admin | Remove from the library (files stay) |
| GET | `/lookup?kind=movie&term=arrival` | user | Metadata search; each result has the `key` to add it |
| POST | `/command/search` | user | Search now: `{"entity_id": 12}` |
| GET | `/queue` | viewer | Active downloads |
| DELETE | `/queue/{id}?blocklist=true` | admin | Cancel a download |
| GET | `/wanted` | viewer | Items waiting for a release |
| GET | `/history?entity_id=&limit=&offset=` | viewer | Events: added, grabbed, imported, upgraded, failed, deleted |
| GET | `/blocklist` | viewer | Blocked releases |
| GET | `/requests?status=` | viewer | Requests (own ones; admins see all). Status: pending, approved, declined, available |
| POST | `/requests` | user | Request: `{"kind":"movie","key":"tmdb:329865"}` or `{"kind":"book","title":"Dune","year":1965,"extra":{"author":"Frank Herbert"}}` |
| POST | `/requests/{id}/approve` | admin | Approve (optional `{"root_id":1,"profile_id":2}`) |
| POST | `/requests/{id}/decline?note=` | admin | Decline |
| GET | `/calendar?days=&past=&show=&type=` | viewer | Upcoming episodes and releases (JSON); `show=library`, `type=theatrical\|digital\|physical\|tv` |
| GET | `/calendar.ics?apikey=` | viewer | The same as iCalendar |
| GET | `/newznab/api?t=caps\|search\|movie\|tvsearch&q=&apikey=` | admin | arrgo's index as a Newznab/Torznab API |
| GET | `/system/status` | viewer | Version and uptime |
| GET | `/system/health` | admin | Health check results |
| POST | `/system/backup` | admin | Write a backup of app.db now |

Examples:

```sh
curl -H "X-Api-Key: arrgo_..." http://localhost:7890/api/v1/profiles
curl -H "X-Api-Key: arrgo_..." "http://localhost:7890/api/v1/lookup?kind=movie&term=arrival"
curl -H "X-Api-Key: arrgo_..." -H "Content-Type: application/json" \
     -d '{"key":"tmdb:329865","search":true}' http://localhost:7890/api/v1/movies
curl -H "X-Api-Key: arrgo_..." http://localhost:7890/api/v1/queue
```

## Own Newznab/Torznab feed

`/api/v1/newznab/api` speaks enough Newznab/Torznab (`t=caps`, `t=search`, `t=movie`,
`t=tvsearch`, `t=music`, `t=book`, with `q=`) for other tools (Sonarr, Radarr, another arrgo) to
use arrgo's local index as an indexer: add it as a Torznab indexer with URL
`http://arrgo:7890/api/v1/newznab/` and an arrgo API token as the key. Telegram items are not
offered (only this instance's account can download them).

Only admins may use it: the links it serves are the sources' own, which carry their API keys and
passkeys.

## Live updates

Logged-in pages can subscribe to `GET /events` (Server-Sent Events). Each event is named after its
topic (`queue`, `items`, `library`, `notice`, `health`, `requests`) and carries JSON data.
