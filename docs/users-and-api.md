# Users and API

## Roles

| Role | Can |
| --- | --- |
| `admin` | Everything, settings included. |
| `user` | Search, add, request, see the queue. |
| `viewer` | Read only. |

The first user is created at `/setup` and is always `admin`. Admins manage the others in
**Settings → Users**: create, change role, disable, reset password, delete. arrgo refuses to demote,
disable or delete the last enabled admin, and an admin cannot delete themselves.

Every user changes their own password and manages their API tokens in **Account** (`/account`).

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

Example:

```sh
curl -H "X-Api-Key: arrgo_..." http://localhost:7878/api/v1/profiles
```

## Live updates

Logged-in pages can subscribe to `GET /events` (Server-Sent Events). Each event is named after its
topic (`queue`, `items`, `library`, `notice`, `health`, `requests`) and carries JSON data.
