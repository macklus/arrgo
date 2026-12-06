# Users and API

## Roles

| Role | Can |
| --- | --- |
| `admin` | Everything, settings included. |
| `user` | Search, add, request, see the queue. |
| `viewer` | Read only. |

The first user is created at `/setup` and is always `admin`.

## Sessions

- Login form at `/login`; the session lives in `app.db` (server side) and the browser only keeps an
  opaque cookie `arrgo_session` (HttpOnly, SameSite=Lax, `Secure` when `secure_cookie: true`).
- The session token is renewed on login (no session fixation). Sessions last 30 days, or 7 days idle.
- Every form and HTMX request carries a CSRF token (`_csrf` field or `X-CSRF-Token` header);
  requests without it are rejected with 403.
- The user is reloaded on every request: disabling a user or changing their role applies at once.

## API tokens

Every user can create personal API tokens. The token is shown **once**; arrgo stores only its
sha256. Send it in the `X-Api-Key` header (or the `apikey` query parameter for clients that
cannot set headers). A token has the role of its user.

## REST API

Base path `/api/v1`. JSON in and out. Errors: `{"error": "<message>"}` with the HTTP status.

| Method | Path | Role | Description |
| --- | --- | --- | --- |
| GET | `/health` | public | Liveness: `{"status":"ok","version":"..."}` |
| GET | `/me` | viewer | The token's user |

More endpoints are added with each iteration.
