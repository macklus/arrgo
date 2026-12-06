# Troubleshooting

## Health

`GET /api/v1/health` answers `{"status":"ok"}` while the process is up (used by the Docker
`HEALTHCHECK`).

## Common problems

| Symptom | Cause and fix |
| --- | --- |
| Every page redirects to `/setup` | No users yet: create the admin there. |
| Login works but the next page asks to log in again | `secure_cookie: true` while browsing over plain HTTP. Set it to `false` or use HTTPS. |
| `403 invalid or missing CSRF token` | The page was open too long or cookies are blocked. Reload the page. |
| `/login` answers "Too many failed attempts" | The login limiter blocked your IP after `login.max_attempts` failures; wait for `login.window_minutes` or restart arrgo. |
| A user cannot open Settings | Only `admin` can; change the role in **Settings → Users**. |
| Logs are too quiet | Set `log_level: debug` (or `ARRGO_LOG_LEVEL=debug`). |
