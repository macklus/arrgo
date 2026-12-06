# Backups

## What to back up

| Path | Why |
| --- | --- |
| `/config/config.yaml` | Your configuration. |
| `/config/db/app.db` | **Critical**: users, library, profiles, history. |
| `/config/telegram/` | Telegram sessions (avoid logging in again). |
| `/config/keys/ed25519` | Pack signing key: your publisher identity. Losing it means friends see a new publisher. |

`index.db`, `cache.db` and `meta-*.db` can be rebuilt and do not need backups.

## Automatic backups

Every 24 h arrgo writes a hot copy of `app.db` with `VACUUM INTO` to
`/config/backups/app-YYYYMMDD-HHMMSS.db` and keeps the newest `backup.keep` (default 7).

**Settings → Backups** lists the backups with a download link and **Back up now**; the API offers
`POST /api/v1/system/backup` (admin).

## Restore

1. Stop arrgo.
2. Copy the backup over `/config/db/app.db` and delete `/config/db/app.db-wal` and `app.db-shm` if present.
3. Start arrgo. Migrations newer than the backup are applied automatically.
